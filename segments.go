package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Tap is one thing that happened, as written in the log. Taps are only ever added.
type Tap struct {
	At time.Time `json:"t"`
	Do string    `json:"do"` // open, start, adjust, pause, resume, hide, show, undo, edit, load, finish, stop, end,
	// and for the section clock: hold, go, again (from zero) and drop (it doesn't count).
	// clear is from before sections, when clearing the stage also ended the segment
	Cue     string    `json:"cue,omitempty"`
	Label   string    `json:"label,omitempty"`
	Songs   string    `json:"songs,omitempty"`
	Planned int       `json:"planned,omitempty"` // start: seconds on the run sheet, or as set if it isn't on one
	Set     int       `json:"set,omitempty"`     // start and edit: seconds the timer was set to
	Was     int       `json:"was,omitempty"`     // edit: seconds before
	Finish  time.Time `json:"finish,omitzero"`   // start and edit: for timers that count to a time
	Hand    bool      `json:"hand,omitempty"`    // open: somebody tapped Start. start: the timer was already on screen then
	By      int       `json:"by,omitempty"`      // adjust: seconds
	Sheet   *Sheet    `json:"sheet,omitempty"`   // open and load
}

// Sheet is a loaded service run.
type Sheet struct {
	Name  string     `json:"name"`
	Date  string     `json:"date"` // 2026-12-27
	At    string     `json:"at"`   // 10:00:00
	Items []PlanItem `json:"items"`
}

func (s *Sheet) time(at string) (time.Time, bool) {
	if s == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s.Date+" "+at, time.Local)
	return t, err == nil
}

// Segment is one row of the summary. Durations are in seconds.
type Segment struct {
	Label   string    `json:"label"`
	Songs   string    `json:"songs,omitempty"` // for a song set
	Start   time.Time `json:"start"`
	Planned int       `json:"planned"`
	Until   string    `json:"until,omitempty"` // instead of Planned, for a timer that counts to a time
	Took    int       `json:"took"`
	Over    int       `json:"over"`
	Notes   []string  `json:"notes,omitempty"`
	Before  bool      `json:"before,omitempty"`  // before the service started
	Gap     bool      `json:"gap,omitempty"`     // no timer on screen
	Running bool      `json:"running,omitempty"` // still on screen
	Paused  bool      `json:"paused,omitempty"`  // running, but its clock is paused
	Unknown bool      `json:"unknown,omitempty"` // never stopped, so nobody knows how long it took
	Result  string    `json:"result"`            // over, ok, under, or empty
	Says    string    `json:"says"`              // the result in words
	cue     string
	part    time.Duration // the part going on now, to the millisecond
	prior   int           // seconds of the parts before it
}

type Line struct {
	At   time.Time `json:"t"`
	Kind string    `json:"kind"` // start, stop, change, note, or ignored for taps that didn't count
	Text string    `json:"text"`
}

// ServiceLog is what the log page shows for one service.
type ServiceLog struct {
	Name     string    `json:"name"`
	Start    time.Time `json:"start"`
	Segments []Segment `json:"segments"`
	Missed   []string  `json:"missed,omitempty"` // on the run sheet but never started
	Late     *int      `json:"late,omitempty"`   // seconds the finish was behind the run sheet
	Running  bool      `json:"running"`
	Record   bool      `json:"recording"`
	Planned  int       `json:"planned"` // totals of the segments that finished, without those before the service
	Took     int       `json:"took"`
	Over     int       `json:"over"`
	Result   string    `json:"result"` // of the whole service: over, ok, under, live, or empty
	Says     string    `json:"says"`
	Lines    []Line    `json:"lines"`
}

const (
	misTap     = 20 * time.Second // a timer up for less than this wasn't meant
	sameAgain  = 2 * time.Minute  // stopped and started again within this is one segment
	worthNote  = 30 * time.Second // a gap shorter than this isn't listed
	sameAdjust = 30 * time.Second // a string of +1 taps is one change
)

// run is one stretch of a timer being on screen.
type run struct {
	first   Tap
	from    time.Time // when it came on screen
	end     time.Time
	open    bool // still on screen
	touched bool // its stage countdown was paused or changed
	tally
	set   int
	extra time.Duration // time of sections skipped just before, which the report gives to this one
	line  int           // its line in the list
	notes []string
}

// tally is the section clock of a run.
type tally struct {
	start time.Time     // from, unless it was started again from zero
	held  time.Time     // paused since then. It stays set if the section ended like that
	away  time.Duration // paused before that
	lost  time.Duration // what was on the clock when it was started again
	again bool
}

func (r *run) paused(end time.Time) time.Duration {
	if r.held.IsZero() {
		return r.away
	}
	return r.away + end.Sub(r.held)
}

func (r *run) took(end time.Time) time.Duration { return end.Sub(r.start) - r.paused(end) }

// carryOn makes next, which is the same section, part of this run.
func (r *run) carryOn(next run) {
	if next.again {
		next.lost += r.took(r.end)
		r.tally = next.tally
	} else {
		r.away = r.paused(r.end) + next.away
		r.held = next.held
	}
	r.end, r.open = next.end, next.open
}

// meant says whether somebody used its buttons, so it wasn't just skipped past.
func (r run) meant() bool { return r.touched || r.again || r.away > 0 || !r.held.IsZero() }

func (r run) short() bool {
	limit := misTap
	if p := time.Duration(r.first.Planned) * time.Second / 3; p > 0 {
		limit = min(limit, p)
	}
	return !r.open && r.end.Sub(r.from) < limit
}

func hm(t time.Time) string { return t.Format("3:04 PM") }

func span(sec int) string {
	if sec < 0 {
		return "-" + span(-sec)
	}
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func amount(sec int) string {
	if sec%60 == 0 {
		return fmt.Sprintf("%d min", sec/60)
	}
	if sec < 60 {
		return fmt.Sprintf("%d sec", sec)
	}
	return span(sec)
}

func called(label string) string {
	if label == "" {
		return "Timer"
	}
	return label
}

// readTaps turns taps into the stretches each timer was on screen, and the plain list of what happened.
func readTaps(taps []Tap) (runs []run, lines []Line, sheet *Sheet) {
	say := func(at time.Time, kind, f string, a ...any) {
		lines = append(lines, Line{at, kind, fmt.Sprintf(f, a...)})
	}
	cur := func() *run {
		if n := len(runs); n > 0 && runs[n-1].open {
			return &runs[n-1]
		}
		return nil
	}
	stop := func(at time.Time) {
		if r := cur(); r != nil {
			r.open, r.end = false, at
		}
	}
	var adjusted, noted int // the line and total of the change being added to
	var last Tap
	var back func() // how to undo the last thing, unless it was a start or the end of a section
	for _, t := range taps {
		r := cur()
		switch t.Do {
		case "open", "load":
			if t.Sheet != nil {
				sheet = t.Sheet
			}
			if t.Hand {
				say(t.At, "note", "Report started")
			}
			if t.Do == "load" {
				say(t.At, "note", "Service run loaded")
			}
		case "start":
			stop(t.At)
			back = nil
			say(t.At, "start", "%s started", called(t.Label))
			n := run{first: t, from: t.At, tally: tally{start: t.At}, open: true, set: t.Set, line: len(lines) - 1}
			if t.Finish.IsZero() && t.Set != t.Planned {
				n.notes = append(n.notes, "Set to "+span(t.Set)+" before it started")
			}
			if t.Hand {
				n.notes = append(n.notes, "Already going when the report started")
			}
			runs = append(runs, n)
		case "stop":
			stop(t.At)
			say(t.At, "note", "Report stopped")
		case "finish":
			back = nil
			if r == nil {
				back = func() {}
			}
			stop(t.At)
			say(t.At, "note", "Service ended")
		case "hold", "go", "again":
			if r == nil {
				break
			}
			was, line := r.tally, len(lines)
			switch t.Do {
			case "hold":
				r.held = t.At
				say(t.At, "change", "%s: section time paused", called(r.first.Label))
			case "go":
				say(t.At, "change", "%s: section time resumed after %s", called(r.first.Label), amount(secs(t.At.Sub(r.held))))
				r.away, r.held = r.paused(t.At), time.Time{}
			case "again":
				r.tally = tally{start: t.At, lost: r.lost + r.took(t.At), again: true}
				say(t.At, "change", "%s: section time started again from 0:00", called(r.first.Label))
			}
			i := len(runs) - 1
			back = func() {
				runs[i].tally = was
				lines[line].Text += " (undone)"
				lines[line].Kind = "ignored"
			}
		case "drop": // all of it, as that's the time the phone was showing
			if r == nil {
				break
			}
			was, line, cue := runs, len(lines), r.first.Cue
			say(t.At, "stop", "%s cleared, not counted", called(r.first.Label))
			runs = slices.DeleteFunc(slices.Clone(runs), func(r run) bool { return r.first.Cue == cue })
			back = func() {
				runs = was
				lines[line].Text += " (undone)"
				lines[line].Kind = "ignored"
			}
		case "hide", "show":
			if r != nil && t.Do == "hide" {
				say(t.At, "change", "%s: stage cleared", called(r.first.Label))
				r.notes = append(r.notes, "Stage cleared at "+hm(t.At))
			} else if r != nil {
				say(t.At, "change", "%s: back on stage", called(r.first.Label))
			}
		case "clear", "end":
			if r == nil {
				break
			}
			stop(t.At)
			if t.Do == "clear" {
				say(t.At, "stop", "%s stopped", called(r.first.Label))
			}
		case "undo": // take back the last start, or the end
			if back != nil {
				back()
				back = nil
				break
			}
			n := len(runs)
			if r != nil {
				lines[r.line].Text += " (undone)"
				lines[r.line].Kind = "ignored"
				runs = runs[:n-1]
				if n > 1 && runs[n-2].end.Equal(r.from) {
					runs[n-2].open = true
				}
			} else if r == nil && n > 0 {
				runs[n-1].open = true
			}
			if c := cur(); c != nil {
				say(t.At, "change", "Undo: back to %s", called(c.first.Label))
			}
		case "pause", "resume":
			if r != nil {
				say(t.At, "change", "%s: stage countdown %sd", called(r.first.Label), t.Do)
				r.touched = true
				if t.Do == "pause" {
					r.notes = append(r.notes, "Stage countdown paused at "+hm(t.At))
				}
			}
		case "adjust":
			if r == nil {
				break
			}
			if last.Do == "adjust" && t.At.Sub(last.At) <= sameAdjust && adjusted == len(lines)-1 {
				noted += t.By
				lines = lines[:adjusted]
				r.notes = r.notes[:len(r.notes)-1]
				r.set -= noted - t.By
			} else {
				noted = t.By
			}
			what := amount(max(noted, -noted)) + " added"
			if noted < 0 {
				what = amount(-noted) + " taken off"
			}
			if noted == 0 {
				what = "changed and put back"
			}
			adjusted = len(lines)
			if r.first.Finish.IsZero() {
				say(t.At, "change", "%s: %s (%s to %s)", called(r.first.Label), what, span(r.set), span(r.set+noted))
			} else {
				say(t.At, "change", "%s: %s", called(r.first.Label), what)
			}
			r.set += noted
			r.touched = true
			r.notes = append(r.notes, what+" at "+hm(t.At))
		case "edit":
			text := called(t.Label) + " renamed"
			if !t.Finish.IsZero() {
				text = fmt.Sprintf("%s changed to finish at %s", called(t.Label), hm(t.Finish))
			} else if t.Set != t.Was {
				text = fmt.Sprintf("%s changed from %s to %s", called(t.Label), span(t.Was), span(t.Set))
			}
			say(t.At, "change", "%s", text)
			if r != nil && r.first.Cue == t.Cue {
				r.first.Label = t.Label
				if t.Finish.IsZero() && t.Set != t.Was {
					r.set += t.Set - t.Was
					r.notes = append(r.notes, fmt.Sprintf("Changed to %s at %s", span(t.Set), hm(t.At)))
				}
			}
		}
		last = t
	}
	return
}

// join makes one run of a timer that was stopped and started again, or tapped again while running.
func join(runs []run, lines []Line) (out []run) {
	for _, r := range runs {
		if n := len(out); n > 0 && out[n-1].first.Cue == r.first.Cue && r.from.Sub(out[n-1].end) <= sameAgain {
			p := &out[n-1]
			if gap := r.from.Sub(p.end).Round(time.Second); gap > 0 {
				p.notes = append(p.notes, fmt.Sprintf("Stopped and started again %s later", amount(int(gap.Seconds()))))
			} else {
				p.notes = append(p.notes, "Restarted at "+hm(r.from))
			}
			p.carryOn(r)
			p.notes = append(p.notes, r.notes...)
			continue
		}
		out = append(out, r)
	}
	return
}

// dropMisTaps removes timers that were only up for a moment, and gives their time to the segment they belong to.
func dropMisTaps(runs []run, lines []Line) (out []run) {
	for i := 0; i < len(runs); i++ {
		if !runs[i].short() {
			out = append(out, runs[i])
			continue
		}
		from := i
		for !runs[i].meant() && i+1 < len(runs) && runs[i+1].short() && !runs[i+1].meant() && runs[i+1].from.Equal(runs[i].end) {
			i++
		}
		n := len(out)
		joined := n > 0 && out[n-1].end.Equal(runs[from].from)
		var next *run
		if i+1 < len(runs) && runs[i+1].from.Equal(runs[i].end) {
			next = &runs[i+1]
		}
		why := " (up for a moment, not counted)"
		if joined && next != nil && next.first.Cue == out[n-1].first.Cue { // back to the one it interrupted
			why = " (mis-tap, not counted)"
			lines[next.line].Text = called(next.first.Label) + " back on"
			out[n-1].carryOn(*next)
			out[n-1].notes = append(out[n-1].notes, next.notes...)
		} else if runs[i].meant() {
			out = append(out, runs[i])
			continue
		} else if next != nil {
			why = " (skipped past, not counted)"
			next.extra = next.from.Sub(runs[from].from)
			next.from = runs[from].from
			if !next.again {
				next.start = next.from
			} else {
				next.extra = 0
			}
		}
		for _, r := range runs[from : i+1] {
			lines[r.line].Text += why
			lines[r.line].Kind = "ignored"
		}
		if strings.HasPrefix(why, " (mis") {
			i++ // next is already part of the segment before
		}
	}
	return
}

// workOut makes the summary from the taps. It has no clock or disk of its own, so better rules also
// improve old services. running is whether this service's timer is on screen now.
func workOut(taps []Tap, now time.Time, running bool) ServiceLog {
	runs, lines, sheet := readTaps(taps)
	runs = join(dropMisTaps(join(runs, lines), lines), lines)
	out := ServiceLog{Running: running, Segments: []Segment{}, Lines: append([]Line{}, lines...)}
	if len(taps) > 0 {
		out.Start = taps[0].At
	}
	begins, known := time.Time{}, false
	if sheet != nil {
		out.Name = sheet.Name
		if begins, known = sheet.time(sheet.At); known {
			out.Start = begins
		}
	}
	planned := map[string]PlanItem{}
	if sheet != nil {
		for _, it := range sheet.Items {
			planned[it.Label] = it
		}
	}
	row := map[string]int{}
	parts := map[string]int{}
	var ended time.Time
	for i, r := range runs {
		if i > 0 {
			if gap := r.from.Sub(ended); gap > worthNote {
				out.Segments = append(out.Segments, Segment{Label: "No timer", Start: ended, Took: secs(gap), Gap: true, Before: known && r.from.Before(begins)})
			}
		}
		end := r.end
		if r.open {
			end = now
		}
		ended = end
		took := secs(r.took(end))
		if away := secs(r.paused(end)); away > 0 {
			r.notes = append(r.notes, "Section time paused for "+amount(away)+", not counted")
		}
		running, paused := r.open && running, r.open && running && !r.held.IsZero()
		if j, ok := row[r.first.Cue]; ok { // back to an earlier one
			g := &out.Segments[j]
			if r.again { // from zero, so what it had before doesn't count either
				r.lost += time.Duration(g.Took) * time.Second
				if parts[r.first.Cue] > 1 {
					g.Notes = g.Notes[1:]
				}
				g.Over -= g.Took
				g.Took, g.Start, parts[r.first.Cue] = 0, r.start, 0
			}
			parts[r.first.Cue]++
			g.prior, g.part, g.Paused = g.Took, r.took(end)-r.extra, paused
			g.Took += took
			g.Over += took
			g.Running, g.Unknown = running, r.open && !running
			g.Notes = append(g.Notes, r.notes...)
			if parts[r.first.Cue] == 2 {
				g.Notes = append([]string{""}, g.Notes...)
			}
			if parts[r.first.Cue] > 1 {
				g.Notes[0] = fmt.Sprintf("In %d parts", parts[r.first.Cue])
			}
			g.noteAgain(r)
			continue
		}
		g := Segment{Label: called(r.first.Label), Songs: r.first.Songs, Start: r.start, Planned: r.first.Planned, Took: took, Over: took - r.first.Planned,
			Notes: r.notes, Running: running, Paused: paused, Unknown: r.open && !running, cue: r.first.Cue, part: r.took(end) - r.extra}
		g.noteAgain(r)
		if !r.first.Finish.IsZero() && r.first.Planned == 0 {
			g.Until = hm(r.first.Finish)
			g.Over = secs(end.Sub(r.first.Finish))
		}
		if known {
			g.Before = r.start.Before(begins)
			if at, ok := sheet.time(planned[r.first.Label].At); ok {
				g.Before = at.Before(begins)
			}
		}
		row[r.first.Cue], parts[r.first.Cue] = len(out.Segments), 1
		out.Segments = append(out.Segments, g)
	}
	if sheet == nil || len(runs) == 0 {
		return out
	}
	seen := map[string]bool{}
	for _, r := range runs {
		seen[r.first.Label] = true
	}
	var due time.Time
	for _, it := range sheet.Items {
		if at, ok := sheet.time(it.At); ok {
			due = at.Add(time.Duration(it.Seconds) * time.Second)
		}
		if it.Seconds > 0 && !seen[it.Label] {
			out.Missed = append(out.Missed, it.Label)
		}
	}
	if !runs[len(runs)-1].open && !due.IsZero() && ended.After(begins) {
		late := secs(ended.Sub(due))
		out.Late = &late
	}
	return out
}

func (g *Segment) noteAgain(r run) {
	if lost := secs(r.lost); r.again && lost > 0 {
		g.Notes = append(g.Notes, "Started again from 0:00 at "+hm(r.start)+", "+amount(lost)+" before that not counted")
	}
}

const onTime = 30 // seconds either way that still count as on time

func judge(over int) (result, says string) {
	switch {
	case over >= onTime:
		return "over", span(over) + " over"
	case over <= -onTime:
		return "under", span(-over) + " under"
	}
	return "ok", "On time"
}

// sumUp adds the totals and says how each segment and the whole service went, for the page and the PDF alike.
func (l *ServiceLog) sumUp(recording bool) {
	l.Record = recording
	lost := false
	for i := range l.Segments {
		g := &l.Segments[i]
		switch {
		case g.Gap:
		case g.Unknown:
			g.Says, lost = "Not stopped", true
		case g.Running:
			g.Result, g.Says = "live", "Now"
			if g.Paused {
				g.Says = "Paused"
			}
			if g.Over > 0 && (g.Planned > 0 || g.Until != "") {
				g.Result, g.Says = "over", span(g.Over)+" over so far"
			}
		case g.Planned == 0 && g.Until == "": // no length to compare with
			g.Says = "Took " + span(g.Took)
		default:
			g.Result, g.Says = judge(g.Over)
			if !g.Before && g.Until == "" {
				l.Planned += g.Planned
				l.Took += g.Took
				l.Over += g.Over
			}
		}
	}
	switch {
	case recording:
		l.Result, l.Says = "live", "Recording now"
	case lost:
		l.Says = "The last timer was never stopped"
	case l.Late != nil:
		l.Result, l.Says = judge(*l.Late)
		l.Says = map[string]string{"over": "Finished " + span(*l.Late) + " late", "ok": "Finished on time", "under": "Finished " + span(-*l.Late) + " early"}[l.Result]
	case l.Took > 0:
		l.Result, l.Says = judge(l.Over)
		if l.Result != "ok" {
			l.Says = "Ran " + l.Says
		}
	}
}

func secs(d time.Duration) int { return int(d.Round(time.Second) / time.Second) }
