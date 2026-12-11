package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// The shop banner names the server's wish pool from the item table, so every pool item must exist there.
func TestWishPoolItemsExistInItemTable(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, stars := range []int{3, 4, 5} {
		ids := progression.WishPoolItemIDs(stars)
		if len(ids) == 0 {
			t.Fatalf("empty %d★ pool", stars)
		}
		for _, id := range ids {
			if _, ok := bundle.Items.Item(id); !ok {
				t.Fatalf("%d★ wish item %q is missing from items.yaml", stars, id)
			}
		}
	}
}
