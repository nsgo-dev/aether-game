package data

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

//go:embed events.yaml
var eventsYAML []byte

// FestivalCount is the number of festival themes a window may reference (progression.FestivalCatalog).
const FestivalCount = 3

// FestivalWindow is one yearly festival window from events.yaml. Start and End are "MM-DD" UTC dates; the window covers [Start 00:00, End 00:00) and wraps across New Year when End precedes Start.
type FestivalWindow struct {
	ID       string `yaml:"id"`
	Festival uint8  `yaml:"festival"`
	Start    string `yaml:"start"`
	End      string `yaml:"end"`

	startMonth, startDay int
	endMonth, endDay     int
}

// FestivalSchedule is the parsed events.yaml.
type FestivalSchedule struct {
	Windows []FestivalWindow
}

// ParseFestivalSchedule decodes and validates a festival schedule: every window needs a unique id, a known festival and valid non-equal dates, and no two windows may overlap.
func ParseFestivalSchedule(src []byte) (FestivalSchedule, error) {
	var doc struct {
		Festivals []FestivalWindow `yaml:"festivals"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return FestivalSchedule{}, fmt.Errorf("data: events.yaml: %w", err)
	}
	if len(doc.Festivals) < 2 {
		return FestivalSchedule{}, fmt.Errorf("data: events.yaml needs at least 2 festival windows, has %d", len(doc.Festivals))
	}
	seen := map[string]bool{}
	for i := range doc.Festivals {
		w := &doc.Festivals[i]
		if w.ID == "" || seen[w.ID] {
			return FestivalSchedule{}, fmt.Errorf("data: events.yaml window %d has an empty or duplicate id %q", i, w.ID)
		}
		seen[w.ID] = true
		if int(w.Festival) >= FestivalCount {
			return FestivalSchedule{}, fmt.Errorf("data: events.yaml window %s references festival %d of %d", w.ID, w.Festival, FestivalCount)
		}
		var err error
		if w.startMonth, w.startDay, err = parseMonthDay(w.Start); err != nil {
			return FestivalSchedule{}, fmt.Errorf("data: events.yaml window %s start: %w", w.ID, err)
		}
		if w.endMonth, w.endDay, err = parseMonthDay(w.End); err != nil {
			return FestivalSchedule{}, fmt.Errorf("data: events.yaml window %s end: %w", w.ID, err)
		}
		if w.Start == w.End {
			return FestivalSchedule{}, fmt.Errorf("data: events.yaml window %s opens and closes on the same day", w.ID)
		}
	}
	s := FestivalSchedule{Windows: doc.Festivals}
	// A non-leap and a leap year cover every calendar day; each day may belong to at most one window.
	for _, year := range []int{2027, 2028} {
		for d := time.Date(year, 1, 1, 12, 0, 0, 0, time.UTC); d.Year() == year; d = d.AddDate(0, 0, 1) {
			n := 0
			for _, w := range s.Windows {
				if _, _, ok := w.occurrence(d); ok {
					n++
				}
			}
			if n > 1 {
				return FestivalSchedule{}, fmt.Errorf("data: events.yaml windows overlap on %s", d.Format("01-02"))
			}
		}
	}
	return s, nil
}

func parseMonthDay(s string) (month, day int, err error) {
	t, err := time.Parse("01-02", s)
	if err != nil {
		return 0, 0, fmt.Errorf("%q is not an MM-DD date", s)
	}
	if t.Month() == time.February && t.Day() == 29 {
		return 0, 0, fmt.Errorf("%q does not exist every year", s)
	}
	return int(t.Month()), t.Day(), nil
}

// occurrence returns the [start, end) instance of w that contains now, if any.
func (w FestivalWindow) occurrence(now time.Time) (start, end time.Time, ok bool) {
	now = now.UTC()
	for _, y := range []int{now.Year() - 1, now.Year()} {
		start = time.Date(y, time.Month(w.startMonth), w.startDay, 0, 0, 0, 0, time.UTC)
		end = time.Date(y, time.Month(w.endMonth), w.endDay, 0, 0, 0, 0, time.UTC)
		if !end.After(start) {
			end = end.AddDate(1, 0, 0)
		}
		if !now.Before(start) && now.Before(end) {
			return start, end, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// Active returns the festival window open at now with the exact start and end of this year's occurrence, or ok=false when no festival runs at now.
func (s FestivalSchedule) Active(now time.Time) (w FestivalWindow, start, end time.Time, ok bool) {
	for _, w := range s.Windows {
		if start, end, ok := w.occurrence(now); ok {
			return w, start, end, true
		}
	}
	return FestivalWindow{}, time.Time{}, time.Time{}, false
}

// Next returns the first festival window that opens strictly after now, with its start and end.
func (s FestivalSchedule) Next(now time.Time) (w FestivalWindow, start, end time.Time, ok bool) {
	now = now.UTC()
	for _, cand := range s.Windows {
		for _, y := range []int{now.Year(), now.Year() + 1} {
			st := time.Date(y, time.Month(cand.startMonth), cand.startDay, 0, 0, 0, 0, time.UTC)
			if !st.After(now) {
				continue
			}
			en := time.Date(y, time.Month(cand.endMonth), cand.endDay, 0, 0, 0, 0, time.UTC)
			if !en.After(st) {
				en = en.AddDate(1, 0, 0)
			}
			if !ok || st.Before(start) {
				w, start, end, ok = cand, st, en, true
			}
			break
		}
	}
	return w, start, end, ok
}

var festivalSchedule = sync.OnceValues(func() (FestivalSchedule, error) { return ParseFestivalSchedule(eventsYAML) })

// Festivals returns the embedded festival schedule. The embedded file is validated by the package tests, so an error here means a broken build and panics.
func Festivals() FestivalSchedule {
	s, err := festivalSchedule()
	if err != nil {
		panic(err)
	}
	return s
}
