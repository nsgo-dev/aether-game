package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientMOTDSendsLocaleAndDecodesAnswer(t *testing.T) {
	var gotLocale, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/motd" {
			http.NotFound(w, r)
			return
		}
		gotMethod = r.Method
		gotLocale = r.URL.Query().Get("locale")
		_ = json.NewEncoder(w).Encode(MOTDResponse{Locale: gotLocale, Text: "Maintenance at 04:00", Notes: "New dungeon wing", Version: "0.3.0", ProtocolVersion: 9, MinClientVersion: 7})
	}))
	defer srv.Close()

	got, err := NewClient(srv.URL).MOTD(context.Background(), "en")
	if err != nil {
		t.Fatalf("MOTD: %v", err)
	}
	if gotMethod != http.MethodGet || gotLocale != "en" {
		t.Fatalf("request = %s locale=%q, want GET locale=en", gotMethod, gotLocale)
	}
	if got.Text != "Maintenance at 04:00" || got.Notes != "New dungeon wing" || got.Version != "0.3.0" || got.Locale != "en" || got.MinClientVersion != 7 {
		t.Fatalf("decoded %+v", got)
	}

	if _, err := NewClient(srv.URL+"/missing").MOTD(context.Background(), "zh-CN"); err == nil {
		t.Fatal("a 404 must surface as an error")
	}
}
