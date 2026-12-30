package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// GitHub Actions sets both values when building a tagged release.
var (
	version     = "dev"
	releaseRepo string
)

type releaseUpdate struct {
	tag, file, digest string
	size              int64
}

func parseVersion(tag string) ([3]uint64, error) {
	var v [3]uint64
	_, err := fmt.Sscanf(tag, "v%d.%d.%d", &v[0], &v[1], &v[2])
	if err != nil || fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]) != tag {
		return v, errors.New("expected a stable version like v1.2.3")
	}
	return v, nil
}

func fetch(url string, timeout time.Duration) (io.ReadCloser, error) {
	client := http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return nil, errors.New("cannot reach GitHub")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func checkUpdate() (*releaseUpdate, error) {
	if releaseRepo == "" {
		return nil, errors.New("development build: install a GitHub release to enable updates")
	}
	current, err := parseVersion(version)
	if err != nil {
		return nil, err
	}
	body, err := fetch("https://api.github.com/repos/"+releaseRepo+"/releases/latest", 5*time.Second)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name, Digest string
			Size         int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(body, 2<<20)).Decode(&release); err != nil {
		return nil, errors.New("invalid GitHub release data")
	}
	latest, err := parseVersion(release.Tag)
	if err != nil {
		return nil, err
	}
	if slices.Compare(latest[:], current[:]) <= 0 {
		return nil, nil
	}

	file := "0pass-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	for _, asset := range release.Assets {
		if asset.Name == file && asset.Size > 0 && asset.Size <= 64<<20 && strings.HasPrefix(asset.Digest, "sha256:") {
			return &releaseUpdate{release.Tag, file, asset.Digest, asset.Size}, nil
		}
	}
	return nil, fmt.Errorf("no verifiable %s asset for %s", file, release.Tag)
}

func offerUpdate() error {
	update, err := checkUpdate()
	if err != nil {
		return err
	}
	if update == nil {
		fmt.Println("0pass", version, "is up to date")
		return nil
	}
	fmt.Printf("Update 0pass from %s to %s? [y/N] ", version, update.tag)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return update.install()
	}
	return nil
}

func (u releaseUpdate) install() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	fmt.Println("Downloading 0pass", u.tag)
	url := "https://github.com/" + releaseRepo + "/releases/download/" + u.tag + "/" + u.file
	body, err := fetch(url, 2*time.Minute)
	if err != nil {
		return err
	}
	defer body.Close()

	// Stage beside the running binary so a failed download leaves it intact.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".0pass-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(body, u.size+1))
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || n != u.size || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != u.digest {
		return errors.New("update download failed or checksum mismatch")
	}
	if err := os.Chmod(tmp.Name(), 0755); err != nil {
		return err
	}
	// Windows allows renaming a running executable, but not replacing it.
	if runtime.GOOS == "windows" {
		if err := os.Rename(path, path+".old"); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		if runtime.GOOS == "windows" {
			return errors.Join(err, os.Rename(path+".old", path))
		}
		return err
	}
	fmt.Println("Installed 0pass", u.tag)
	return nil
}
