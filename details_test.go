package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// What went wrong last time is still there after a restart.
func TestElvantoDetailsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := newStore(path)
	s.mu.Lock()
	s.save()
	s.mu.Unlock()
	s.flush()
	s.keepNote("It said: nope\nand more\n")
	for range 2 {
		s = newStore(path)
		if got := strings.Join(s.elvantoLog, "\n"); !strings.HasSuffix(got, "It said: nope\nand more") {
			t.Fatalf("%q", got)
		}
	}
}
