package main

import (
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// updateFrom is where new versions come from: BackstageTimer.exe on the repo's download branch.
// The repo has to be public, because the backstage PC has no GitHub login.
var updateFrom = "https://api.github.com/repos/greube/phone-timer"

const updateFile = "BackstageTimer.exe"

type update struct{ base, sha string }

// fingerprint is what git calls the file's hash. GitHub lists it, so there's no version number to keep up.
func fingerprint(b []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(b))
	h.Write(b)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func fetch(url, accept string, limit time.Duration) ([]byte, error) {
	r, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", accept)
	r.Header.Set("User-Agent", "BackstageTimer")
	resp, err := (&http.Client{Timeout: limit}).Do(r)
	if err != nil {
		return nil, errors.New("Couldn't reach GitHub. Check this PC has internet.")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, errors.New("Couldn't find the update on GitHub. The phone-timer repo has to be public.")
	case 403, 429:
		return nil, errors.New("GitHub is busy. Try again later.")
	default:
		return nil, fmt.Errorf("GitHub had a problem (%d). Try again soon.", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return nil, errors.New("The download was cut off. Nothing was changed.")
	}
	return b, nil
}

// findUpdate returns nil if the program at path is already the one on GitHub.
func findUpdate(base, path string) (*update, error) {
	mine, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, err := fetch(base+"/contents?ref=download", "application/vnd.github+json", 15*time.Second)
	if err != nil {
		return nil, err
	}
	var files []struct{ Name, Sha string }
	json.Unmarshal(b, &files)
	for _, f := range files {
		if f.Name == updateFile {
			if f.Sha == fingerprint(mine) {
				return nil, nil
			}
			return &update{base, f.Sha}, nil
		}
	}
	return nil, errors.New("There's no program to download on GitHub.")
}

func previous(path string) string { return strings.TrimSuffix(path, ".exe") + " (previous).exe" }

// install swaps the new program in and keeps the old one beside it. Windows allows a running
// program to be renamed, but not overwritten.
func (u *update) install(path string) error {
	b, err := fetch(u.base+"/git/blobs/"+u.sha, "application/vnd.github.raw", 5*time.Minute)
	if err != nil {
		return err
	}
	if fingerprint(b) != u.sha || !strings.HasPrefix(string(b), "MZ") {
		return errors.New("The download was damaged. Nothing was changed.")
	}
	fresh := path + ".new"
	if err := os.WriteFile(fresh, b, 0o755); err != nil {
		os.Remove(fresh)
		return errors.New("Couldn't save the update. Move BackstageTimer.exe to a folder you can write to, such as Documents.")
	}
	os.Remove(previous(path))
	if err := os.Rename(path, previous(path)); err != nil {
		os.Remove(fresh)
		return fmt.Errorf("Couldn't replace the program: %v", err)
	}
	if err := os.Rename(fresh, path); err != nil {
		os.Rename(previous(path), path)
		os.Remove(fresh)
		return fmt.Errorf("Couldn't replace the program: %v", err)
	}
	return nil
}

// putBack undoes install.
func putBack(path string) error {
	os.Remove(path)
	return os.Rename(previous(path), path)
}
