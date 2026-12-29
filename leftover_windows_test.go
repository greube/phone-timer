package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("PRETEND_BROWSER") != "" {
		time.Sleep(time.Minute)
		return
	}
	os.Exit(m.Run())
}

func TestCloseLeftovers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "With space", "EastTimers", "elvanto")
	start := func(name string, args ...string) chan error {
		to := filepath.Join(t.TempDir(), name)
		from, _ := os.Open(os.Args[0])
		f, _ := os.Create(to)
		io.Copy(f, from)
		f.Close()
		from.Close()
		c := exec.Command(to, args...)
		c.Env = append(os.Environ(), "PRETEND_BROWSER=1")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill() })
		gone := make(chan error, 1)
		go func() { gone <- c.Wait() }()
		return gone
	}
	left := start("msedge.exe", "--no-first-run", "--user-data-dir="+dir, "about:blank")
	others := map[string]chan error{
		"normal":  start("msedge.exe"),
		"test's":  start("msedge.exe", "--user-data-dir="+dir+"-test"),
		"not one": start("notepad.exe", "--user-data-dir="+dir),
	}
	time.Sleep(time.Second)
	if n := closeLeftovers(dir); n != 1 {
		t.Error("ended", n)
	}
	select {
	case <-left:
	case <-time.After(3 * time.Second):
		t.Error("the leftover is still there")
	}
	for name, c := range others {
		select {
		case <-c:
			t.Error("closed somebody else's:", name)
		default:
		}
	}
	if n := closeLeftovers(dir); n != 0 {
		t.Error("ended again", n)
	}
}
