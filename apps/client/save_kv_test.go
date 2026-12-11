package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

type fakeKV struct {
	items  map[string]string
	setErr error
}

func (f *fakeKV) GetItem(key string) (string, bool) { v, ok := f.items[key]; return v, ok }
func (f *fakeKV) SetItem(key, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.items[key] = value
	return nil
}
func (f *fakeKV) RemoveItem(key string) { delete(f.items, key) }
func (f *fakeKV) Keys() []string {
	keys := make([]string, 0, len(f.items))
	for k := range f.items {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func runNow(fn func()) { fn() }

func TestKVProfileStorePersistsAcrossReloads(t *testing.T) {
	kv := &fakeKV{items: map[string]string{"unrelated": "x"}}
	s, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Alice", Class: 1, Level: 7}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Bob", Class: 2, Level: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(progression.ProfileSnapshot{Name: "Alice", Class: 1, Level: 8}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := newKVProfileStore(kv, runNow)
	if err != nil {
		t.Fatal(err)
	}
	snap, ok, err := reloaded.Load("alice")
	if err != nil || !ok || snap.Level != 8 || snap.Class != 1 {
		t.Fatalf("expected Alice Lv.8 after reload, got ok=%v snap=%+v err=%v", ok, snap, err)
	}
	list, _ := reloaded.List()
	if len(list) != 2 || list[0].Name != "Alice" || list[1].Name != "Bob" {
		t.Fatalf("expected most recently saved first (Alice, Bob), got %+v", list)
	}

	if err := reloaded.Delete("Bob"); err != nil {
		t.Fatal(err)
	}
	again, _ := newKVProfileStore(kv, runNow)
	if _, ok, _ := again.Load("Bob"); ok {
		t.Fatal("deleted save came back after reload")
	}
	if _, ok := kv.items["unrelated"]; !ok {
		t.Fatal("store must not touch keys outside its prefix")
	}
	if err := again.Save(progression.ProfileSnapshot{Name: "  "}); err == nil {
		t.Fatal("expected empty-name save to fail")
	}
}

func TestKVProfileStoreReportsWriteFailuresAndCorruptEntries(t *testing.T) {
	kv := &fakeKV{items: map[string]string{kvSavePrefix + "broken": "{not json"}}
	s, err := newKVProfileStore(kv, runNow)
	if err == nil || s == nil {
		t.Fatalf("expected a usable store and an error naming the corrupt save, got store=%v err=%v", s, err)
	}
	var got error
	s.onWriteErr = func(e error) { got = e }
	kv.setErr = errors.New("quota exceeded")
	if err := s.Save(progression.ProfileSnapshot{Name: "Carol"}); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("expected the write failure to reach onWriteErr")
	}
	if _, ok, _ := s.Load("Carol"); !ok {
		t.Fatal("the in-memory copy must survive a failed backend write")
	}
}
