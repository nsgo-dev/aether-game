//go:build !js

package progression_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// Reports and server settings written to a SQLite store are read back unchanged after the store is reopened.
func TestSQLReportsAndSettingsSurviveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aether.db")
	st, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	first := progression.ReportRecord{ID: 1, CreatedAt: at, Reporter: "Alice", Target: "Mallory", Category: "chat", Note: "spam",
		ChatLog: []progression.ReportChatLine{{At: at.Add(-time.Minute), Channel: "world", Text: "buy gold"}}, Status: progression.ReportOpen}
	second := progression.ReportRecord{ID: 2, CreatedAt: at.Add(time.Minute), Reporter: "Bob", Target: "Mallory", Category: "name", Status: progression.ReportOpen, ChatLog: []progression.ReportChatLine{}}
	for _, r := range []progression.ReportRecord{first, second} {
		if err := st.SaveReport(r); err != nil {
			t.Fatal(err)
		}
	}
	second.Status, second.ResolvedBy, second.ResolvedAt = progression.ReportUpheld, "gm", at.Add(time.Hour)
	if err := st.SaveReport(second); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveReport(progression.ReportRecord{}); err == nil {
		t.Fatal("a report without an ID must be refused")
	}
	if err := st.SaveSetting("motd", []byte(`{"text":{"en":"hi"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	list, total, err := st.ListReports("", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(list) != 2 || list[0].ID != 2 || list[1].ID != 1 {
		t.Fatalf("reports = %d %+v", total, list)
	}
	if list[0].Status != progression.ReportUpheld || list[0].ResolvedBy != "gm" || !list[0].ResolvedAt.Equal(second.ResolvedAt) {
		t.Fatalf("resolved report = %+v", list[0])
	}
	got := list[1]
	if got.Reporter != "Alice" || got.Note != "spam" || len(got.ChatLog) != 1 || got.ChatLog[0].Text != "buy gold" || !got.CreatedAt.Equal(at) {
		t.Fatalf("report = %+v", got)
	}
	if page, _, _ := st.ListReports("", 1, 1); len(page) != 1 || page[0].ID != 1 {
		t.Fatalf("second page = %+v", page)
	}
	// The status filter runs before paging: the newest report is upheld, so the first page of open reports still holds the older open one, and the total counts open reports only.
	if page, n, err := st.ListReports(progression.ReportOpen, 0, 1); err != nil || n != 1 || len(page) != 1 || page[0].ID != 1 {
		t.Fatalf("open reports = %d %+v %v", n, page, err)
	}
	if page, n, _ := st.ListReports(progression.ReportDismissed, 0, 10); n != 0 || len(page) != 0 {
		t.Fatalf("dismissed reports = %d %+v", n, page)
	}
	if r, ok, err := st.LoadReport(2); err != nil || !ok || r.Status != progression.ReportUpheld {
		t.Fatalf("LoadReport(2) = %+v %v %v", r, ok, err)
	}
	if _, ok, err := st.LoadReport(99); err != nil || ok {
		t.Fatalf("LoadReport(99) = %v %v", ok, err)
	}
	v, ok, err := st.LoadSetting("motd")
	if err != nil || !ok || string(v) != `{"text":{"en":"hi"}}` {
		t.Fatalf("setting = %q %v %v", v, ok, err)
	}
	if _, ok, err := st.LoadSetting("missing"); err != nil || ok {
		t.Fatalf("missing setting = %v %v", ok, err)
	}
}
