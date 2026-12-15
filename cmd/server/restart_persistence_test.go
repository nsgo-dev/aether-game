//go:build !js

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// runUntilStopped runs the dedicated server with rc and returns a stop function that shuts it down gracefully (flushing every save, social, sanction and report write) and returns run's error.
func runUntilStopped(t *testing.T, rc runConfig, waitAddr string) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx, rc, discardLogger()) }()
	stopped := false
	stop = func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-errCh:
			return err
		case <-time.After(30 * time.Second):
			t.Fatal("server did not stop")
			return nil
		}
	}
	t.Cleanup(func() { _ = stop() })
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("server exited early: %v", err)
		default:
		}
		if c, err := net.DialTimeout("tcp", waitAddr, 100*time.Millisecond); err == nil {
			_ = c.Close()
			return stop
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server never listened on %s", waitAddr)
	return nil
}

// socialState is everything the restart test compares, read through the live hubs (not the raw tables), normalized for comparison.
type socialState struct {
	Guild       progression.GuildRecord
	GuildOK     bool
	AylaFriends []string
	BrenFriends []string
	BrenInbound []progression.FriendRequestRecord
	AylaBlocks  []string
	Auctions    []progression.AuctionListing
	Sanctions   []progression.Sanction
	Reports     []progression.ReportRecord
	CatoMail    []progression.MailRecord
	BrenLockout progression.InstanceState
	Boards      [progression.BoardCount][]sim.LeaderRow
}

func captureSocialState(t *testing.T, hub *sim.LiveOpsHub, store progression.Store) socialState {
	t.Helper()
	soc := hub.Social()
	var st socialState
	st.Guild, _, st.GuildOK = soc.GuildOf("Ayla")
	st.AylaFriends, _, _ = soc.FriendState("Ayla")
	st.BrenFriends, _, st.BrenInbound = soc.FriendState("Bren")
	st.AylaBlocks = soc.BlockList("Ayla")
	rows, _ := soc.AuctionPage(&progression.Profile{}, 0)
	for _, r := range rows {
		if !r.Vendor {
			st.Auctions = append(st.Auctions, r.AuctionListing)
		}
	}
	st.Sanctions = hub.Sanctions()
	slices.SortFunc(st.Sanctions, func(a, b progression.Sanction) int {
		return strings.Compare(a.Target+string(rune('0'+a.Kind)), b.Target+string(rune('0'+b.Kind)))
	})
	var err error
	if st.Reports, _, err = hub.ListReports("", 0, 50); err != nil {
		t.Fatal(err)
	}
	cato, ok, err := store.Load("Cato")
	if err != nil || !ok {
		t.Fatalf("load Cato: %v %v", ok, err)
	}
	st.CatoMail = cato.Economy.Mails
	bren, ok, err := store.Load("Bren")
	if err != nil || !ok {
		t.Fatalf("load Bren: %v %v", ok, err)
	}
	st.BrenLockout = bren.Instance
	soc.RefreshLeaderboardsNow()
	st.Boards, _ = soc.Leaderboards("Ayla")
	return st
}

// normalizedJSON renders v as JSON with every timestamp reduced to UTC whole seconds, the precision the store keeps.
func normalizedJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	var walk func(any) any
	walk = func(n any) any {
		switch x := n.(type) {
		case map[string]any:
			for k, v := range x {
				x[k] = walk(v)
			}
		case []any:
			for i, v := range x {
				x[i] = walk(v)
			}
		case string:
			if ts, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return ts.UTC().Truncate(time.Second).Format(time.RFC3339)
			}
		}
		return n
	}
	out, err := json.MarshalIndent(walk(tree), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Guilds, friends, blocks, mail, Auction House listings, sanctions, reports, lockouts and leaderboards made on a running server over a SQLite database are equal after the server stops and a new one starts on the same database. Leaderboards are derived: the new server recomputes them from the saved characters at startup, so equality means the inputs survived.
func TestSocialStateSurvivesServerRestart(t *testing.T) {
	checkSocialRecovery(t, false)
}

func TestSocialStateSurvivesOnlineBackup(t *testing.T) {
	checkSocialRecovery(t, true)
}

func checkSocialRecovery(t *testing.T, fromBackup bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aether.db")
	store1, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Ayla", "Bren", "Cato", "Dara"} {
		snap := progression.ProfileSnapshot{Version: progression.SnapshotVersion, Name: name, Class: uint8(i % 3), Level: 20 + 5*i, Gold: 1000}
		if err := store1.Save(snap); err != nil {
			t.Fatal(err)
		}
	}

	wsAddr, metricsAddr := freeAddr(t), freeAddr(t)
	hub1 := sim.NewLiveOpsHub()
	cfg := baseServerCfg(store1)
	cfg.Ops = hub1
	rc := runConfig{wsAddr: wsAddr, metricsAddr: metricsAddr, serverCfg: cfg}
	if fromBackup {
		rc.adminToken, rc.backupDir, rc.backupKeep = adminTestToken, t.TempDir(), 1
	}
	stop1 := runUntilStopped(t, rc, metricsAddr)
	soc := hub1.Social()

	// Mail goes through a real client: Dara logs in over WebSocket and mails gold to the offline Cato.
	dara := dialPlayer(t, wsAddr, "Dara")
	stepSessions(t, "Dara seated", 20*time.Second, dara.HasSnapshot, dara)
	if err := dara.SendChat("/mail Cato 25"); err != nil {
		t.Fatal(err)
	}
	stepSessions(t, "Cato's mail saved", 15*time.Second, func() bool {
		snap, ok, _ := store1.Load("Cato")
		return ok && slices.ContainsFunc(snap.Economy.Mails, func(m progression.MailRecord) bool { return m.SenderName == "Dara" && m.Gold == 25 })
	}, dara)
	_ = dara.Close()
	stepSessions(t, "Dara logged out", 10*time.Second, func() bool {
		return strings.Contains(scrape(t, metricsAddr), "\naether_players_online 0\n")
	})

	// The social registries change as the rooms change them.
	// Presence as a room registers it: class and level from the save.
	for i, n := range []string{"Ayla", "Bren", "Cato"} {
		soc.SetOnline(nil, 0, sim.Presence{Name: n, Class: uint8(i % 3), Level: uint16(20 + 5*i)}, progression.LeaderboardScores{Level: uint32(20 + 5*i)})
	}
	if _, err := soc.RegisterGuild("Ayla", "晨风之誓", "CF", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := soc.JoinGuildByName("Bren", "晨风之誓"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := soc.RequestFriend("Ayla", "Bren", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := soc.RespondFriendRequest("Bren", "Ayla", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := soc.RequestFriend("Cato", "Bren", "let me in"); err != nil {
		t.Fatal(err)
	}
	if _, err := soc.Block("Ayla", "Cato"); err != nil {
		t.Fatal(err)
	}
	if _, err := soc.PostAuction("Bren", "mana-potion", 3, 150, 12); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Ayla", "Bren", "Cato"} {
		soc.SetOffline(nil, n)
	}
	if _, err := hub1.BanPlayerFor("Cato", "griefing", 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := hub1.MutePlayerFor("Bren", "spam", time.Hour); err != nil {
		t.Fatal(err)
	}
	hub1.LogChat("Cato", "world", "", "you all stink")
	if _, err := hub1.SubmitReport("Ayla", "Cato", protocol.ReportCategoryChat, "insults"); err != nil {
		t.Fatal(err)
	}
	// Raid and dungeon lockouts live in the character save.
	bren, _, err := store1.Load("Bren")
	if err != nil {
		t.Fatal(err)
	}
	bren.Instance.LockoutCycle = data.LockoutCycleKey(time.Now())
	bren.Instance.LockoutID = 4242
	bren.Instance.RaidBossMask = [4]uint8{0b101, 0, 0b1, 0}
	bren.Instance.DungeonLockMask = 0b10
	if err := store1.Save(bren); err != nil {
		t.Fatal(err)
	}
	if fromBackup {
		// Only the backup endpoint may drain pending changes here. Shutdown writes to the original database must not help recovery.
		code, out := adminHTTP(t, "http://"+metricsAddr, rc.adminToken, http.MethodPost, "/admin/backup", "")
		if code != http.StatusOK {
			t.Fatalf("online backup: %d %v", code, out)
		}
		raw, err := os.ReadFile(filepath.Join(rc.backupDir, out["file"].(string)))
		if err != nil {
			t.Fatal(err)
		}
		path = filepath.Join(t.TempDir(), "aether.db")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	} else if err := soc.Flush(); err != nil {
		t.Fatal(err)
	}
	before := captureSocialState(t, hub1, store1)
	if !before.GuildOK || len(before.AylaFriends) != 1 || len(before.BrenInbound) != 1 || len(before.AylaBlocks) != 1 || len(before.Auctions) != 1 ||
		len(before.Sanctions) != 2 || len(before.Reports) != 1 || len(before.Reports[0].ChatLog) != 1 || len(before.CatoMail) == 0 || before.BrenLockout.LockoutID != 4242 || len(before.Boards[0]) == 0 {
		t.Fatalf("setup did not reach every kind: %s", normalizedJSON(t, before))
	}

	if err := stop1(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := store1.Close(); err != nil {
		t.Fatal(err)
	}

	store2, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store2.Close() })
	hub2 := sim.NewLiveOpsHub()
	cfg2 := baseServerCfg(store2)
	cfg2.Ops = hub2
	ws2, metrics2 := freeAddr(t), freeAddr(t)
	stop2 := runUntilStopped(t, runConfig{wsAddr: ws2, metricsAddr: metrics2, serverCfg: cfg2}, metrics2)
	after := captureSocialState(t, hub2, store2)
	for _, kind := range []struct {
		name          string
		before, after any
	}{
		{"guild", before.Guild, after.Guild}, {"friends of Ayla", before.AylaFriends, after.AylaFriends},
		{"friends of Bren", before.BrenFriends, after.BrenFriends}, {"friend requests to Bren", before.BrenInbound, after.BrenInbound},
		{"blocks", before.AylaBlocks, after.AylaBlocks}, {"auctions", before.Auctions, after.Auctions},
		{"sanctions", before.Sanctions, after.Sanctions}, {"reports", before.Reports, after.Reports},
		{"mail", before.CatoMail, after.CatoMail}, {"lockouts", before.BrenLockout, after.BrenLockout},
		{"leaderboards", before.Boards, after.Boards},
	} {
		if b, a := normalizedJSON(t, kind.before), normalizedJSON(t, kind.after); b != a {
			t.Errorf("%s changed across the restart\nbefore: %s\nafter:  %s", kind.name, b, a)
		}
	}
	if after.GuildOK != before.GuildOK {
		t.Error("guild membership lost across the restart")
	}
	// The reloaded state is live, not just listed: the ban still refuses Cato and the mute still silences Bren.
	if _, banned := hub2.IsBanned("Cato"); !banned {
		t.Fatal("ban not enforced after restart")
	}
	if _, muted := hub2.IsMuted("Bren"); !muted {
		t.Fatal("mute not enforced after restart")
	}
	if err := stop2(); err != nil {
		t.Fatalf("stop 2: %v", err)
	}
}
