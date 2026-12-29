package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGitHub serves one exe the way GitHub's API does.
func fakeGitHub(t *testing.T, listed, sent []byte, code int) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case code != 200:
			w.WriteHeader(code)
		case r.URL.Path == "/contents" && r.URL.Query().Get("ref") == "download":
			fmt.Fprintf(w, `[{"name":"README.md","sha":"x","size":1},{"name":"BackstageTimer.exe","sha":"%s","size":%d}]`, fingerprint(listed), len(listed))
		case r.URL.Path == "/git/blobs/"+fingerprint(listed) && r.Header.Get("Accept") == "application/vnd.github.raw":
			w.Write(sent)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestFingerprint(t *testing.T) {
	if f := fingerprint([]byte("hello\n")); f != "ce013625030ba8dba906f756967f9e9ca394464a" { // git hash-object
		t.Error(f)
	}
}

func TestUpdate(t *testing.T) {
	old, exe := []byte("MZ old"), []byte("MZ new program")
	dir := t.TempDir()
	path := filepath.Join(dir, "BackstageTimer.exe")
	os.WriteFile(path, old, 0o755)

	u, err := findUpdate(fakeGitHub(t, old, old, 200), path)
	if u != nil || err != nil {
		t.Error("already up to date", u, err)
	}
	for name, base := range map[string]string{
		"damaged download": fakeGitHub(t, exe, exe[:5], 200),
		"not a program":    fakeGitHub(t, []byte("oops"), []byte("oops"), 200),
	} {
		u, err := findUpdate(base, path)
		if err != nil || u == nil {
			t.Fatal(name, err)
		}
		if u.install(path) == nil {
			t.Error("installed a", name)
		}
		if b, _ := os.ReadFile(path); !bytes.Equal(b, old) {
			t.Error("exe changed by", name)
		}
	}

	u, err = findUpdate(fakeGitHub(t, exe, exe, 200), path)
	if err != nil || u == nil {
		t.Fatal(err)
	}
	if err := u.install(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, exe) {
		t.Error("not updated")
	}
	if b, _ := os.ReadFile(previous(path)); !bytes.Equal(b, old) {
		t.Error("previous version not kept")
	}
	if err := putBack(path); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, old) {
		t.Error("previous version not put back")
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Error("left files behind", l)
	}
}

func TestUpdateErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "BackstageTimer.exe")
	os.WriteFile(path, []byte("MZ"), 0o755)
	for code, want := range map[int]string{404: "public", 403: "later", 500: "500"} {
		if _, err := findUpdate(fakeGitHub(t, nil, nil, code), path); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(code, err)
		}
	}
	if _, err := findUpdate("http://127.0.0.1:1", path); err == nil || !strings.Contains(err.Error(), "internet") {
		t.Error(err)
	}
}
