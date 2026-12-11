package main

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// The instances-full queue reason from the server trailer is shown in the player's language with the queue position and wait.
func TestInstanceQueueNoticeIsLocalized(t *testing.T) {
	ext := protocol.ExtSet(nil, protocol.ExtTagInstanceQueue, protocol.AppendInstanceQueue(nil, protocol.InstanceQueueView{Reason: protocol.InstanceQueueFull, Position: 3, WaitSec: 42}))
	if got := instanceQueueNotice(ext); got != "副本房间已满，正在排队：第 3 位，已等待 42 秒" {
		t.Fatalf("zh-CN notice = %q", got)
	}
	withLocale(t, localeEn)
	if got := instanceQueueNotice(ext); !strings.Contains(got, "instances are full") || !strings.Contains(got, "position 3") || !strings.Contains(got, "42s") {
		t.Fatalf("en notice = %q", got)
	}
	if got := instanceQueueNotice(nil); got != "" {
		t.Fatalf("no trailer must mean no queue notice, got %q", got)
	}
	none := protocol.ExtSet(nil, protocol.ExtTagInstanceQueue, protocol.AppendInstanceQueue(nil, protocol.InstanceQueueView{Reason: protocol.InstanceQueueNone}))
	if got := instanceQueueNotice(none); got != "" {
		t.Fatalf("reason none must mean no queue notice, got %q", got)
	}
}

// Every itemization-ladder piece has a Chinese name and description instead of falling back to the English catalog text.
func TestItemizationLadderItemsHaveChineseText(t *testing.T) {
	for id := range proceduralGearIcons {
		if _, ok := lookupLocale("item", id); !ok {
			t.Errorf("item %s has no zh-CN name", id)
		}
		if _, ok := lookupLocale("itemdesc", id); !ok {
			t.Errorf("item %s has no zh-CN description", id)
		}
	}
}

// packDamaged reports whether a dungeon snapshot shows damage on a living add or credited to a player for an add it already killed (a wing run opens on a trash pack while the boss waits sealed).
func packDamaged(s protocol.Snapshot) bool {
	for _, a := range s.Adds {
		if a.HP < a.MaxHP {
			return true
		}
	}
	for _, p := range s.Players {
		if p.DamageDone > 0 {
			return true
		}
	}
	return false
}

// Every procedurally drawn gear icon is a full 64x64 image with a visible silhouette, and no two items render the same pixels.
func TestProceduralGearIconsAreDistinct(t *testing.T) {
	seen := make(map[string]string, len(proceduralGearIcons))
	for id := range proceduralGearIcons {
		if fn := itemIconFiles[id]; fn != proceduralGearIconPrefix+id {
			t.Fatalf("itemIconFiles[%q] = %q, want the procedural entry", id, fn)
		}
		src := itemIconSource(id)
		img := src.Pixels
		if img == nil || img.Bounds() != image.Rect(0, 0, 64, 64) {
			t.Fatalf("icon of %s is not a 64x64 RGBA image", id)
		}
		bright := 0
		for i := 0; i < len(img.Pix); i += 4 {
			if int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]) > 240 {
				bright++
			}
		}
		if bright < 150 {
			t.Fatalf("icon of %s has only %d lit pixels; the silhouette is missing", id, bright)
		}
		key := string(img.Pix)
		if prev, dup := seen[key]; dup {
			t.Fatalf("items %s and %s render identical icons", prev, id)
		}
		seen[key] = id
		if again := itemIconSource(id); again.Pixels != img || !bytes.Equal(again.Pixels.Pix, img.Pix) {
			t.Fatalf("icon of %s is not cached deterministically", id)
		}
	}
}
