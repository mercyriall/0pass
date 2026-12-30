package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"0pass/internal/vault"
)

type repository string

func (dir repository) command(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = string(dir)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	return cmd
}

func (dir repository) run(args ...string) error {
	cmd := dir.command(args...)
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s failed in ~/.0pass: %w", args[0], err)
	}
	return nil
}

// Validate the same upstream revision we will fast-forward to. A remote
// deletion, symlink or plaintext replacement must not displace a local vault.
func (dir repository) fastForward(name string) error {
	if err := dir.run("fetch"); err != nil {
		return err
	}
	ref, err := dir.command("rev-parse", "--verify", "@{upstream}").Output()
	if err != nil {
		return errors.New("set an upstream branch for ~/.0pass first")
	}
	revision := strings.TrimSpace(string(ref))
	changes, err := dir.command("diff", "--name-status", "--no-renames", "HEAD..."+revision, "--", name).Output()
	if err != nil {
		return errors.New("cannot compare remote and local vault history")
	}
	if len(changes) > 0 {
		if changes[0] != 'M' && changes[0] != 'A' {
			return errors.New("sync stopped: upstream removed or changed the vault file type")
		}
		cmd := dir.command("cat-file", "blob", revision+":"+name)
		r, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		headerErr := vault.CheckHeader(r)
		_, readErr := io.Copy(io.Discard, r)
		if err = cmd.Wait(); err != nil || readErr != nil {
			return errors.New("cannot read upstream vault")
		}
		if headerErr != nil {
			return headerErr
		}
	}
	return dir.run("merge", "--ff-only", revision)
}

func syncVault(dir, path string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return errors.New("set up a private Git repository in ~/.0pass first")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("sync requires a regular ~/.0pass/vault.json.age file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	err = vault.CheckHeader(f)
	f.Close()
	if err != nil {
		return err
	}

	repo := repository(dir)
	name := filepath.Base(path)
	if err := repo.run("add", "--", name); err != nil {
		return err
	}
	if err := repo.run("diff", "--cached", "--quiet", "--", name); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return err
		}
		if err := repo.run("commit", "--only", "-m", "Update vault", "--", name); err != nil {
			return err
		}
	}
	if err := repo.fastForward(name); err != nil {
		return err
	}
	return repo.run("push")
}
