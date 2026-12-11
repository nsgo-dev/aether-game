package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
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

// Key prefixes of the social registries (progression.SocialStore) in the kvBackend; each record is one JSON entry.
const (
	kvGuildPrefix   = "aether.guild.v1/"
	kvAuctionPrefix = "aether.ah.v1/"
	kvLetterPrefix  = "aether.ahletter.v1/"
	kvFriendPrefix  = "aether.friend.v1/"
	kvPendingPrefix = "aether.pending.v1/"
)

// kvProfileStore is a progression.Store (and progression.SocialStore, so guilds, the Auction House, friends and pending social state survive a reload on the web) that persists each record as one JSON entry in a kvBackend. Reads are served from memory, so the embedded server's goroutine can call it at any time; writes go to the backend through post, which runs them on the goroutine that owns the backend (the NSGo engine goroutine for core.Storage).
type kvProfileStore struct {
	mu   sync.Mutex
	data map[string]kvSaveRecord

	guilds   map[string]progression.GuildRecord
	auctions map[uint32]progression.AuctionListing
	letters  map[uint64]progression.AuctionLetter
	links    map[[2]string]progression.FriendLink
	pending  map[[2]string]progression.SocialPending

	kv   kvBackend
	post func(func())
	// onWriteErr runs on the posting goroutine when the backend refuses a write, such as a full localStorage quota.
	onWriteErr func(error)
}

// newKVProfileStore loads every save already in kv. Call it on the goroutine that owns kv. Entries that fail to decode are skipped and reported in the returned error alongside a usable store.
func newKVProfileStore(kv kvBackend, post func(func())) (*kvProfileStore, error) {
	s := &kvProfileStore{
		data:     make(map[string]kvSaveRecord),
		guilds:   make(map[string]progression.GuildRecord),
		auctions: make(map[uint32]progression.AuctionListing),
		letters:  make(map[uint64]progression.AuctionLetter),
		links:    make(map[[2]string]progression.FriendLink),
		pending:  make(map[[2]string]progression.SocialPending),
		kv:       kv,
		post:     post,
	}
	var bad []string
	for _, key := range kv.Keys() {
		if s.loadSocialEntry(key) {
			continue
		}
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

// SaveBatch stores every snapshot in memory under one lock and posts their writes as one backend job, so the embedded server sees all of them or none.
func (s *kvProfileStore) SaveBatch(snaps []progression.ProfileSnapshot) error {
	for _, snap := range snaps {
		if strings.TrimSpace(snap.Name) == "" {
			return errors.New("progression: cannot save profile with empty name")
		}
	}
	keys := make([]string, len(snaps))
	values := make([]string, len(snaps))
	s.mu.Lock()
	recs := make([]kvSaveRecord, len(snaps))
	for i, snap := range snaps {
		key := progression.CanonicalName(snap.Name)
		saved := time.Now().UnixNano()
		if prev, ok := s.data[key]; ok && saved <= prev.SavedAt {
			saved = prev.SavedAt + 1
		}
		recs[i] = kvSaveRecord{SavedAt: saved, Snap: snap}
		raw, err := json.Marshal(recs[i])
		if err != nil {
			s.mu.Unlock()
			return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
		}
		keys[i], values[i] = kvSavePrefix+key, string(raw)
	}
	for i, snap := range snaps {
		s.data[progression.CanonicalName(snap.Name)] = recs[i]
	}
	s.mu.Unlock()
	s.post(func() {
		for i := range keys {
			if err := s.kv.SetItem(keys[i], values[i]); err != nil {
				if s.onWriteErr != nil {
					s.onWriteErr(err)
				}
				return
			}
		}
	})
	return nil
}

// loadSocialEntry decodes key into the social registries when it carries a social prefix and reports whether it did. Undecodable entries are skipped: they only hold registry rows the hub can live without.
func (s *kvProfileStore) loadSocialEntry(key string) bool {
	var dst any
	switch {
	case strings.HasPrefix(key, kvGuildPrefix):
		dst = new(progression.GuildRecord)
	case strings.HasPrefix(key, kvAuctionPrefix):
		dst = new(progression.AuctionListing)
	case strings.HasPrefix(key, kvLetterPrefix):
		dst = new(progression.AuctionLetter)
	case strings.HasPrefix(key, kvFriendPrefix):
		dst = new(progression.FriendLink)
	case strings.HasPrefix(key, kvPendingPrefix):
		dst = new(progression.SocialPending)
	default:
		return false
	}
	raw, ok := s.kv.GetItem(key)
	if !ok || json.Unmarshal([]byte(raw), dst) != nil {
		return true
	}
	switch v := dst.(type) {
	case *progression.GuildRecord:
		if v.Key() != "" {
			s.guilds[v.Key()] = *v
		}
	case *progression.AuctionListing:
		s.auctions[v.ID] = *v
	case *progression.AuctionLetter:
		s.letters[v.ID] = *v
	case *progression.FriendLink:
		s.links[[2]string{v.FromKey(), v.ToKey()}] = *v
	case *progression.SocialPending:
		s.pending[[2]string{v.Kind, v.Target}] = *v
	}
	return true
}

// putSocial posts the JSON of v under key; the caller has already updated the in-memory registry.
func (s *kvProfileStore) putSocial(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("progression: encode %s: %w", key, err)
	}
	value := string(raw)
	s.post(func() {
		if err := s.kv.SetItem(key, value); err != nil && s.onWriteErr != nil {
			s.onWriteErr(err)
		}
	})
	return nil
}

func (s *kvProfileStore) removeSocial(key string) {
	s.post(func() { s.kv.RemoveItem(key) })
}

func kvPairKey(a, b string) string { return url.PathEscape(a) + "/" + url.PathEscape(b) }

// SaveGuild implements progression.SocialStore.
func (s *kvProfileStore) SaveGuild(g progression.GuildRecord) error {
	key := g.Key()
	if key == "" {
		return errors.New("progression: empty guild name")
	}
	g = g.Clone()
	s.mu.Lock()
	s.guilds[key] = g
	s.mu.Unlock()
	return s.putSocial(kvGuildPrefix+url.PathEscape(key), g)
}

// DeleteGuild implements progression.SocialStore.
func (s *kvProfileStore) DeleteGuild(name string) error {
	key := progression.CanonicalName(name)
	s.mu.Lock()
	delete(s.guilds, key)
	s.mu.Unlock()
	s.removeSocial(kvGuildPrefix + url.PathEscape(key))
	return nil
}

// ListGuilds implements progression.SocialStore.
func (s *kvProfileStore) ListGuilds() ([]progression.GuildRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]progression.GuildRecord, 0, len(s.guilds))
	for _, k := range slices.Sorted(maps.Keys(s.guilds)) {
		out = append(out, s.guilds[k].Clone())
	}
	return out, nil
}

// SaveAuction implements progression.SocialStore.
func (s *kvProfileStore) SaveAuction(a progression.AuctionListing) error {
	s.mu.Lock()
	s.auctions[a.ID] = a
	s.mu.Unlock()
	return s.putSocial(kvAuctionPrefix+strconv.FormatUint(uint64(a.ID), 10), a)
}

// DeleteAuction implements progression.SocialStore.
func (s *kvProfileStore) DeleteAuction(id uint32) error {
	s.mu.Lock()
	delete(s.auctions, id)
	s.mu.Unlock()
	s.removeSocial(kvAuctionPrefix + strconv.FormatUint(uint64(id), 10))
	return nil
}

// ListAuctions implements progression.SocialStore.
func (s *kvProfileStore) ListAuctions() ([]progression.AuctionListing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]progression.AuctionListing, 0, len(s.auctions))
	for _, id := range slices.Sorted(maps.Keys(s.auctions)) {
		out = append(out, s.auctions[id])
	}
	return out, nil
}

// SaveAuctionLetter implements progression.SocialStore.
func (s *kvProfileStore) SaveAuctionLetter(l progression.AuctionLetter) error {
	s.mu.Lock()
	s.letters[l.ID] = l
	s.mu.Unlock()
	return s.putSocial(kvLetterPrefix+strconv.FormatUint(l.ID, 10), l)
}

// DeleteAuctionLetter implements progression.SocialStore.
func (s *kvProfileStore) DeleteAuctionLetter(id uint64) error {
	s.mu.Lock()
	delete(s.letters, id)
	s.mu.Unlock()
	s.removeSocial(kvLetterPrefix + strconv.FormatUint(id, 10))
	return nil
}

// ListAuctionLetters implements progression.SocialStore.
func (s *kvProfileStore) ListAuctionLetters() ([]progression.AuctionLetter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]progression.AuctionLetter, 0, len(s.letters))
	for _, id := range slices.Sorted(maps.Keys(s.letters)) {
		out = append(out, s.letters[id])
	}
	return out, nil
}

// SaveFriendLink implements progression.SocialStore.
func (s *kvProfileStore) SaveFriendLink(l progression.FriendLink) error {
	k := [2]string{l.FromKey(), l.ToKey()}
	s.mu.Lock()
	s.links[k] = l
	s.mu.Unlock()
	return s.putSocial(kvFriendPrefix+kvPairKey(k[0], k[1]), l)
}

// DeleteFriendLink implements progression.SocialStore.
func (s *kvProfileStore) DeleteFriendLink(from, to string) error {
	k := [2]string{progression.CanonicalName(from), progression.CanonicalName(to)}
	s.mu.Lock()
	delete(s.links, k)
	s.mu.Unlock()
	s.removeSocial(kvFriendPrefix + kvPairKey(k[0], k[1]))
	return nil
}

// ListFriendLinks implements progression.SocialStore.
func (s *kvProfileStore) ListFriendLinks() ([]progression.FriendLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]progression.FriendLink, 0, len(s.links))
	for _, k := range slices.SortedFunc(maps.Keys(s.links), comparePair) {
		out = append(out, s.links[k])
	}
	return out, nil
}

// SaveSocialPending implements progression.SocialStore.
func (s *kvProfileStore) SaveSocialPending(p progression.SocialPending) error {
	p.Payload = slices.Clone(p.Payload)
	k := [2]string{p.Kind, p.Target}
	s.mu.Lock()
	s.pending[k] = p
	s.mu.Unlock()
	return s.putSocial(kvPendingPrefix+kvPairKey(k[0], k[1]), p)
}

// DeleteSocialPending implements progression.SocialStore.
func (s *kvProfileStore) DeleteSocialPending(kind, target string) error {
	s.mu.Lock()
	delete(s.pending, [2]string{kind, target})
	s.mu.Unlock()
	s.removeSocial(kvPendingPrefix + kvPairKey(kind, target))
	return nil
}

// ListSocialPending implements progression.SocialStore.
func (s *kvProfileStore) ListSocialPending() ([]progression.SocialPending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]progression.SocialPending, 0, len(s.pending))
	for _, k := range slices.SortedFunc(maps.Keys(s.pending), comparePair) {
		p := s.pending[k]
		p.Payload = slices.Clone(p.Payload)
		out = append(out, p)
	}
	return out, nil
}

func comparePair(a, b [2]string) int {
	if c := strings.Compare(a[0], b[0]); c != 0 {
		return c
	}
	return strings.Compare(a[1], b[1])
}

var (
	_ progression.Store       = (*kvProfileStore)(nil)
	_ progression.SocialStore = (*kvProfileStore)(nil)
	_ progression.BatchStore  = (*kvProfileStore)(nil)
)
