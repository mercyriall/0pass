package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"0pass/internal/touchid"
	"0pass/internal/vault"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gofrs/flock"
	"golang.org/x/term"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "0pass:", err)
		os.Exit(1)
	}
}

func run() error {
	args := strings.Join(os.Args[1:], " ")
	const usage = "Usage: 0pass [password | touchid enable | touchid disable | sync | version | update]"
	switch args {
	case "-h", "--help":
		fmt.Println(usage)
		return nil
	case "version", "--version", "-v":
		fmt.Println("0pass", version)
		return nil
	case "", "password", "touchid enable", "touchid disable", "sync", "update":
	default:
		return errors.New(usage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return errors.New("home directory unavailable")
	}
	dir := filepath.Join(home, ".0pass")
	path := filepath.Join(dir, "vault.json.age")
	local := filepath.Join(home, ".0pass.touchid")
	lock := flock.New(filepath.Join(home, ".0pass.lock"))
	if ok, err := lock.TryLock(); err != nil || !ok {
		return errors.New("vault busy or inaccessible")
	}
	defer lock.Unlock()

	switch args {
	case "update":
		return offerUpdate()
	case "sync":
		return syncVault(dir, path)
	case "touchid disable":
		if err := os.Remove(local); err != nil && !os.IsNotExist(err) {
			return errors.New("cannot remove Touch ID enrollment")
		}
		if err := skipTouchID(local); err != nil {
			return err
		}
		fmt.Println("Touch ID disabled")
		return nil
	case "touchid enable":
		if !touchid.Supported {
			return errors.New("Touch ID unavailable in this build")
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("cannot open ~/.0pass")
	}
	m := model{path: path}
	automatic := args == "" && touchid.Supported && os.Getenv("SSH_CONNECTION") == ""
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		if args != "" {
			return errors.New("create a vault with 0pass first")
		}
		if err = m.createVault(); err != nil {
			return err
		}
	case err != nil || !info.Mode().IsRegular():
		return errors.New("expected a regular vault file in ~/.0pass")
	default:
		if err = m.unlock(local, automatic); err != nil {
			return err
		}
	}
	if args == "touchid enable" {
		if err := enroll(home, local, m.key); err != nil {
			return err
		}
		fmt.Println("Touch ID enabled. Run 0pass to unlock with your fingerprint.")
		return nil
	}
	if automatic {
		m.offerTouchID(home, local)
	}
	m.prepare()
	m.last = time.Now()
	final, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	if err != nil {
		return fmt.Errorf("terminal: %w", err)
	}
	if update := final.(model).approvedUpdate; update != nil {
		return update.install()
	}
	return nil
}

func readKey(prompt string) (string, error) {
	fmt.Print(prompt)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	defer clear(b)
	if err != nil || len(b) == 0 {
		return "", errors.New("master password required")
	}
	return string(b), nil
}

func (m *model) createVault() error {
	fmt.Println(bold("0pass") + " / Create your vault")
	fmt.Println("Choose a unique master password (16+ characters). Keep a recovery copy offline.")
	for {
		key, err := readKey("New master password: ")
		if err != nil {
			return err
		}
		if utf8.RuneCountInString(key) < 16 {
			fmt.Println("Use at least 16 characters.")
			continue
		}
		confirm, err := readKey("Confirm: ")
		if err != nil {
			return err
		}
		if key == confirm {
			m.key = key
			break
		}
		fmt.Println("Passwords did not match. Try again.")
	}
	m.data.Version = 1
	if err := vault.Save(m.path, m.key, m.data); err != nil {
		return errors.New("cannot create vault")
	}
	return nil
}

func (m *model) unlock(local string, automatic bool) error {
	if automatic {
		if blob, err := os.ReadFile(local); err == nil {
			key, err := touchid.Transform(false, blob)
			if err == nil {
				if data, err := vault.Load(m.path, key); err == nil {
					m.key = key
					m.data = data
					return nil
				}
			}
			fmt.Println("Touch ID did not unlock the vault. Enter your master password.")
		}
	}
	key, err := readKey("Master password: ")
	if err != nil {
		return err
	}
	data, err := vault.Load(m.path, key)
	if err != nil {
		if errors.Is(err, vault.ErrFormat) {
			return err
		}
		return errors.New("cannot unlock vault. Check the master password and vault file")
	}
	m.key = key
	m.data = data
	return nil
}

func skipTouchID(local string) error {
	if os.WriteFile(local+".skip", nil, 0600) != nil {
		return errors.New("cannot save Touch ID preference")
	}
	return nil
}

func (m *model) offerTouchID(home, local string) {
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		return
	}
	if _, err := os.Stat(local + ".skip"); !os.IsNotExist(err) || !touchid.Available() {
		return
	}
	fmt.Println("Unlock automatically on this Mac with your fingerprint.")
	fmt.Println("Your master password will still work. Keep it for recovery.")
	fmt.Print("Enable Touch ID? [Y/n] ")
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		if err := enroll(home, local, m.key); err != nil {
			m.status = err.Error()
		}
	case "n", "no":
		if err := skipTouchID(local); err != nil {
			m.status = err.Error()
		}
	}
}

func enroll(home, local, key string) error {
	blob, err := touchid.Transform(true, []byte(key))
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(home, ".0pass-enroll-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(blob)
	if closeErr := f.Close(); err != nil || closeErr != nil || os.Rename(f.Name(), local) != nil {
		return errors.New("cannot save Touch ID enrollment")
	}
	return nil
}
