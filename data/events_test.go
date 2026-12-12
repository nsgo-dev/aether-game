package data

import (
	"testing"
	"time"
)

func TestEmbeddedFestivalScheduleParses(t *testing.T) {
	s, err := ParseFestivalSchedule(eventsYAML)
	if err != nil {
		t.Fatalf("events.yaml: %v", err)
	}
	if len(s.Windows) < 2 {
		t.Fatalf("events.yaml has %d festival windows, want >= 2", len(s.Windows))
	}
	festivals := map[uint8]bool{}
	for _, w := range s.Windows {
		festivals[w.Festival] = true
	}
	if len(festivals) < 2 {
		t.Fatalf("events.yaml schedules %d distinct festivals, want >= 2", len(festivals))
	}
}

func TestFestivalScheduleWindowsGapsAndWrap(t *testing.T) {
	s, err := ParseFestivalSchedule([]byte(`festivals:
  - {id: winter, festival: 2, start: "12-20", end: "01-10"}
  - {id: spring, festival: 1, start: "04-01", end: "04-15"}
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	at := func(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

	w, start, end, ok := s.Active(at(2027, time.January, 5, 8))
	if !ok || w.ID != "winter" || !start.Equal(at(2026, time.December, 20, 0)) || !end.Equal(at(2027, time.January, 10, 0)) {
		t.Fatalf("wrapped window: %v %s..%s ok=%v", w.ID, start, end, ok)
	}
	if _, _, _, ok := s.Active(at(2027, time.January, 10, 0)); ok {
		t.Fatal("a window is still open at its exclusive end")
	}
	if _, _, _, ok := s.Active(at(2027, time.February, 1, 0)); ok {
		t.Fatal("a window is open in the gap between festivals")
	}
	w, start, _, ok = s.Next(at(2027, time.February, 1, 0))
	if !ok || w.ID != "spring" || !start.Equal(at(2027, time.April, 1, 0)) {
		t.Fatalf("next window after the gap: %v %s ok=%v", w.ID, start, ok)
	}
	w, start, _, ok = s.Next(at(2027, time.May, 1, 0))
	if !ok || w.ID != "winter" || !start.Equal(at(2027, time.December, 20, 0)) {
		t.Fatalf("next window later in the year: %v %s ok=%v", w.ID, start, ok)
	}
}

func TestFestivalScheduleRejectsBadWindows(t *testing.T) {
	for name, src := range map[string]string{
		"one window":     `festivals: [{id: a, festival: 0, start: "01-01", end: "02-01"}]`,
		"overlap":        "festivals:\n  - {id: a, festival: 0, start: \"01-01\", end: \"03-01\"}\n  - {id: b, festival: 1, start: \"02-01\", end: \"04-01\"}\n",
		"bad festival":   "festivals:\n  - {id: a, festival: 9, start: \"01-01\", end: \"02-01\"}\n  - {id: b, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
		"bad date":       "festivals:\n  - {id: a, festival: 0, start: \"13-01\", end: \"02-01\"}\n  - {id: b, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
		"leap day":       "festivals:\n  - {id: a, festival: 0, start: \"02-29\", end: \"03-10\"}\n  - {id: b, festival: 1, start: \"04-01\", end: \"05-01\"}\n",
		"duplicate id":   "festivals:\n  - {id: a, festival: 0, start: \"01-01\", end: \"02-01\"}\n  - {id: a, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
		"empty window":   "festivals:\n  - {id: a, festival: 0, start: \"01-01\", end: \"01-01\"}\n  - {id: b, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
		"unknown field":  "festivals:\n  - {id: a, festival: 0, start: \"01-01\", end: \"02-01\", bonus: 3}\n  - {id: b, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
		"no festivals:":  `windows: []`,
		"missing a date": "festivals:\n  - {id: a, festival: 0, start: \"01-01\"}\n  - {id: b, festival: 1, start: \"03-01\", end: \"04-01\"}\n",
	} {
		if _, err := ParseFestivalSchedule([]byte(src)); err == nil {
			t.Errorf("%s: schedule accepted", name)
		}
	}
}
