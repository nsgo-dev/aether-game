package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A bad -avatar file must surface as a recoverable error with no avatar, so renderer and paperdoll setup fall back to the default model instead of aborting GPU setup.
func TestOptionalAvatarFallsBackOnBadFile(t *testing.T) {
	if av, err := loadOptionalAvatar(""); av != nil || err != nil {
		t.Fatalf("no -avatar must load nothing without error, got %v, %v", av, err)
	}
	bad := filepath.Join(t.TempDir(), "broken.glb")
	if err := os.WriteFile(bad, []byte("not a glb"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, filepath.Join(t.TempDir(), "missing.glb")} {
		av, err := loadOptionalAvatar(path)
		if av != nil || err == nil {
			t.Fatalf("%s: want (nil, error) so setup keeps the default model, got %v, %v", path, av, err)
		}
	}
}
