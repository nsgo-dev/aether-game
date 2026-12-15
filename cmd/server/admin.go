//go:build !js

package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// Admin API input limits.
const (
	adminMaxBody       = 16 << 10
	adminMaxReason     = 200
	adminMaxTitle      = 64
	adminMaxAnnounce   = 400
	adminMaxActor      = 64
	adminMaxSanction   = 365 * 24 * time.Hour
	adminMaxMailGold   = 10_000_000
	adminMaxMailCrys   = 10_000
	adminDefaultPage   = 50
	adminRestoreReason = "角色数据维护中，请稍后再登录"
)

// adminAPI serves the token-protected /admin/* live-ops endpoints on the metrics listener. Every state-changing route appends one row to the audit log; no route edits or deletes audit rows.
type adminAPI struct {
	token string
	hub   *sim.LiveOpsHub
	// store is the character store the rooms use (the shared write-behind queue in the server), so lookups see queued progress.
	store progression.Store
	// saves is that queue when the store is one; nil in unit tests.
	saves    *progression.SaveQueue
	accounts progression.AccountStore
	audit    progression.AuditStore
	// accountsSvc restores soft-deleted characters; nil when accounts are disabled.
	accountsSvc *auth.Service
	// sql is the SQLite store behind the queue; nil disables backups and rollbacks.
	sql        *progression.SQLStore
	backupDir  string
	backupKeep int
	backupMu   sync.Mutex
	bundle     *data.Bundle
	// servers returns the running transports' servers (kick, stats).
	servers func() []*server.Server
	names   *server.NameLocks
	logger  *slog.Logger
	started time.Time
	now     func() time.Time
	// authFails counts refused admin tokens per remote address (adminAuthFailLimit per adminAuthFailWindow); nil until the first refusal.
	authFails     *auth.RateLimiter
	authFailsOnce sync.Once
}

// A remote address that sends adminAuthFailLimit bad admin tokens inside adminAuthFailWindow gets 429 without its token being checked (or logged) until the oldest failure ages out, so the token cannot be guessed online and a flood of bad tokens does not flood the log.
const (
	adminAuthFailLimit  = 10
	adminAuthFailWindow = time.Minute
)

func (a *adminAPI) failures() *auth.RateLimiter {
	a.authFailsOnce.Do(func() {
		if a.authFails == nil {
			a.authFails = auth.NewRateLimiter(adminAuthFailLimit, adminAuthFailWindow)
		}
	})
	return a.authFails
}

// adminError is the JSON body of every admin error.
type adminError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (a *adminAPI) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *adminAPI) log() *slog.Logger {
	if a.logger != nil {
		return a.logger
	}
	return discardLogger()
}

func adminJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func adminFail(w http.ResponseWriter, status int, code, msg string) {
	adminJSON(w, status, adminError{Code: code, Message: msg})
}

func (a *adminAPI) authorized(r *http.Request) bool {
	token := strings.TrimSpace(a.token)
	if token == "" {
		return false
	}
	if got := r.Header.Get("X-Admin-Token"); subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
}

// route registers an admin handler that requires the admin token and one of the given HTTP methods (space-separated, e.g. "GET POST"); anything else gets a JSON 401 or 405.
func (a *adminAPI) route(mux *http.ServeMux, path, methods string, h http.HandlerFunc) {
	allowed := strings.Fields(methods)
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		remote := remoteHost(r)
		if a.failures().Blocked(remote, a.clock()) {
			w.Header().Set("Retry-After", strconv.Itoa(int(adminAuthFailWindow/time.Second)))
			adminFail(w, http.StatusTooManyRequests, "too_many_failures", "too many invalid admin tokens from this address; try again later")
			return
		}
		if !a.authorized(r) {
			a.failures().Allow(remote, a.clock())
			a.log().Warn("admin request refused: bad or missing token", "event", "admin.unauthorized", "path", path, "remote", remote)
			adminFail(w, http.StatusUnauthorized, "unauthorized", "missing or invalid admin token")
			return
		}
		if !slices.Contains(allowed, r.Method) {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			adminFail(w, http.StatusMethodNotAllowed, "method_not_allowed", path+" only accepts "+strings.Join(allowed, " or "))
			return
		}
		h(w, r)
	})
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// actor names the operator behind a request: the X-Admin-Actor header when it is a short printable name, "admin" otherwise.
func actor(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("X-Admin-Actor"))
	if v == "" || len(v) > adminMaxActor || !utf8.ValidString(v) {
		return "admin"
	}
	for _, c := range v {
		if unicode.IsControl(c) {
			return "admin"
		}
	}
	return v
}

// decode reads a strict JSON body (unknown fields refused) into dst.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, adminMaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		adminFail(w, http.StatusBadRequest, "invalid_json", "request body must be a JSON object with the documented fields: "+err.Error())
		return false
	}
	return true
}

// record appends the audit row of a completed state-changing action. When the row cannot be written the action has already happened; the operator gets a 500 saying so and the failure is logged.
func (a *adminAPI) record(w http.ResponseWriter, r *http.Request, action, target string, params any) bool {
	raw, err := json.Marshal(params)
	if err == nil {
		_, err = a.audit.AppendAudit(progression.AuditEntry{CreatedAt: a.clock(), Actor: actor(r), Remote: remoteHost(r), Action: action, Target: target, Params: raw})
	}
	if err != nil {
		a.log().Error("admin action applied but its audit row was not written", "event", "admin.audit.error", "action", action, "target", target, "actor", actor(r), "err", err)
		adminFail(w, http.StatusInternalServerError, "audit_failed", "the action was applied but its audit row could not be written: "+err.Error())
		return false
	}
	a.log().Info("admin action", "event", "admin."+action, "actor", actor(r), "remote", remoteHost(r), "target", target)
	return true
}

func validName(w http.ResponseWriter, field, raw string) (string, bool) {
	name, err := auth.ValidateCharacterName(raw)
	if err != nil {
		adminFail(w, http.StatusBadRequest, "invalid_"+field, field+": "+err.Error())
		return "", false
	}
	return name, true
}

func validText(w http.ResponseWriter, field, v string, maxLen int, required bool) (string, bool) {
	v = strings.TrimSpace(v)
	if required && v == "" {
		adminFail(w, http.StatusBadRequest, "missing_"+field, field+" is required")
		return "", false
	}
	if len(v) > maxLen || !utf8.ValidString(v) {
		adminFail(w, http.StatusBadRequest, "invalid_"+field, fmt.Sprintf("%s must be valid UTF-8 of at most %d bytes", field, maxLen))
		return "", false
	}
	return v, true
}

func registerAdminRoutes(mux *http.ServeMux, a *adminAPI) {
	if a.audit == nil {
		a.audit = progression.NewMemoryStore()
	}
	a.route(mux, "/admin/ops", http.MethodGet, a.handleOps)
	a.route(mux, "/admin/players", http.MethodGet, a.handlePlayers)
	a.route(mux, "/admin/character", http.MethodGet, a.handleCharacter)
	a.route(mux, "/admin/reports", http.MethodGet, a.handleReports)
	a.route(mux, "/admin/reports/resolve", http.MethodPost, a.handleResolveReport)
	a.route(mux, "/admin/alerts", http.MethodGet, a.handleAlerts)
	a.route(mux, "/admin/motd", http.MethodGet+" "+http.MethodPost, a.handleMOTD)
	a.route(mux, "/admin/stats", http.MethodGet, a.handleStats)
	a.route(mux, "/admin/audit", http.MethodGet, a.handleAudit)
	a.route(mux, "/admin/backups", http.MethodGet, a.handleListBackups)
	a.route(mux, "/admin/announce", http.MethodPost, a.handleAnnounce)
	a.route(mux, "/admin/kick", http.MethodPost, a.handleKick)
	a.route(mux, "/admin/ban", http.MethodPost, a.handleBan)
	a.route(mux, "/admin/unban", http.MethodPost, a.handleUnban)
	a.route(mux, "/admin/mute", http.MethodPost, a.handleMute)
	a.route(mux, "/admin/unmute", http.MethodPost, a.handleUnmute)
	a.route(mux, "/admin/mail", http.MethodPost, a.handleMail)
	a.route(mux, "/admin/character/undelete", http.MethodPost, a.handleUndelete)
	a.route(mux, "/admin/character/restore", http.MethodPost, a.handleCharacterRestore)
	a.route(mux, "/admin/backup", http.MethodPost, a.handleBackup)
}

func (a *adminAPI) handleOps(w http.ResponseWriter, _ *http.Request) {
	anns, reps, bans, alerts := a.hub.Snapshot()
	cheat := a.hub.CheatAlerts()
	if len(cheat) > adminDefaultPage {
		cheat = cheat[:adminDefaultPage]
	}
	adminJSON(w, http.StatusOK, map[string]any{
		"announcements": anns,
		"reports":       reps,
		"bans":          bans,
		"alerts":        alerts,
		// The newest anti-cheat strikes and temporary kicks; GET /admin/alerts lists them all.
		"cheatAlerts": cheat,
		"cheatKicks":  a.hub.CheatKicks(),
		"openReports": a.hub.OpenReports(),
	})
}

func (a *adminAPI) handlePlayers(w http.ResponseWriter, _ *http.Request) {
	players := a.hub.OnlinePlayers()
	adminJSON(w, http.StatusOK, map[string]any{"count": len(players), "players": players})
}

// characterView is the GET /admin/character answer.
type characterView struct {
	Name      string                 `json:"name"`
	Account   string                 `json:"account,omitempty"`
	Deleted   bool                   `json:"deleted"`
	Online    bool                   `json:"online"`
	Location  characterLocation      `json:"location"`
	Class     uint8                  `json:"class"`
	Level     int                    `json:"level"`
	XP        int                    `json:"xp"`
	Gold      int                    `json:"gold"`
	Equipment []equippedItem         `json:"equipment"`
	Bag       []bagItem              `json:"bag"`
	Sanctions []progression.Sanction `json:"sanctions"`
}

type characterLocation struct {
	Zone string `json:"zone"`
	Room string `json:"room,omitempty"`
}

type equippedItem struct {
	Slot    string `json:"slot"`
	Item    string `json:"item"`
	Enhance int    `json:"enhance"`
}

type bagItem struct {
	Slot  int    `json:"slot"`
	Item  string `json:"item"`
	Count int    `json:"count"`
}

func (a *adminAPI) handleCharacter(w http.ResponseWriter, r *http.Request) {
	name, ok := validName(w, "name", r.URL.Query().Get("name"))
	if !ok {
		return
	}
	snap, found, err := a.store.Load(name)
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if !found {
		adminFail(w, http.StatusNotFound, "not_found", "no saved character named "+name)
		return
	}
	view := characterView{Name: snap.Name, Class: snap.Class, Level: snap.Level, XP: snap.XP, Gold: snap.Gold, Location: characterLocation{Zone: "离线"}, Equipment: []equippedItem{}, Bag: []bagItem{}, Sanctions: []progression.Sanction{}}
	if a.accounts != nil {
		if owner, owned, err := a.accounts.CharacterOwner(name); err == nil && owned {
			view.Account = owner
			if strings.HasPrefix(owner, "~deleted:") {
				view.Account, view.Deleted = strings.TrimPrefix(owner, "~deleted:"), true
			}
		}
	}
	if p, online := a.hub.OnlinePlayer(name); online {
		view.Online = true
		view.Location = characterLocation{Zone: p.Zone, Room: p.RoomTag}
	}
	enhance := snap.Enhance
	for _, eq := range snap.Equipment.Slots {
		item := equippedItem{Slot: eq.Slot, Item: eq.Item}
		for i, slot := range progression.EquipmentSlotNames {
			if slot == eq.Slot && i < len(enhance) {
				item.Enhance = enhance[i]
			}
		}
		view.Equipment = append(view.Equipment, item)
	}
	for _, s := range snap.Bag.Slots {
		view.Bag = append(view.Bag, bagItem{Slot: s.Slot, Item: s.Item, Count: s.Count})
	}
	for _, sn := range a.hub.Sanctions() {
		if progression.CanonicalName(sn.Target) == progression.CanonicalName(name) {
			view.Sanctions = append(view.Sanctions, sn)
		}
	}
	adminJSON(w, http.StatusOK, view)
}

func (a *adminAPI) handleStats(w http.ResponseWriter, r *http.Request) {
	var peers, rooms int
	var bytesIn, bytesOut uint64
	var snapshots int64
	if a.servers != nil {
		for _, srv := range a.servers() {
			m := srv.Metrics()
			peers += m.Peers
			rooms += m.Rooms
			bytesIn += m.BytesIn
			bytesOut += m.BytesOut
			snapshots += srv.SnapshotsSent()
		}
	}
	bans, mutes := 0, 0
	for _, sn := range a.hub.Sanctions() {
		if sn.Kind == 0 {
			bans++
		} else {
			mutes++
		}
	}
	out := map[string]any{
		"uptimeSeconds": int64(a.clock().Sub(a.started) / time.Second),
		"onlinePlayers": len(a.hub.OnlinePlayers()),
		"peers":         peers,
		"rooms":         rooms,
		"bytesIn":       bytesIn,
		"bytesOut":      bytesOut,
		"snapshotsSent": snapshots,
		"activeBans":    bans,
		"activeMutes":   mutes,
		"reports":       a.hub.OpenReports(),
		"cheatKicks":    a.hub.CheatKicks(),
		"social":        a.hub.Social().Stats(),
	}
	if a.saves != nil {
		st := a.saves.Stats()
		q := map[string]any{"pending": st.Pending, "inFlight": st.InFlight, "failing": st.Failing, "saved": st.Saved, "failures": st.Failures}
		if st.LastError != nil {
			q["lastError"] = st.LastError.Error()
		}
		out["saveQueue"] = q
	}
	if a.sql != nil {
		if v, err := a.sql.SchemaVersion(r.Context()); err == nil {
			out["schemaVersion"] = v
		}
	}
	adminJSON(w, http.StatusOK, out)
}

func (a *adminAPI) handleAudit(w http.ResponseWriter, r *http.Request) {
	page, size := 1, adminDefaultPage
	if v := r.URL.Query().Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			adminFail(w, http.StatusBadRequest, "invalid_page", "page must be a positive integer")
			return
		}
		page = n
	}
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > progression.MaxAuditPage {
			adminFail(w, http.StatusBadRequest, "invalid_size", fmt.Sprintf("size must be 1..%d", progression.MaxAuditPage))
			return
		}
		size = n
	}
	entries, total, err := a.audit.ListAudit((page-1)*size, size)
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if entries == nil {
		entries = []progression.AuditEntry{}
	}
	adminJSON(w, http.StatusOK, map[string]any{"page": page, "size": size, "total": total, "entries": entries})
}

func (a *adminAPI) handleListBackups(w http.ResponseWriter, _ *http.Request) {
	if a.backupDir == "" {
		adminFail(w, http.StatusServiceUnavailable, "backups_disabled", "start the server with -backup-dir to keep backups")
		return
	}
	list, err := progression.ListBackups(a.backupDir)
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "backup_error", err.Error())
		return
	}
	if list == nil {
		list = []progression.BackupInfo{}
	}
	adminJSON(w, http.StatusOK, map[string]any{"dir": a.backupDir, "keep": a.backupKeep, "backups": list})
}

func (a *adminAPI) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind  uint8  `json:"kind"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Kind > 3 {
		adminFail(w, http.StatusBadRequest, "invalid_kind", "kind must be 0 (event), 1 (maintenance), 2 (compensation) or 3 (security)")
		return
	}
	title, ok := validText(w, "title", req.Title, adminMaxTitle, false)
	if !ok {
		return
	}
	body, ok := validText(w, "body", req.Body, adminMaxAnnounce, true)
	if !ok {
		return
	}
	an := a.hub.PostAnnouncement(req.Kind, title, body)
	if !a.record(w, r, "announce", "", map[string]any{"kind": req.Kind, "title": an.Title, "body": an.Body, "id": an.ID}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"id": an.ID, "kind": an.Kind, "title": an.Title, "body": an.Body})
}

func (a *adminAPI) handleKick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, ok := validName(w, "name", req.Name)
	if !ok {
		return
	}
	reason, ok := validText(w, "reason", req.Reason, adminMaxReason, false)
	if !ok {
		return
	}
	if reason == "" {
		reason = "被管理员请离服务器"
	}
	kicked := 0
	if a.servers != nil {
		for _, srv := range a.servers() {
			kicked += srv.KickName(name, reason)
		}
	}
	if kicked == 0 {
		adminFail(w, http.StatusNotFound, "not_online", name+" is not connected")
		return
	}
	if !a.record(w, r, "kick", name, map[string]any{"name": name, "reason": reason, "sessions": kicked}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"name": name, "kicked": kicked})
}

// sanctionRequest is the body of /admin/ban and /admin/mute. Duration is Minutes, or an absolute ExpiresAt (RFC 3339), or Permanent; none of them uses the default (a day for bans, an hour for mutes).
type sanctionRequest struct {
	Target    string `json:"target"`
	Reason    string `json:"reason"`
	Kind      *uint8 `json:"kind,omitempty"` // /admin/ban only: 1 mutes instead (kept for older tooling)
	Minutes   int    `json:"minutes"`
	ExpiresAt string `json:"expiresAt"`
	Permanent bool   `json:"permanent"`
}

func (a *adminAPI) sanctionDuration(w http.ResponseWriter, req sanctionRequest, kind uint8) (time.Duration, bool) {
	set := 0
	if req.Minutes != 0 {
		set++
	}
	if req.ExpiresAt != "" {
		set++
	}
	if req.Permanent {
		set++
	}
	if set > 1 {
		adminFail(w, http.StatusBadRequest, "invalid_duration", "give at most one of minutes, expiresAt and permanent")
		return 0, false
	}
	switch {
	case req.Permanent:
		return 0, true
	case req.ExpiresAt != "":
		t, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil {
			adminFail(w, http.StatusBadRequest, "invalid_expires_at", "expiresAt must be an RFC 3339 time such as 2026-12-31T00:00:00Z")
			return 0, false
		}
		d := t.Sub(a.clock())
		if d <= 0 || d > adminMaxSanction {
			adminFail(w, http.StatusBadRequest, "invalid_expires_at", "expiresAt must lie in the future and within a year")
			return 0, false
		}
		return d, true
	case req.Minutes != 0:
		d := time.Duration(req.Minutes) * time.Minute
		if req.Minutes < 0 || d > adminMaxSanction {
			adminFail(w, http.StatusBadRequest, "invalid_minutes", "minutes must be 1..525600")
			return 0, false
		}
		return d, true
	}
	if kind == 1 {
		return time.Hour, true
	}
	return 24 * time.Hour, true
}

func (a *adminAPI) applySanction(w http.ResponseWriter, r *http.Request, req sanctionRequest, kind uint8) {
	target, ok := validName(w, "target", req.Target)
	if !ok {
		return
	}
	reason, ok := validText(w, "reason", req.Reason, adminMaxReason, true)
	if !ok {
		return
	}
	d, ok := a.sanctionDuration(w, req, kind)
	if !ok {
		return
	}
	action := "ban"
	apply := a.hub.BanPlayerFor
	if kind == 1 {
		action, apply = "mute", a.hub.MutePlayerFor
	}
	rec, err := apply(target, reason, d)
	expires := ""
	if d > 0 {
		expires = a.clock().Add(d).UTC().Format(time.RFC3339)
	}
	if !a.record(w, r, action, target, map[string]any{"target": target, "reason": reason, "expiresAt": expires, "permanent": d == 0, "persisted": err == nil}) {
		return
	}
	if err != nil {
		// The sanction is in force until restart, but the operator must know it was not saved.
		adminJSON(w, http.StatusInternalServerError, map[string]any{"error": "not_persisted", "message": "sanction applied but not persisted: " + err.Error(), "record": rec})
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"target": rec.Target, "kind": rec.Kind, "reason": rec.Reason, "remainingMin": rec.RemainingMin, "expiresAt": expires, "permanent": d == 0})
}

func (a *adminAPI) handleBan(w http.ResponseWriter, r *http.Request) {
	var req sanctionRequest
	if !decode(w, r, &req) {
		return
	}
	kind := uint8(0)
	if req.Kind != nil {
		if *req.Kind > 1 {
			adminFail(w, http.StatusBadRequest, "invalid_kind", "kind must be 0 (ban) or 1 (mute)")
			return
		}
		kind = *req.Kind
	}
	a.applySanction(w, r, req, kind)
}

func (a *adminAPI) handleMute(w http.ResponseWriter, r *http.Request) {
	var req sanctionRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Kind != nil {
		adminFail(w, http.StatusBadRequest, "invalid_kind", "/admin/mute takes no kind")
		return
	}
	a.applySanction(w, r, req, 1)
}

type liftRequest struct {
	Target string `json:"target"`
	Kind   *uint8 `json:"kind,omitempty"` // /admin/unban only: 1 unmutes instead
	Reason string `json:"reason"`
}

func (a *adminAPI) lift(w http.ResponseWriter, r *http.Request, req liftRequest, kind uint8) {
	target, ok := validName(w, "target", req.Target)
	if !ok {
		return
	}
	reason, ok := validText(w, "reason", req.Reason, adminMaxReason, false)
	if !ok {
		return
	}
	action, removed := "unban", false
	if kind == 1 {
		action, removed = "unmute", a.hub.UnmutePlayer(target)
	} else {
		removed = a.hub.UnbanPlayer(target)
	}
	if !a.record(w, r, action, target, map[string]any{"target": target, "reason": reason, "removed": removed}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"target": target, "removed": removed})
}

func (a *adminAPI) handleUnban(w http.ResponseWriter, r *http.Request) {
	var req liftRequest
	if !decode(w, r, &req) {
		return
	}
	kind := uint8(0)
	if req.Kind != nil {
		if *req.Kind > 1 {
			adminFail(w, http.StatusBadRequest, "invalid_kind", "kind must be 0 (unban) or 1 (unmute)")
			return
		}
		kind = *req.Kind
	}
	a.lift(w, r, req, kind)
}

func (a *adminAPI) handleUnmute(w http.ResponseWriter, r *http.Request) {
	var req liftRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Kind != nil {
		adminFail(w, http.StatusBadRequest, "invalid_kind", "/admin/unmute takes no kind")
		return
	}
	a.lift(w, r, req, 1)
}

// systemMailSender is the sender shown on mail an operator sends through /admin/mail.
const systemMailSender = "运营团队"

func (a *adminAPI) handleMail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To        string `json:"to"`
		Subject   string `json:"subject"`
		Body      string `json:"body"`
		Gold      int    `json:"gold"`
		Crystals  int    `json:"crystals"`
		ItemID    string `json:"itemId"`
		ItemCount int    `json:"itemCount"`
	}
	if !decode(w, r, &req) {
		return
	}
	to, ok := validName(w, "to", req.To)
	if !ok {
		return
	}
	subject, ok := validText(w, "subject", req.Subject, protocol.MaxMailSubjectLen, true)
	if !ok {
		return
	}
	body, ok := validText(w, "body", req.Body, protocol.MaxMailBodyLen, false)
	if !ok {
		return
	}
	if req.Gold < 0 || req.Gold > adminMaxMailGold {
		adminFail(w, http.StatusBadRequest, "invalid_gold", fmt.Sprintf("gold must be 0..%d", adminMaxMailGold))
		return
	}
	if req.Crystals < 0 || req.Crystals > adminMaxMailCrys {
		adminFail(w, http.StatusBadRequest, "invalid_crystals", fmt.Sprintf("crystals must be 0..%d", adminMaxMailCrys))
		return
	}
	itemID := strings.TrimSpace(req.ItemID)
	if itemID == "" && req.ItemCount != 0 {
		adminFail(w, http.StatusBadRequest, "invalid_item", "itemCount needs an itemId")
		return
	}
	if itemID != "" {
		if a.bundle == nil || a.bundle.Items == nil {
			adminFail(w, http.StatusServiceUnavailable, "no_catalog", "the item catalog is not loaded")
			return
		}
		def, known := a.bundle.Items.Item(itemID)
		if !known {
			adminFail(w, http.StatusBadRequest, "unknown_item", "no item with id "+itemID)
			return
		}
		if req.ItemCount == 0 {
			req.ItemCount = 1
		}
		if req.ItemCount < 1 || req.ItemCount > max(1, def.MaxStack) {
			adminFail(w, http.StatusBadRequest, "invalid_item_count", fmt.Sprintf("itemCount must be 1..%d for %s", max(1, def.MaxStack), itemID))
			return
		}
	}
	if req.Gold == 0 && req.Crystals == 0 && itemID == "" && body == "" {
		adminFail(w, http.StatusBadRequest, "empty_mail", "a letter needs a body or an attachment")
		return
	}
	if _, found, err := a.store.Load(to); err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	} else if !found {
		adminFail(w, http.StatusNotFound, "not_found", "no saved character named "+to)
		return
	}
	if a.accounts != nil {
		if owner, owned, err := a.accounts.CharacterOwner(to); err == nil && owned && strings.HasPrefix(owner, "~deleted:") {
			adminFail(w, http.StatusConflict, "character_deleted", to+" is deleted")
			return
		}
	}
	m := progression.MailRecord{Sender: systemMailSender, Subject: subject, Body: body, Gold: uint32(req.Gold), Crystals: uint16(req.Crystals), ItemID: itemID, ItemCount: uint16(req.ItemCount)}
	// The letter goes through the persisted Auction House letter queue: any running room delivers it live, to the character's other room, or into its offline save, exactly once.
	a.hub.Social().QueueLetter(to, m)
	if !a.record(w, r, "mail", to, map[string]any{"to": to, "subject": subject, "body": body, "gold": req.Gold, "crystals": req.Crystals, "itemId": itemID, "itemCount": req.ItemCount}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"queued": true, "to": to})
}

func (a *adminAPI) handleUndelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, ok := validName(w, "name", req.Name)
	if !ok {
		return
	}
	if a.accountsSvc == nil {
		adminFail(w, http.StatusServiceUnavailable, "accounts_disabled", "accounts are disabled on this server (no -auth-secret)")
		return
	}
	ch, account, err := a.accountsSvc.RestoreDeletedCharacter(name)
	switch {
	case errors.Is(err, auth.ErrNoDeletedCharacter), errors.Is(err, auth.ErrRestoreUnsupported):
		adminFail(w, http.StatusNotFound, "not_found", "no restorable deleted character named "+name+" (deletions are purged after 7 days)")
		return
	case errors.Is(err, auth.ErrRosterFull):
		adminFail(w, http.StatusConflict, "roster_full", "the owning account has no free character slot")
		return
	case err != nil:
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if !a.record(w, r, "character.undelete", name, map[string]any{"name": name, "account": account, "level": ch.Profile.Level}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"restored": ch.Profile.Name, "account": account, "level": ch.Profile.Level})
}

// handleCharacterRestore rolls one character back to its state in a backup file. Only that character's save row is rewritten (in one transaction); every other character, account and registry is left alone. The character must be offline, and it is held offline (joins refused) while its save is rewritten.
func (a *adminAPI) handleCharacterRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Backup string `json:"backup"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, ok := validName(w, "name", req.Name)
	if !ok {
		return
	}
	if a.backupDir == "" || a.sql == nil {
		adminFail(w, http.StatusServiceUnavailable, "backups_disabled", "start the server with a SQLite store and -backup-dir to restore from backups")
		return
	}
	file := strings.TrimSpace(req.Backup)
	if !progression.IsBackupFileName(file) {
		adminFail(w, http.StatusBadRequest, "invalid_backup", "backup must be a file name listed by GET /admin/backups")
		return
	}
	path := filepath.Join(a.backupDir, file)
	if _, err := os.Stat(path); err != nil {
		adminFail(w, http.StatusNotFound, "backup_not_found", "no backup "+file+" in the backup directory")
		return
	}
	if a.accounts != nil {
		owner, owned, err := a.accounts.CharacterOwner(name)
		if err != nil {
			adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
			return
		}
		if owned && strings.HasPrefix(owner, "~deleted:") {
			adminFail(w, http.StatusConflict, "character_deleted", name+" is deleted; restore it with /admin/character/undelete first")
			return
		}
	}
	release := a.hub.HoldCharacter(name, adminRestoreReason)
	defer release()
	if a.names != nil && a.names.Held(name) {
		adminFail(w, http.StatusConflict, "online", name+" is online; kick the character before restoring it")
		return
	}
	if _, online := a.hub.OnlinePlayer(name); online {
		adminFail(w, http.StatusConflict, "online", name+" is online; kick the character before restoring it")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	snap, found, err := progression.ReadBackupCharacter(ctx, path, name)
	if err != nil {
		adminFail(w, http.StatusUnprocessableEntity, "backup_unreadable", err.Error())
		return
	}
	if !found {
		adminFail(w, http.StatusNotFound, "not_in_backup", name+" is not in "+file)
		return
	}
	// Offline mail (player letters, Auction House settlements, /admin/mail) must not read the pre-restore save and queue it back over the restored row: deliveries already writing finish first, later ones wait and land on the restored save when the pause ends.
	resume := a.hub.PauseOfflineMail(name)
	defer resume()
	// Anything queued for the character (its last logout save, or a mail delivery that just finished) reaches the store first, so it cannot land on top of the restored save afterwards.
	if a.saves != nil {
		if err := a.saves.FlushNames(name); err != nil {
			adminFail(w, http.StatusInternalServerError, "store_error", "the character's queued save could not be written: "+err.Error())
			return
		}
	}
	if err := a.sql.SaveBatch([]progression.ProfileSnapshot{snap}); err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if !a.record(w, r, "character.restore", name, map[string]any{"name": name, "backup": file, "level": snap.Level, "gold": snap.Gold}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"restored": snap.Name, "backup": file, "level": snap.Level, "gold": snap.Gold})
}

func (a *adminAPI) handleBackup(w http.ResponseWriter, r *http.Request) {
	if a.sql == nil {
		adminFail(w, http.StatusNotImplemented, "backup_unsupported", "online backups need the SQLite store")
		return
	}
	if a.backupDir == "" {
		adminFail(w, http.StatusServiceUnavailable, "backups_disabled", "start the server with -backup-dir to take backups")
		return
	}
	path, err := a.takeBackup(r.Context())
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	size := info.Size()
	if !a.record(w, r, "backup", filepath.Base(path), map[string]any{"file": filepath.Base(path), "size": size}) {
		return
	}
	adminJSON(w, http.StatusOK, map[string]any{"file": filepath.Base(path), "size": size})
}

// takeBackup includes changes still held by live rooms. A failed checkpoint must never rotate out a known good backup.
func (a *adminAPI) takeBackup(ctx context.Context) (string, error) {
	if !a.backupMu.TryLock() {
		return "", errors.New("backup already in progress")
	}
	defer a.backupMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if a.servers != nil {
		for _, srv := range a.servers() {
			if err := srv.QueueOnlineSaves(ctx); err != nil {
				return "", err
			}
		}
	}
	if a.saves != nil {
		if err := a.saves.Flush(); err != nil {
			return "", fmt.Errorf("flush character saves: %w", err)
		}
		// Encoding errors can leave a failed character without any queued bytes to flush.
		if failing := a.saves.Stats().Failing; failing != 0 {
			return "", fmt.Errorf("cannot back up with %d unresolved character saves", failing)
		}
	}
	if a.hub != nil {
		if err := a.hub.Social().Flush(); err != nil {
			return "", fmt.Errorf("flush social registry: %w", err)
		}
		if err := a.hub.FlushSanctions(); err != nil {
			return "", fmt.Errorf("flush sanctions: %w", err)
		}
	}
	return a.sql.BackupToDir(ctx, a.backupDir, a.backupKeep, a.clock())
}
