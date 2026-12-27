package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestStartStopReport(t *testing.T) {
	now := ten.Add(-10 * time.Minute)
	s := logStore(t, &now)
	step := func(d time.Duration) { now = now.Add(d) }
	s.saveCue(Cue{ID: "x", Kind: "length", Seconds: 600, Label: "X"}, -1)
	s.saveCue(Cue{ID: "y", Kind: "length", Seconds: 300, Label: "Y"}, -1)
	s.stopReport() // nothing to stop
	s.start("x")   // a rehearsal, recorded by itself
	step(time.Minute)
	s.startReport() // already on, from another phone
	s.stopReport()
	if one(t, s, 1); s.recording() != "" || s.timer == nil {
		t.Error("stop should end the report and leave the timer")
	}
	step(time.Minute)
	s.start("y")
	s.adjust(60)
	if l := one(t, s, 1); len(l.Segments) != 1 || l.Segments[0].Took != 60 || l.Segments[0].Unknown || l.Record {
		t.Error("logged after stop", table(l))
	}
	s.startReport()
	step(time.Minute)
	if l := one(t, s, 2); !l.Record || l.Says != "Recording now" || table(l) != "Y 1:00/5:00 running [Already on screen when the report started]" {
		t.Error(l.Says, table(l))
	}
	s.stopReport()
	s.startReport() // in the same second: still its own report
	s.stopReport()
	one(t, s, 3)
	s.flush()
	if s = newStore(s.path); !s.cur.Stopped {
		t.Error("a restart forgot it was stopped")
	}
	s.now = func() time.Time { return now }
	next := &Sheet{Name: "Next", Date: "2027-01-03", At: "10:00:00"}
	s.loadPlan([]PlanItem{{Label: "Z", Seconds: 60}}, next)
	s.start("x") // trying out next week's
	one(t, s, 3)
	step(3 * time.Hour)
	s.start("x") // the next service records itself if nobody taps Start
	if l := one(t, s, 4); !l.Record {
		t.Error("next service not recorded")
	}
	step(3 * time.Hour)
	if s.recording() != "" {
		t.Error("a forgotten report never ended")
	}
	s.startReport()
	one(t, s, 5)
}

func TestSumUp(t *testing.T) {
	for _, c := range []struct{ taps, result, says, segments string }{
		{"0 start A 5:00\n329 clear", "ok", "On time", "On time"},
		{"0 start A 5:00\n330 clear", "over", "Ran 0:30 over", "0:30 over"},
		{"0 start A 5:00\n200 start B 3:00\n380 clear", "under", "Ran 1:40 under", "1:40 under,On time"},
		{"0 start A 5:00", "", "The last timer was never stopped", "Not stopped"},
		{"0 stop", "", "", ""},
	} {
		l := workOut(script(t, c.taps), ten.Add(time.Hour), false)
		l.sumUp(false)
		var got []string
		for _, g := range l.Segments {
			got = append(got, g.Says)
		}
		if l.Result != c.result || l.Says != c.says || strings.Join(got, ",") != c.segments {
			t.Errorf("%q: %q %q %q", c.taps, l.Result, l.Says, got)
		}
	}
}

func TestReportPDF(t *testing.T) {
	long := ServiceLog{Name: strings.Repeat("Name ", 12), Start: ten, Missed: []string{"A", "B"}}
	for i := range 60 {
		long.Segments = append(long.Segments, Segment{Label: strings.Repeat("Wide", 15), Start: ten, Planned: 60, Took: 36000, Over: 35940, Notes: []string{strings.Repeat("note ", 30)}, Before: i > 50, Gap: i%9 == 8})
		long.Lines = append(long.Lines, Line{ten, "change", strings.Repeat("찬양 é ", 30)})
	}
	long.sumUp(false)
	for _, l := range []ServiceLog{{Start: ten}, long} {
		b, err := l.pdf()
		if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) || len(b) > 300<<10 {
			t.Error(err, len(b))
		}
	}
}
