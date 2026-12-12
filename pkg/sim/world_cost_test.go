package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

// gameserver.Host builds every room's match on its packet-routing goroutine, so the cost of NewWorld is a stall for every player on the server whenever a room opens. Re-parsing all of data/ per room made it about 147k allocations and 31 ms, and a burst of dungeon instances froze the hub for seconds on a slow host; with the shared bundle it is about 14k.
func TestNewWorldStaysCheapForTheRoutingGoroutine(t *testing.T) {
	if testing.Short() {
		t.Skip("allocation budget is measured in the full run")
	}
	if _, err := NewWorld(1, DefaultTickRate); err != nil {
		t.Fatal(err)
	}
	const maxAllocs = 40_000
	allocs := testing.AllocsPerRun(5, func() {
		if _, err := NewWorld(2, DefaultTickRate); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > maxAllocs {
		t.Fatalf("NewWorld made %.0f allocations, want at most %d: is it re-parsing the data tables per room?", allocs, maxAllocs)
	}
}

func TestSharedBundleIsParsedOnce(t *testing.T) {
	a, err := data.Shared()
	if err != nil {
		t.Fatal(err)
	}
	b, err := data.Shared()
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("data.Shared must return the same bundle every time")
	}
}
