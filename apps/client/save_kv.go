package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// kvBackend is the string key-value storage a kvProfileStore keeps saves in; core.Storage (localStorage on the web) satisfies it.
type kvBackend interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string) error
	RemoveItem(key string)
	Keys() []string
}

const kvSavePrefix = "aether.save.v1/"

type kvSaveRecord struct {
	SavedAt int64                       `json:"savedAt"`
	Snap    progression.ProfileSnapshot `json:"snap"`
}

// kvProfileStore is a progression.Store that persists each character as one JSON entry in a kvBackend. Reads are served from memory, so the embedded server's goroutine can call it at any time; writes go to the backend through post, which runs them on the goroutine that owns the backend (the NSGo engine goroutine for core.Storage).
type kvProfileStore struct {
	mu   sync.Mutex
	data map[string]kvSaveRecord

	kv   kvBackend
	post func(func())
	// onWriteErr runs on the posting goroutine when the backend refuses a write, such as a full localStorage quota.
	onWriteErr func(error)
}

// newKVProfileStore loads every save already in kv. Call it on the goroutine that owns kv. Entries that fail to decode are skipped and reported in the returned error alongside a usable store.
func newKVProfileStore(kv kvBackend, post func(func())) (*kvProfileStore, error) {
	s := &kvProfileStore{data: make(map[string]kvSaveRecord), kv: kv, post: post}
	var bad []string
	for _, key := range kv.Keys() {
		if !strings.HasPrefix(key, kvSavePrefix) {
			continue
		}
		raw, ok := kv.GetItem(key)
		if !ok {
			continue
		}
		var rec kvSaveRecord
		if err := json.Unmarshal([]byte(raw), &rec); err != nil || rec.Snap.Name == "" {
			bad = append(bad, strings.TrimPrefix(key, kvSavePrefix))
			continue
		}
		s.data[progression.CanonicalName(rec.Snap.Name)] = rec
	}
	if len(bad) > 0 {
		return s, fmt.Errorf("无法读取 %d 个损坏的存档：%s", len(bad), strings.Join(bad, "、"))
	}
	return s, nil
}

func (s *kvProfileStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.data[progression.CanonicalName(name)]
	return rec.Snap, ok, nil
}

func (s *kvProfileStore) Save(snap progression.ProfileSnapshot) error {
	if strings.TrimSpace(snap.Name) == "" {
		return errors.New("progression: cannot save profile with empty name")
	}
	key := progression.CanonicalName(snap.Name)
	s.mu.Lock()
	saved := time.Now().UnixNano()
	if prev, ok := s.data[key]; ok && saved <= prev.SavedAt {
		saved = prev.SavedAt + 1
	}
	rec := kvSaveRecord{SavedAt: saved, Snap: snap}
	s.data[key] = rec
	s.mu.Unlock()
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
	}
	value := string(raw)
	s.post(func() {
		if err := s.kv.SetItem(kvSavePrefix+key, value); err != nil && s.onWriteErr != nil {
			s.onWriteErr(err)
		}
	})
	return nil
}

// List returns every save, most recently saved first, as SQLStore does.
func (s *kvProfileStore) List() ([]progression.ProfileSnapshot, error) {
	s.mu.Lock()
	recs := make([]kvSaveRecord, 0, len(s.data))
	for _, rec := range s.data {
		recs = append(recs, rec)
	}
	s.mu.Unlock()
	slices.SortFunc(recs, func(a, b kvSaveRecord) int {
		switch {
		case a.SavedAt > b.SavedAt:
			return -1
		case a.SavedAt < b.SavedAt:
			return 1
		}
		return strings.Compare(a.Snap.Name, b.Snap.Name)
	})
	out := make([]progression.ProfileSnapshot, len(recs))
	for i, rec := range recs {
		out[i] = rec.Snap
	}
	return out, nil
}

func (s *kvProfileStore) Delete(name string) error {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	delete(s.data, key)
	s.mu.Unlock()
	s.post(func() { s.kv.RemoveItem(kvSavePrefix + key) })
	return nil
}

var _ progression.Store = (*kvProfileStore)(nil)
