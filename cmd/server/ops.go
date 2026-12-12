//go:build !js

package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// Heartbeat bounds: netplay raises an idle timeout below 3 seconds to 3 seconds, and a dead connection must be noticed within 30 seconds.
const (
	minHeartbeatTimeout     = 3 * time.Second
	maxHeartbeatTimeout     = 30 * time.Second
	defaultHeartbeatTimeout = 15 * time.Second
)

// -rate bounds: below 10 Hz movement and combat timing (cast bars, telegraphs, dodge windows) become too coarse, and above 120 Hz one room's step no longer fits the tick budget. Clients always send at sim.DefaultTickRate; the server's input limit follows the faster of the two rates (pkg/server inputSendRate).
const (
	minTickRate = 10
	maxTickRate = 120
)

// validateOps checks the ops flags (heartbeat, AFK policy, anti-cheat escalation, client version).
func validateOps(rc runConfig) error {
	if hb := rc.heartbeatTimeout; hb != 0 && (hb < minHeartbeatTimeout || hb > maxHeartbeatTimeout) {
		return fmt.Errorf("-heartbeat-timeout %s must lie within %s..%s", hb, minHeartbeatTimeout, maxHeartbeatTimeout)
	}
	if rc.afkTimeout < 0 || rc.afkKickAfter < 0 {
		return errors.New("-afk-timeout and -afk-kick-after must not be negative")
	}
	if flag := rc.afkTimeout; rc.afkKickAfter > 0 {
		if flag == 0 {
			flag = sim.DefaultAFKFlagAfter
		}
		if rc.afkKickAfter < flag {
			return fmt.Errorf("-afk-kick-after %s must not be shorter than the AFK flag time %s (-afk-timeout)", rc.afkKickAfter, flag)
		}
	}
	if rc.cheatStrikes < 0 || rc.cheatWindow < 0 || rc.cheatLockout < 0 {
		return errors.New("-cheat-strikes, -cheat-window and -cheat-lockout must not be negative")
	}
	if r := rc.serverCfg.TickRate; r != 0 && (r < minTickRate || r > maxTickRate) {
		return fmt.Errorf("-rate %d must lie within %d..%d Hz", r, minTickRate, maxTickRate)
	}
	if rc.minClientVersion > int(protocol.ProtocolVersion) || rc.minClientVersion < 0 {
		return fmt.Errorf("-min-client-version must lie within 0..%d (this server speaks protocol v%d)", protocol.ProtocolVersion, protocol.ProtocolVersion)
	}
	return nil
}

// configureOps applies the ops flags to the hub and attaches the report and settings stores, then loads -motd-file.
func configureOps(rc runConfig, hub *sim.LiveOpsHub, rawStore progression.Store) error {
	afk := sim.DefaultAFKPolicy()
	if rc.afkTimeout > 0 {
		// Without -afk-kick-after the disconnect follows the flag by the default gap (5 minutes).
		afk.FlagAfter = rc.afkTimeout
		afk.KickAfter = rc.afkTimeout + (sim.DefaultAFKKickAfter - sim.DefaultAFKFlagAfter)
	}
	if rc.afkKickAfter > 0 {
		afk.KickAfter = rc.afkKickAfter
	}
	hub.SetAFKPolicy(afk)
	hub.SetEscalationPolicy(sim.EscalationPolicy{Strikes: rc.cheatStrikes, Window: rc.cheatWindow, Lockout: rc.cheatLockout})
	if reports, ok := rawStore.(progression.ReportStore); ok {
		if err := hub.AttachReportStore(reports); err != nil {
			return fmt.Errorf("load persisted reports: %w", err)
		}
	}
	if settings, ok := rawStore.(progression.SettingsStore); ok {
		if err := hub.AttachSettingsStore(settings); err != nil {
			return err
		}
	}
	if path := strings.TrimSpace(rc.motdFile); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("-motd-file: %w", err)
		}
		m, err := sim.ParseMOTD(raw)
		if err != nil {
			return fmt.Errorf("-motd-file %s: %w", path, err)
		}
		if _, err := hub.SetMOTD(m, "motd-file"); err != nil {
			return fmt.Errorf("-motd-file %s: %w", path, err)
		}
	}
	return nil
}

// motdView is the JSON answer of GET /auth/motd: the message and version notes in the requested locale, for the login screen.
type motdView struct {
	Locale    string    `json:"locale"`
	Text      string    `json:"text"`
	Notes     string    `json:"notes"`
	Version   string    `json:"version,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	// ProtocolVersion and MinClientVersion let the login screen tell an outdated client to update before it tries to join.
	ProtocolVersion  uint16 `json:"protocolVersion"`
	MinClientVersion uint16 `json:"minClientVersion"`
}

// motdHandler serves GET /auth/motd?locale=zh-CN|en on the account listener (no account needed), with the same cross-origin rule as the account API.
func motdHandler(hub *sim.LiveOpsHub, allowedOrigins []string, minClient uint16) http.HandlerFunc {
	if minClient == 0 {
		minClient = protocol.MinProtocolVersion
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && originAllowed(origin, allowedOrigins) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		switch r.Method {
		case http.MethodOptions:
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet:
		default:
			w.Header().Set("Allow", "GET")
			adminFail(w, http.StatusMethodNotAllowed, "method_not_allowed", "/auth/motd only accepts GET")
			return
		}
		locale := protocol.NormalizeLocale(r.URL.Query().Get("locale"))
		m := hub.MOTD()
		text, notes := m.Localized(locale)
		adminJSON(w, http.StatusOK, motdView{Locale: locale, Text: text, Notes: notes, Version: m.Version, UpdatedAt: m.UpdatedAt, ProtocolVersion: protocol.ProtocolVersion, MinClientVersion: minClient})
	}
}

// originAllowed mirrors the account API's Origin rule: an exact scheme://host match from allowed (or "*").
func originAllowed(origin string, allowed []string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	norm := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, a := range allowed {
		a = strings.TrimRight(strings.ToLower(strings.TrimSpace(a)), "/")
		if a == "*" || a == norm {
			return true
		}
	}
	return false
}

// accountMux serves the account API plus GET /auth/motd on one listener.
func accountMux(account http.Handler, motd http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", account)
	mux.HandleFunc("/auth/motd", motd)
	return mux
}

// ---- admin routes ----

// pageParams reads ?page=&size= (size 1..maxSize, default adminDefaultPage).
func pageParams(w http.ResponseWriter, r *http.Request, maxSize int) (page, size int, ok bool) {
	page, size = 1, adminDefaultPage
	if v := r.URL.Query().Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			adminFail(w, http.StatusBadRequest, "invalid_page", "page must be a positive integer")
			return 0, 0, false
		}
		page = n
	}
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxSize {
			adminFail(w, http.StatusBadRequest, "invalid_size", fmt.Sprintf("size must be 1..%d", maxSize))
			return 0, 0, false
		}
		size = n
	}
	return page, size, true
}

// adminMaxReportPage caps one GET /admin/reports page.
const adminMaxReportPage = 200

// handleReports lists player reports, newest first, with the captured chat lines; ?status=open|upheld|dismissed filters the page.
func (a *adminAPI) handleReports(w http.ResponseWriter, r *http.Request) {
	page, size, ok := pageParams(w, r, adminMaxReportPage)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", progression.ReportOpen, progression.ReportUpheld, progression.ReportDismissed:
	default:
		adminFail(w, http.StatusBadRequest, "invalid_status", "status must be open, upheld or dismissed")
		return
	}
	// The filter applies before paging, and total counts the reports with that status.
	list, total, err := a.hub.ListReports(status, (page-1)*size, size)
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if list == nil {
		list = []progression.ReportRecord{}
	}
	adminJSON(w, http.StatusOK, map[string]any{"page": page, "size": size, "total": total, "count": len(list), "open": a.hub.OpenReports(), "reports": list})
}

// handleResolveReport closes one report: {"id":7,"action":"uphold"|"dismiss","note":"…","banMinutes":1440}. Upholding bans the reported character (default one day).
func (a *adminAPI) handleResolveReport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         uint32 `json:"id"`
		Action     string `json:"action"`
		Note       string `json:"note"`
		BanMinutes int    `json:"banMinutes"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ID == 0 {
		adminFail(w, http.StatusBadRequest, "missing_id", "id is required")
		return
	}
	upheld := false
	switch req.Action {
	case "uphold":
		upheld = true
	case "dismiss":
	default:
		adminFail(w, http.StatusBadRequest, "invalid_action", "action must be uphold or dismiss")
		return
	}
	note, ok := validText(w, "note", req.Note, adminMaxReason, false)
	if !ok {
		return
	}
	ban := time.Duration(req.BanMinutes) * time.Minute
	if req.BanMinutes < 0 || ban > adminMaxSanction || (!upheld && req.BanMinutes != 0) {
		adminFail(w, http.StatusBadRequest, "invalid_ban_minutes", "banMinutes must be 0..525600 and only goes with uphold")
		return
	}
	rec, err := a.hub.ResolveReport(req.ID, upheld, actor(r), note, ban)
	switch {
	case errors.Is(err, sim.ErrReportNotFound):
		adminFail(w, http.StatusNotFound, "not_found", fmt.Sprintf("no report %d", req.ID))
		return
	case errors.Is(err, sim.ErrReportResolved):
		adminFail(w, http.StatusConflict, "already_resolved", fmt.Sprintf("report %d is already %s", req.ID, rec.Status))
		return
	case errors.Is(err, sim.ErrReportBanNotSaved):
		// The report is closed and the ban applies, but its store write failed (it keeps being retried): audit what happened and say so.
		if !a.record(w, r, "report."+req.Action, rec.Target, map[string]any{"id": rec.ID, "note": note, "banMinutes": req.BanMinutes, "banSaveError": err.Error()}) {
			return
		}
		adminFail(w, http.StatusInternalServerError, "ban_not_saved", err.Error())
		return
	case err != nil:
		adminFail(w, http.StatusInternalServerError, "resolve_failed", err.Error())
		return
	}
	if !a.record(w, r, "report."+req.Action, rec.Target, map[string]any{"id": rec.ID, "note": note, "banMinutes": req.BanMinutes}) {
		return
	}
	adminJSON(w, http.StatusOK, rec)
}

// handleAlerts lists the anti-cheat strikes and temporary kicks, newest first; ?action=temporary_kick keeps only the kicks.
func (a *adminAPI) handleAlerts(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	if action != "" && action != sim.CheatActionStrike && action != sim.CheatActionKick {
		adminFail(w, http.StatusBadRequest, "invalid_action", "action must be strike or temporary_kick")
		return
	}
	alerts := a.hub.CheatAlerts()
	out := make([]sim.CheatAlert, 0, len(alerts))
	for _, al := range alerts {
		if action == "" || al.Action == action {
			out = append(out, al)
		}
	}
	adminJSON(w, http.StatusOK, map[string]any{"count": len(out), "kicks": a.hub.CheatKicks(), "alerts": out})
}

// handleMOTD serves GET (the current message) and POST (replace it, audited) on /admin/motd.
func (a *adminAPI) handleMOTD(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		adminJSON(w, http.StatusOK, a.hub.MOTD())
		return
	}
	var req sim.MOTD
	if !decode(w, r, &req) {
		return
	}
	if !req.UpdatedAt.IsZero() || req.UpdatedBy != "" {
		adminFail(w, http.StatusBadRequest, "invalid_json", "updatedAt and updatedBy are set by the server")
		return
	}
	if err := req.Validate(); err != nil {
		adminFail(w, http.StatusBadRequest, "invalid_motd", err.Error())
		return
	}
	m, err := a.hub.SetMOTD(req, actor(r))
	if err != nil {
		adminFail(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if !a.record(w, r, "motd", "", map[string]any{"text": m.Text, "notes": m.Notes, "version": m.Version}) {
		return
	}
	adminJSON(w, http.StatusOK, m)
}
