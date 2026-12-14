package repocheck

import "testing"

func TestStubMarkers(t *testing.T) {
	for _, line := range []string{"// TODO: wire later", "FIXME", "return errors.New(\"not implemented\")", "Coming Soon", "lorem ipsum", "敬请期待"} {
		if len(StubMarkers(line)) == 0 {
			t.Errorf("StubMarkers(%q) found nothing", line)
		}
	}
	for _, line := range []string{"todos are tracked in issues", "Implemented in pkg/sim", "the toDoList field"} {
		if got := StubMarkers(line); len(got) != 0 {
			t.Errorf("StubMarkers(%q) = %v, want none", line, got)
		}
	}
}

func TestRepositoryHasNoStubMarkers(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	hits, err := ScanStubs(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("%s:%d: stub marker %q: %s", h.File, h.Line, h.Term, h.Text)
	}
}
