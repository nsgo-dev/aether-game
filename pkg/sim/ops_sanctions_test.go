package sim_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func TestBanAndMuteExpire(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1750000000, 0)}
	hub := sim.NewLiveOpsHub()
	hub.SetClock(clock.Now)
	store := progression.NewMemoryStore()
	if err := hub.AttachSanctionStore(store); err != nil {
		t.Fatal(err)
	}

	rec := hub.MutePlayer("话痨", "刷屏", 10)
	if rec.RemainingMin != 10 {
		t.Fatalf("RemainingMin = %d, want 10", rec.RemainingMin)
	}
	hub.BanPlayer("外挂", "加速", 30)
	if _, muted := hub.IsMuted("话痨"); !muted {
		t.Fatal("fresh mute must be active")
	}
	clock.Advance(4 * time.Minute)
	_, _, bans, _ := hub.Snapshot()
	for _, b := range bans {
		if b.Target == "话痨" && b.RemainingMin != 6 {
			t.Fatalf("mute RemainingMin after 4m = %d, want 6", b.RemainingMin)
		}
	}
	clock.Advance(6 * time.Minute)
	if _, muted := hub.IsMuted("话痨"); muted {
		t.Fatal("a 10-minute mute must expire after 10 minutes")
	}
	if _, banned := hub.IsBanned("外挂"); !banned {
		t.Fatal("the 30-minute ban must still be active at 10 minutes")
	}
	// Sanction writes are queued off the caller's goroutine.
	if err := hub.FlushSanctions(); err != nil {
		t.Fatal(err)
	}
	list, _ := store.ListSanctions()
	if len(list) != 1 || list[0].Target != "外挂" {
		t.Fatalf("expired mute must be pruned from the store, got %+v", list)
	}
	clock.Advance(21 * time.Minute)
	if _, banned := hub.IsBanned("外挂"); banned {
		t.Fatal("the 30-minute ban must expire")
	}
	if _, _, bans, _ := hub.Snapshot(); len(bans) != 0 {
		t.Fatalf("expired sanctions must not be listed: %+v", bans)
	}
}

func TestSanctionsSurviveRestartAndPermanentBan(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1750000000, 0)}
	store := progression.NewMemoryStore()

	first := sim.NewLiveOpsHub()
	first.SetClock(clock.Now)
	if err := first.AttachSanctionStore(store); err != nil {
		t.Fatal(err)
	}
	if _, err := first.BanPlayerFor("永封号", "多次违规", 0); err != nil {
		t.Fatal(err)
	}
	first.BanPlayer("短封号", "警告", 60)
	first.MutePlayer("禁言号", "刷屏", 5)
	first.UnbanPlayer("短封号")
	if err := first.FlushSanctions(); err != nil {
		t.Fatal(err)
	}

	clock.Advance(10 * time.Minute)
	// A new hub on the same store stands in for a server restart.
	second := sim.NewLiveOpsHub()
	second.SetClock(clock.Now)
	if err := second.AttachSanctionStore(store); err != nil {
		t.Fatal(err)
	}
	if _, banned := second.IsBanned("永封号"); !banned {
		t.Fatal("a permanent ban must survive a restart")
	}
	if _, banned := second.IsBanned("短封号"); banned {
		t.Fatal("an unbanned player must stay unbanned after a restart")
	}
	if _, muted := second.IsMuted("禁言号"); muted {
		t.Fatal("a mute that expired while the server was down must not come back")
	}
	if _, muted := second.IsMuted("影刃·零"); muted {
		t.Fatal("attaching a store replaces the in-memory sample sanctions")
	}
	_, _, bans, _ := second.Snapshot()
	if len(bans) != 1 || bans[0].RemainingMin != 0 {
		t.Fatalf("permanent ban must be listed with RemainingMin 0: %+v", bans)
	}
	if list, _ := store.ListSanctions(); len(list) != 1 {
		t.Fatalf("expired records must be dropped from the store on load: %+v", list)
	}
}

type failingSanctionStore struct{ progression.MemoryStore }

func (*failingSanctionStore) SaveSanction(progression.Sanction) error { return errors.New("disk full") }

func TestBanPersistFailureIsReportedButEnforced(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	if err := hub.AttachSanctionStore(&failingSanctionStore{}); err != nil {
		t.Fatal(err)
	}
	if _, err := hub.BanPlayerFor("目标", "测试", time.Hour); err == nil {
		t.Fatal("a persistence failure must be reported")
	}
	if _, banned := hub.IsBanned("目标"); !banned {
		t.Fatal("the ban must still be enforced in memory")
	}
}

func TestSanctionListenersSeeBans(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	var got []string
	hub.OnSanction(func(target string, kind uint8, _ string) {
		if kind == 0 {
			got = append(got, target)
		}
	})
	hub.BanPlayer("甲", "", 0)
	hub.MutePlayer("乙", "", 0)
	if _, ok := hub.ReviewReport(0, true); !ok {
		t.Fatal("ReviewReport")
	}
	if len(got) != 2 || got[0] != "甲" {
		t.Fatalf("ban listeners = %v, want the direct ban and the upheld report", got)
	}
}
