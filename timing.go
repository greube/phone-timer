package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// timing remembers how long each step of showing a frame took over the last few minutes.
// Open /timing on the PC or a phone to see which step is slow.
type timing struct {
	mu     sync.Mutex
	frames []frameTime
	failed int
}

type frameTime struct {
	at               time.Time
	wake, draw, show time.Duration
}

const keepFrames = 600

func (t *timing) add(f frameTime, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !ok {
		t.failed++
	}
	if len(t.frames) >= keepFrames {
		t.frames = append(t.frames[:0], t.frames[1:]...)
	}
	t.frames = append(t.frames, f)
}

func (t *timing) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.frames) == 0 {
		return "Nothing has been shown yet. Start a timer, wait a minute, then reload this page.\n"
	}
	var b strings.Builder
	first, last := t.frames[0].at, t.frames[len(t.frames)-1].at
	fmt.Fprintf(&b, "Last %d updates of the bar, %s to %s. Failed: %d\n\n", len(t.frames), first.Format("15:04:05"), last.Format("15:04:05"), t.failed)
	row := func(name string, get func(frameTime) time.Duration) {
		var sum, worst time.Duration
		var when time.Time
		for _, f := range t.frames {
			d := get(f)
			sum += d
			if d >= worst {
				worst, when = d, f.at
			}
		}
		ms := func(d time.Duration) float64 { return float64(d) / 1e6 }
		fmt.Fprintf(&b, "%-28s average %7.1f ms   worst %7.1f ms at %s\n", name, ms(sum/time.Duration(len(t.frames))), ms(worst), when.Format("15:04:05"))
	}
	row("Woke late by", func(f frameTime) time.Duration { return f.wake })
	row("Drawing", func(f frameTime) time.Duration { return f.draw })
	row("Handing to Windows", func(f frameTime) time.Duration { return f.show })
	return b.String()
}
