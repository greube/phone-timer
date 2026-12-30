package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var ten = time.Date(2026, 12, 27, 10, 0, 0, 0, time.Local)

// script reads "0 start Preach 30:00", "90 clear" and so on. Times are seconds after ten.
func script(t *testing.T, s string) (taps []Tap) {
	t.Helper()
	for l := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		var at, m, sec int
		var do, a, b string
		n, _ := fmt.Sscan(l, &at, &do, &a, &b)
		tap := Tap{At: ten.Add(time.Duration(at) * time.Second), Do: do}
		if n > 2 {
			tap.Cue, tap.Label = a, a
		}
		if n > 3 {
			fmt.Sscanf(b, "%d:%d", &m, &sec)
			tap.Planned, tap.Set = m*60+sec, m*60+sec
		}
		if do == "adjust" {
			fmt.Sscan(a, &tap.By)
			tap.Cue, tap.Label = "", ""
		}
		taps = append(taps, tap)
	}
	return
}

func table(l ServiceLog) string {
	var out []string
	for _, g := range l.Segments {
		s := fmt.Sprintf("%s %s", strings.ReplaceAll(g.Label, " ", ""), span(g.Took))
		if !g.Gap {
			s += fmt.Sprintf("/%s", span(g.Planned))
		}
		if g.Running {
			s += " running"
		}
		if g.Unknown {
			s += " unknown"
		}
		if len(g.Notes) > 0 {
			s += " [" + strings.Join(g.Notes, "; ") + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func TestSegments(t *testing.T) {
	for _, c := range []struct{ name, taps, want string }{
		{"plain", "0 start A 5:00\n330 start B 3:00\n480 clear", "A 5:30/5:00 | B 2:30/3:00"},
		{"minutes added", "0 start A 5:00\n60 adjust 60\n65 adjust 60\n70 adjust 60\n500 clear",
			"A 8:20/5:00 [3 min added at 10:01 AM]"},
		{"added twice, apart", "0 start A 5:00\n60 adjust 60\n200 adjust -60\n300 clear",
			"A 5:00/5:00 [1 min added at 10:01 AM; 1 min taken off at 10:03 AM]"},
		{"undo a start", "0 start A 5:00\n100 start B 3:00\n105 undo\n300 clear", "A 5:00/5:00"},
		{"undo a clear", "0 start A 5:00\n100 clear\n110 undo\n300 clear", "A 5:00/5:00"},
		{"mis-tap and back", "0 start A 5:00\n100 start B 3:00\n110 start A 5:00\n300 clear", "A 5:00/5:00"},
		{"two mis-taps and back", "0 start A 5:00\n100 start B 3:00\n110 start C 3:00\n120 start A 5:00\n300 clear", "A 5:00/5:00"},
		{"skipped past", "0 start A 5:00\n300 start B 3:00\n310 start C 4:00\n550 clear", "A 5:00/5:00 | C 4:10/4:00"},
		{"short, but paused on purpose", "0 start A 5:00\n300 start B 3:00\n308 hold\n313 start C 3:00\n493 clear", "A 5:00/5:00 | B 0:08/3:00 [Section time paused for 5 sec, not counted] | C 3:00/3:00"},
		{"short, stage paused", "0 start A 5:00\n10 pause\n14 start B 3:00\n194 clear", "A 0:14/5:00 [Stage countdown paused at 10:00 AM] | B 3:00/3:00"},
		{"skipped past one, paused the next", "0 start A 5:00\n300 start B 3:00\n305 start C 3:00\n310 hold\n315 start D 3:00\n495 clear", "A 5:00/5:00 | C 0:10/3:00 [Section time paused for 5 sec, not counted] | D 3:00/3:00"},
		{"mis-tap, paused in a panic", "0 start A 5:00\n100 start B 3:00\n103 pause\n106 start A 5:00\n300 clear", "A 5:00/5:00"},
		{"skipped at the start", "0 start A 5:00\n5 start B 3:00\n180 clear", "B 3:00/3:00"},
		{"stopped quickly for good", "0 start A 5:00\n300 start B 3:00\n310 clear", "A 5:00/5:00"},
		{"stopped and started again", "0 start A 5:00\n100 clear\n125 start A 5:00\n400 clear",
			"A 6:40/5:00 [Stopped and started again 25 sec later]"},
		{"stopped quickly, started again", "0 start A 5:00\n5 clear\n15 start A 5:00\n300 clear",
			"A 5:00/5:00 [Stopped and started again 10 sec later]"},
		{"tapped again while running", "0 start A 5:00\n100 start A 5:00\n400 clear", "A 6:40/5:00 [Restarted at 10:01 AM]"},
		{"cleared, then another", "0 start A 5:00\n300 clear\n400 start B 3:00\n580 clear", "A 5:00/5:00 | Notimer 1:40 | B 3:00/3:00"},
		{"tiny gap", "0 start A 5:00\n300 clear\n320 start B 3:00\n500 clear", "A 5:00/5:00 | B 3:00/3:00"},
		{"stopped for long", "0 start A 5:00\n100 clear\n300 start A 5:00\n400 clear", "A 3:20/5:00 [In 2 parts] | Notimer 3:20"},
		{"back to it later", "0 start A 5:00\n200 start B 3:00\n300 start A 5:00\n400 start B 3:00\n500 start A 5:00\n600 clear",
			"A 6:40/5:00 [In 3 parts] | B 3:20/3:00 [In 2 parts]"},
		{"really short item", "0 start A 5:00\n300 start B 0:30\n315 start C 4:00\n555 clear", "A 5:00/5:00 | B 0:15/0:30 | C 4:00/4:00"},
		{"short item, mis-tapped", "0 start A 5:00\n100 start B 0:30\n105 start A 5:00\n300 clear", "A 5:00/5:00"},
		{"section paused", "0 start A 5:00\n60 hold\n190 go\n400 start B 3:00\n580 clear", "A 4:30/5:00 [Section time paused for 2:10, not counted] | B 3:00/3:00"},
		{"paused twice, ended paused", "0 start A 5:00\n60 hold\n70 go\n100 hold\n160 start B 3:00\n340 clear", "A 1:30/5:00 [Section time paused for 1:10, not counted] | B 3:00/3:00"},
		{"mis-tap while paused", "0 start A 5:00\n60 hold\n120 start B 3:00\n125 start A 5:00\n300 clear", "A 4:00/5:00 [Section time paused for 1 min, not counted]"},
		{"undo a start while paused", "0 start A 5:00\n60 hold\n120 start B 3:00\n123 undo\n180 go\n300 clear", "A 3:00/5:00 [Section time paused for 2 min, not counted]"},
		{"pause undone", "0 start A 5:00\n60 hold\n63 undo\n300 clear", "A 5:00/5:00"},
		{"resume undone", "0 start A 5:00\n60 hold\n120 go\n123 undo\n180 go\n300 clear", "A 3:00/5:00 [Section time paused for 2 min, not counted]"},
		{"again", "0 start W 1:00\n60 start A 5:00\n120 again\n420 clear", "W 1:00/1:00 | A 5:00/5:00 [Started again from 0:00 at 10:02 AM, 1 min before that not counted]"},
		{"again undone", "0 start A 5:00\n60 again\n63 undo\n300 clear", "A 5:00/5:00"},
		{"again when back to it", "0 start A 5:00\n200 start B 3:00\n300 start A 5:00\n340 again\n400 clear", "A 1:00/5:00 [Started again from 0:00 at 10:05 AM, 4 min before that not counted] | B 1:40/3:00"},
		{"dropped", "0 start A 5:00\n300 start B 3:00\n400 drop\n410 start B 3:00\n590 clear", "A 5:00/5:00 | Notimer 1:50 | B 3:00/3:00"},
		{"drop undone", "0 start A 5:00\n300 start B 3:00\n400 drop\n403 undo\n480 clear", "A 5:00/5:00 | B 3:00/3:00"},
		{"dropped, then ended", "0 start A 5:00\n300 start B 3:00\n400 drop\n410 finish\n412 undo\n420 finish", "A 5:00/5:00"},
		{"paused", "0 start A 5:00\n60 pause\n120 resume\n360 clear", "A 6:00/5:00 [Stage countdown paused at 10:01 AM]"},
	} {
		if g := table(workOut(script(t, c.taps), ten.Add(time.Hour), false)); g != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, g, c.want)
		}
	}
	on := script(t, "0 start A 5:00\n300 start B 3:00")
	if g := table(workOut(on, ten.Add(305*time.Second), true)); g != "A 5:00/5:00 | B 0:05/3:00 running" {
		t.Error(g) // too early to call it a mis-tap
	}
	if g := workOut(on, ten.Add(9*time.Hour), false); !g.Segments[1].Unknown || g.Late != nil {
		t.Error("left on all day", table(g))
	}
	if g := workOut(nil, ten, false); len(g.Segments) != 0 {
		t.Error(g)
	}
}

func TestSegmentsWithSheet(t *testing.T) {
	sheet := &Sheet{Name: "Sunday AM", Date: "2026-12-27", At: "10:00:00", Items: []PlanItem{
		{Label: "Music", Seconds: 600, At: "09:50:00"}, {Label: "A", Seconds: 300, At: "10:00:00"}, {Label: "B", Seconds: 180, At: "10:05:00"}, {Label: "C", Seconds: 60, At: "10:08:00"}}}
	taps := append([]Tap{{At: ten.Add(-time.Hour), Do: "open", Sheet: sheet}},
		script(t, "-590 start Music 10:00\n-4 start A 5:00\n400 start B 3:00\n600 clear")...)
	taps[2].Set = 360 // changed in the list before it started
	g := workOut(taps, ten.Add(time.Hour), false)
	if want := "Music 9:46/10:00 | A 6:44/5:00 [Set to 6:00 before it started] | B 3:20/3:00"; table(g) != want {
		t.Error(table(g))
	}
	if !g.Segments[0].Before || g.Segments[1].Before { // A was tapped 4 seconds early
		t.Error("before the service", g.Segments)
	}
	if g.Late == nil || *g.Late != 60 || g.Name != "Sunday AM" || !g.Start.Equal(ten) || strings.Join(g.Missed, ",") != "C" {
		t.Errorf("%+v", g)
	}
}

func TestLines(t *testing.T) {
	g := workOut(script(t, "0 start A 5:00\n60 adjust 60\n62 adjust 60\n100 start B 3:00\n105 start A 5:00\n200 start B 3:00\n203 undo\n300 clear"), ten, false)
	var got []string
	for _, l := range g.Lines {
		got = append(got, l.At.Format("4:05 ")+l.Text)
	}
	want := []string{"0:00 A started", "1:02 A: 2 min added (5:00 to 7:00)", "1:40 B started (mis-tap, not counted)", "1:45 A back on",
		"3:20 B started (undone)", "3:23 Undo: back to A", "5:00 A stopped"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Error(strings.Join(got, "\n"))
	}
}

func TestFinishTimeSegment(t *testing.T) {
	taps := script(t, "0 start A\n600 clear")
	taps[0].Finish = ten.Add(8 * time.Minute)
	g := workOut(taps, ten, false).Segments[0]
	if g.Until != "10:08 AM" || g.Over != 120 || g.Took != 600 {
		t.Errorf("%+v", g)
	}
}
