package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Service is one read from Elvanto. Its timers are the cues that carry its ID.
type Service struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Date  string     `json:"date"` // 2027-01-03
	At    string     `json:"at"`   // 10:00:00
	Items []PlanItem `json:"-"`    // the plan, as last put in the list
	Next  []PlanItem `json:"-"`    // a newer plan, waiting for somebody to accept it
	Done  bool       `json:"done"` // ended with End service
}

// savedService also keeps what phones don't need.
type savedService struct {
	Service
	Items, Next []PlanItem
}

func (v *Service) sheet() *Sheet {
	return &Sheet{Name: v.Name, Date: v.Date, At: v.At, Items: v.Items}
}

func (v *Service) start() time.Time {
	t, _ := v.sheet().time(v.At)
	return t
}

func (s *Store) serviceByID(id string) *Service {
	if i := slices.IndexFunc(s.services, func(v Service) bool { return v.ID == id }); i >= 0 {
		return &s.services[i]
	}
	return nil
}

// of is which service a timer belongs to, or "" for one that isn't from Elvanto.
func (s *Store) of(cue string) string {
	if i := s.find(cue); i >= 0 {
		return s.cues[i].Service
	}
	return ""
}

func (s *Store) mine(service string) (out []Cue) {
	for _, c := range s.cues {
		if c.Service == service {
			out = append(out, c)
		}
	}
	return
}

const (
	lingers = 10 * time.Minute // a service that was ended stays up this long, to look over
	early   = time.Hour        // a service is the one to show from this long before it starts
	stale   = 4 * time.Hour    // and until this long after, if nobody ends it
)

// suggested is the service phones open on: the one going on, or else the next.
func (s *Store) suggested(now time.Time) string {
	if s.section != nil {
		return s.section.Service
	}
	if s.cur.Ended && now.Sub(s.cur.Last) < lingers && (s.cur.Service == "" || s.serviceByID(s.cur.Service) != nil) {
		return s.cur.Service
	}
	on, next := "", ""
	for i := range s.services { // in order of time
		v := &s.services[i]
		switch t := v.start(); {
		case v.Done || t.Before(now.Add(-stale)):
		case !t.After(now.Add(early)):
			on = v.ID
		case next == "":
			next = v.ID
		}
	}
	return cmp.Or(on, next)
}

// under says whether a service has been started, so its plan mustn't change by itself.
func (s *Store) under(id string) bool {
	return s.section != nil && s.section.Service == id || s.cur.Service == id && s.recording() != ""
}

// takeServices brings in what was read from Elvanto. A nil Items means that plan wasn't read this time.
func (s *Store) takeServices(list []Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, changed := s.now(), false
	for _, v := range list {
		if _, ok := v.sheet().time(v.At); !ok || v.ID == "" {
			continue
		}
		v.Name = tidy(v.Name)
		old := s.serviceByID(v.ID)
		if old == nil {
			s.services = append(s.services, Service{ID: v.ID, Name: v.Name, Date: v.Date, At: v.At})
			old, changed = &s.services[len(s.services)-1], true
		}
		live := s.under(v.ID)
		if !live && (old.Name != v.Name || old.Date != v.Date || old.At != v.At) {
			moved := old.At != v.At
			old.Name, old.Date, old.At, changed = v.Name, v.Date, v.At, true
			if moved { // what comes before the service depends on when it starts
				s.place(old.Items, v.ID, v.At)
			}
		}
		if v.Items == nil {
			continue
		}
		items := slices.Clone(v.Items)
		for i := range items {
			items[i].Label, items[i].Songs = tidy(items[i].Label), tidySongs(items[i].Songs)
		}
		switch {
		case slices.Equal(items, old.Items):
			changed = changed || old.Next != nil
			old.Next = nil
		case live:
			changed = changed || !slices.Equal(items, old.Next)
			old.Next = items
		case s.place(items, v.ID, old.At) == nil:
			old.Items, old.Next, changed = items, nil, true
		}
	}
	slices.SortStableFunc(s.services, func(a, b Service) int { return cmp.Compare(a.Date+a.At, b.Date+b.At) })
	changed = s.dropOldServices(now) || changed
	if changed {
		s.save()
	}
}

// dropOldServices forgets services from before yesterday, and their timers. Their reports stay.
func (s *Store) dropOldServices(now time.Time) bool {
	n, from := len(s.services), now.AddDate(0, 0, -1).Format(time.DateOnly)
	s.services = slices.DeleteFunc(s.services, func(v Service) bool { return v.Date < from && !s.under(v.ID) })
	if len(s.services) == n {
		return false
	}
	s.cues = slices.DeleteFunc(s.cues, func(c Cue) bool { return c.Service != "" && s.serviceByID(c.Service) == nil })
	return true
}

// takeNext is a phone accepting the plan that changed after the service started.
func (s *Store) takeNext(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.serviceByID(id)
	if v == nil || v.Next == nil {
		return nil
	}
	if err := s.place(v.Next, id, v.At); err != nil {
		return err
	}
	v.Items, v.Next = v.Next, nil
	if s.cur.Service == id {
		s.noteSheet(tidySheet(v.sheet()))
	}
	s.save()
	return nil
}

// place puts a plan in a service's list, in place of whatever is left untouched from the last one.
// The countdown on screen, and timers people added or edited, stay as they are.
//
// Before the service starts, people need to be ready by a time, however late the timer was tapped. So
// those items count down to when they should be done. From the start on, they count down their length.
func (s *Store) place(items []PlanItem, service, begins string) error {
	var keep, old, others []Cue
	at := -1
	for _, c := range s.cues {
		switch {
		case c.Service != service:
			others = append(others, c)
		case !c.Plan:
			keep = append(keep, c)
		default:
			if at < 0 {
				at = len(keep)
			}
			old = append(old, c)
		}
	}
	if at < 0 {
		at = len(keep)
	}
	if len(keep)+len(items) > maxCues {
		return errFull
	}
	base := newID()
	plan := make([]Cue, 0, len(items))
	for i, it := range items {
		c := Cue{ID: base + "-" + strconv.Itoa(i), Service: service, Label: tidy(it.Label), Kind: "length", Seconds: it.Seconds, Plan: true}
		c.From = PlanItem{Label: c.Label, Seconds: it.Seconds, At: it.At, Songs: tidySongs(it.Songs)}
		if c.Label == "" || c.Seconds < 0 || c.Seconds > 36000 {
			return errors.New("Couldn't load that service run")
		}
		if until := doneBy(it, begins); until != "" {
			c.Kind, c.Seconds, c.At, c.From.Until = "time", 0, until, until
		}
		// The same item keeps its ID, so the one on screen stays marked in the list.
		if j := slices.IndexFunc(old, func(o Cue) bool { return o.Label == c.Label }); j >= 0 {
			c.ID = old[j].ID
			old = slices.Delete(old, j, j+1)
		}
		plan = append(plan, c)
	}
	s.cues = append(others, slices.Insert(keep, at, plan...)...)
	return nil
}

// doneBy is when an item before the service has to be done, as 09:50 or 09:59:30. It's empty for the rest.
func doneBy(it PlanItem, begins string) string {
	at, err := time.Parse(time.TimeOnly, it.At)
	start, err2 := time.Parse(time.TimeOnly, begins)
	if err != nil || err2 != nil || it.Seconds == 0 || !at.Before(start) {
		return ""
	}
	return strings.TrimSuffix(at.Add(time.Duration(it.Seconds)*time.Second).Format(time.TimeOnly), ":00")
}

// follow moves the log over to the service a timer belongs to. Call it before noting the start.
func (s *Store) follow(id string) {
	v := s.serviceByID(id)
	if v == nil { // one of their own timers belongs to whatever is going on
		if s.recording() == "" && s.cur.Service != "" {
			s.cur.Service, s.cur.Sheet = "", nil
		}
		return
	}
	v.Done = false
	sheet := tidySheet(v.sheet())
	if s.cur.Service == id && s.cur.Sheet.key() == sheet.key() {
		return
	}
	s.cur.Service, s.cur.Sheet = id, sheet
	// After Stop, trying out next week's timers mustn't start a report.
	s.cur.Split = s.cur.ID != "" && (!s.cur.Stopped || sheet != nil && sheet.Date == s.now().Format(time.DateOnly))
}

// planItems turns the rows of an Elvanto plan into timers, by the same rules as assets/runsheet.js has
// for the PDF: songs that follow each other are one set, timed together.
func planItems(rows []planRow) []PlanItem {
	items := []PlanItem{}
	var songs []string // the songs so far, if the last item is one
	sets := 0
	for _, r := range rows {
		at, ok := clockTime(r.Time)
		sec, fine := lengthOf(r.Length)
		label := tidy(r.Label)
		if !ok || !fine || label == "" { // a heading
			continue
		}
		if !r.Song {
			if i := strings.LastIndex(label, " - "); i > 0 {
				label = label[:i]
			}
			songs = nil
		} else if songs = append(songs, label); len(songs) > 1 {
			set := &items[len(items)-1]
			if len(songs) == 2 {
				sets++
				set.Label = "Song set " + strconv.Itoa(sets)
			}
			set.Seconds += sec
			set.Songs = strings.Join(songs, " · ")
			continue
		}
		items = append(items, PlanItem{Label: label, Seconds: sec, At: at})
	}
	return items
}
