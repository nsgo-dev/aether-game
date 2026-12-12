package client

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// noteWorldClock records the time of day and weather carried by a Welcome's or a fresh snapshot's extension block (protocol.ExtTagWorldClock), received at now on the local clock. A payload equal to the last one keeps its original receipt time, so the extrapolated phase does not jump back. The caller holds s.mu.
func (s *Session) noteWorldClock(ext []protocol.ExtField, now time.Time) {
	v, ok := protocol.WorldClockFromExt(ext)
	if !ok {
		return
	}
	if s.hasWorldClock && v.Phase == s.worldClock.Phase && v.DayLengthSec == s.worldClock.DayLengthSec && slices.Equal(v.Weather, s.worldClock.Weather) {
		return
	}
	s.worldClock = v
	s.worldClockAt = now
	s.hasWorldClock = true
}

// WorldClock returns the latest time of day and per-biome weather the server announced; ok is false before the first Welcome or snapshot carrying it (an older server).
func (s *Session) WorldClock() (protocol.WorldClockView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.worldClock
	v.Weather = slices.Clone(v.Weather)
	return v, s.hasWorldClock
}

// DayFraction returns the server's time of day at local time now in [0, 1) (0 = midnight, 0.5 = noon): the last announced phase advanced by the time since it arrived, so the sun moves smoothly between snapshots. ok is false before the server announced a world clock.
func (s *Session) DayFraction(now time.Time) (float32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasWorldClock {
		return 0, false
	}
	return AdvanceDayFraction(s.worldClock, now.Sub(s.worldClockAt)), true
}

// AdvanceDayFraction returns the time of day of v advanced by elapsed real time (negative elapsed counts as 0), wrapped into [0, 1).
func AdvanceDayFraction(v protocol.WorldClockView, elapsed time.Duration) float32 {
	length := float64(max(v.DayLengthSec, 1))
	f := float64(v.Phase)/65536 + max(elapsed.Seconds(), 0)/length
	f -= math.Floor(f)
	if out := float32(f); out < 1 {
		return out
	}
	return 0
}
