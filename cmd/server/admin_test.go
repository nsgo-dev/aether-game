//go:build !js

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/sim"
)

func TestAdminOpsHTTPAPI(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	mux := http.NewServeMux()
	registerAdminRoutes(mux, hub, "secret-token")

	// 1. Unauthorized request rejected with 401
	req := httptest.NewRequest(http.MethodGet, "/admin/ops", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Authorized POST /admin/announce
	body := bytes.NewBufferString(`{"kind":2,"title":"HTTP运维广播","body":"来自管理后台的实时公告"}`)
	req = httptest.NewRequest(http.MethodPost, "/admin/announce", body)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/announce status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Authorized POST /admin/ban & /admin/unban
	banReq := httptest.NewRequest(http.MethodPost, "/admin/ban", bytes.NewBufferString(`{"target":"Cheater01","reason":"加速外挂","kind":0,"minutes":720}`))
	banReq.Header.Set("X-Admin-Token", "secret-token")
	banRec := httptest.NewRecorder()
	mux.ServeHTTP(banRec, banReq)
	if banRec.Code != http.StatusOK {
		t.Fatalf("POST /admin/ban status=%d", banRec.Code)
	}
	if _, banned := hub.IsBanned("Cheater01"); !banned {
		t.Fatal("expected Cheater01 banned via HTTP admin API")
	}

	unbanReq := httptest.NewRequest(http.MethodPost, "/admin/unban", bytes.NewBufferString(`{"target":"Cheater01","kind":0}`))
	unbanReq.Header.Set("X-Admin-Token", "secret-token")
	unbanRec := httptest.NewRecorder()
	mux.ServeHTTP(unbanRec, unbanReq)
	if unbanRec.Code != http.StatusOK {
		t.Fatalf("POST /admin/unban status=%d", unbanRec.Code)
	}
	if _, banned := hub.IsBanned("Cheater01"); banned {
		t.Fatal("expected Cheater01 unbanned via HTTP admin API")
	}

	// 4. GET /admin/ops returns JSON snapshot including the new announcement
	getReq := httptest.NewRequest(http.MethodGet, "/admin/ops", nil)
	getReq.Header.Set("X-Admin-Token", "secret-token")
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /admin/ops status=%d", getRec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, ok := payload["announcements"]; !ok {
		t.Fatalf("expected announcements key in /admin/ops response: %v", payload)
	}
}

func TestAdminOpsRejectsEmptyTokenAndNonLoopbackStartup(t *testing.T) {
	hub := sim.NewLiveOpsHub()
	mux := http.NewServeMux()
	registerAdminRoutes(mux, hub, "")

	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/ops"},
		{http.MethodPost, "/admin/ban"},
		{http.MethodPost, "/admin/announce"},
	} {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("empty admin token must fail closed on %s %s: got %d", ep.method, ep.path, rec.Code)
		}
	}

	err := run(context.Background(), runConfig{
		wsAddr:      "127.0.0.1:0",
		metricsAddr: ":8081",
		adminToken:  "",
	}, log.New(io.Discard, "", 0))
	if err == nil {
		t.Fatal("expected run() to refuse non-loopback -metrics without -admin-token")
	}
}

func TestSignAndVerifyJoinToken(t *testing.T) {
	now := time.Unix(1750000000, 0)
	tok := signJoinToken("super-secret", "星澜", now.Add(time.Hour).Unix())
	if err := verifyJoinToken("super-secret", "星澜", tok, now); err != nil {
		t.Fatalf("expected valid token, got %v", err)
	}
	if err := verifyJoinToken("super-secret", "其他玩家", tok, now); err == nil {
		t.Fatal("expected token bound to different player name to fail")
	}
	if err := verifyJoinToken("super-secret", "星澜", tok+"0", now); err == nil {
		t.Fatal("expected tampered token to fail")
	}
	if err := verifyJoinToken("super-secret", "星澜", tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expected expired token to fail")
	}
}
