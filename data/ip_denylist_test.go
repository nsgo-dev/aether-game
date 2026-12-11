package data_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/internal/repocheck"
)

// The repository-wide content checks live in internal/repocheck; they also run here because CI and `make test` cover ./data/... ./pkg/... ./cmd/... but not ./internal/....

func TestRepositoryUsesOriginalNames(t *testing.T) {
	root, err := repocheck.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	hits, err := repocheck.ScanDenylist(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("%s:%d: denied name %q (Aether is an original setting, see Naming in README.md): %s", h.File, h.Line, h.Term, h.Text)
	}
	stale, err := repocheck.StaleAllowlist(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stale {
		t.Errorf("repocheck.TemporaryAllowlist entry no longer matches, remove it: %s", s)
	}
}

func TestRepositoryHasNoStubMarkers(t *testing.T) {
	root, err := repocheck.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	hits, err := repocheck.ScanStubs(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("%s:%d: stub marker %q: %s", h.File, h.Line, h.Term, h.Text)
	}
}
