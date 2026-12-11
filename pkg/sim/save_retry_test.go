package sim_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestFailedSaveIsRetriedOnLaterTicksWithoutAntiCheatAlerts(t *testing.T) {
	st := &faultInjectStore{saveErr: errors.New("disk full")}
	hub := sim.NewLiveOpsHub()
	w, err := sim.NewWorld(120, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetLiveOpsHub(hub)
	w.SetStartInHub(true)
	w.SetStore(st)
	peer := netplay.PeerID(30)
	if err := w.AddPlayer(peer, "重试玩家", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if w.PendingSaveRetries() != 1 {
		t.Fatalf("PendingSaveRetries = %d after failed save, want 1", w.PendingSaveRetries())
	}
	ups := w.DrainProfileUpdates()
	if up, ok := ups[peer]; !ok || !strings.Contains(up.LastNotice, "存档写入失败") {
		t.Fatalf("expected save-failure notice, got %+v", ups[peer].LastNotice)
	}
	if _, _, _, alerts := hub.Snapshot(); len(alerts) != 0 {
		t.Fatalf("store outage must not be pushed into the anti-cheat alert ring, got %v", alerts)
	}

	// Retries are bounded: at most one write per player per retry interval.
	callsBefore := st.saveCalls
	errsBefore := w.SaveErrorCount()
	interval := sim.DefaultTickRate * 5
	for range interval {
		w.Step()
	}
	// Gameplay may persist on its own, so allow a little slack; the point is that the retry loop does not write every tick.
	retried := st.saveCalls - callsBefore
	if retried < 1 || retried > 3 {
		t.Fatalf("expected one bounded retry within %d ticks, got %d Save calls", interval, retried)
	}
	if w.SaveErrorCount() <= errsBefore {
		t.Fatalf("failed retry must be counted, count=%d before=%d", w.SaveErrorCount(), errsBefore)
	}
	if ups := w.DrainProfileUpdates(); strings.Contains(ups[peer].LastNotice, "存档写入失败") {
		t.Fatal("save-failure notice must be sent once per outage, not on every retry")
	}

	// Once the store recovers the next retry persists the profile and clears the flag.
	st.saveErr = nil
	for range interval {
		w.Step()
	}
	if w.PendingSaveRetries() != 0 {
		t.Fatalf("PendingSaveRetries = %d after store recovered, want 0", w.PendingSaveRetries())
	}
	if !st.hasSnap || st.snap.Name != "重试玩家" {
		t.Fatalf("profile not persisted after recovery: has=%v name=%q", st.hasSnap, st.snap.Name)
	}
	callsAfterRecovery := st.saveCalls
	for range interval * 2 {
		w.Step()
	}
	if extra := st.saveCalls - callsAfterRecovery; extra > 2 {
		t.Fatalf("healthy profiles must not be re-saved by the retry loop, got %d extra calls", extra)
	}
}

func TestRemovePlayerPersistsProfile(t *testing.T) {
	st := &faultInjectStore{}
	w, err := sim.NewWorld(121, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStore(st)
	peer := netplay.PeerID(31)
	if err := w.AddPlayer(peer, "下线玩家", 1); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	before := st.saveCalls
	w.RemovePlayer(peer)
	if st.saveCalls != before+1 {
		t.Fatalf("RemovePlayer Save calls = %d, want 1", st.saveCalls-before)
	}
	if st.snap.Name != "下线玩家" {
		t.Fatalf("RemovePlayer persisted %q, want 下线玩家", st.snap.Name)
	}

	// A failed final save is still counted rather than silently dropped.
	if err := w.AddPlayer(peer, "下线玩家", 1); err != nil {
		t.Fatalf("re-AddPlayer: %v", err)
	}
	st.saveErr = errors.New("connection reset")
	errs := w.SaveErrorCount()
	w.RemovePlayer(peer)
	if w.SaveErrorCount() != errs+1 || w.LastSaveError() == nil {
		t.Fatalf("failed RemovePlayer save not recorded: count=%d before=%d", w.SaveErrorCount(), errs)
	}
	if w.PlayerCount() != 0 {
		t.Fatalf("player still seated after RemovePlayer, count=%d", w.PlayerCount())
	}
}
