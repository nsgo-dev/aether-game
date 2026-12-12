package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// shippedModelRoots are the client directories that ship .glb models: assets/models is embedded into the binary, and resources/zones holds the models a zone downloads after login. Both are covered so moving a model between them cannot drop it from the check.
var shippedModelRoots = []string{"assets/models", "resources/zones"}

// assetSrcRoot is the repository's Kiln source tree, relative to this package's directory (where go test runs).
const assetSrcRoot = "../../assets_src"

// modelsWithoutKilnSource is the only exception to "every shipped model compiles from a Kiln source": a CC-BY model fetched with `kiln assets` (credited in resources/zones/world/pets/PROVENANCE.md).
var modelsWithoutKilnSource = map[string]bool{
	"pets/summon_totem.glb": true,
}

// vrmPackedModels are the hero and her outfits. They are skinned to the 25-bone VRoid humanoid rig and carry the VRMC_vrm extension that pkg/toonchar's VRM loader needs, which no Kiln format (sculpt, cad or assembly) can express, so they come from CC0 VRoid sample models through the committed Go packers instead (credited in assets/models/wardrobe/PROVENANCE.md). The test still requires each one's packer to be committed, and fails if a model is added to this group without one.
var vrmPackedModels = map[string]string{
	"aeloria_hero.glb":             "wardrobe/pack_hero.go",
	"wardrobe/outfit_royal.glb":    "wardrobe/pack_outfit.go",
	"wardrobe/outfit_sakura.glb":   "wardrobe/pack_outfit.go",
	"wardrobe/outfit_shino.glb":    "wardrobe/pack_outfit.go",
	"wardrobe/outfit_starfall.glb": "wardrobe/pack_outfit.go",
	"wardrobe/outfit_tide.glb":     "wardrobe/pack_outfit.go",
	"wardrobe/outfit_verdant.glb":  "wardrobe/pack_outfit.go",
}

// shippedModels lists every .glb under the shipped model roots, keyed by its path relative to the root ("enemies/gale-slime.glb").
func shippedModels(t *testing.T) []string {
	t.Helper()
	var models []string
	for _, root := range shippedModelRoots {
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".glb") {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if root == "resources/zones" {
				// resources/zones/<zone>/<dir>/<name>.glb ships the same model path as assets/models/<dir>/<name>.glb.
				_, rel, _ = strings.Cut(rel, "/")
			}
			if slices.Contains(models, rel) {
				t.Errorf("%s ships from two roots", rel)
			}
			models = append(models, rel)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(models) == 0 {
		t.Fatal("no .glb models found under", shippedModelRoots)
	}
	slices.Sort(models)
	return models
}

// kilnSourceFor returns the assets_src path (relative to assetSrcRoot) that `make build-models` compiles into model: <dir>/<name>.sculpt.yaml for sculpted models, and the wardrobe's .cad.yaml weapons and offhands or .assembly.yaml accessories.
func kilnSourceFor(model string) (string, bool) {
	base := strings.TrimSuffix(model, ".glb")
	for _, ext := range []string{".sculpt.yaml", ".cad.yaml", ".assembly.yaml"} {
		if _, err := os.Stat(filepath.Join(assetSrcRoot, filepath.FromSlash(base+ext))); err == nil {
			return base + ext, true
		}
	}
	return "", false
}

func TestEveryShippedModelHasAKilnSource(t *testing.T) {
	if len(modelsWithoutKilnSource) != 1 || !modelsWithoutKilnSource["pets/summon_totem.glb"] {
		t.Fatalf("the no-source allowlist may only hold pets/summon_totem.glb, got %v", modelsWithoutKilnSource)
	}
	models := shippedModels(t)
	for _, m := range models {
		if packer, ok := vrmPackedModels[m]; ok {
			if _, err := os.Stat(filepath.Join(assetSrcRoot, filepath.FromSlash(packer))); err != nil {
				t.Errorf("%s: its packer %s is not committed: %v", m, packer, err)
			}
			continue
		}
		src, ok := kilnSourceFor(m)
		if modelsWithoutKilnSource[m] {
			if ok {
				t.Errorf("%s is allowlisted as source-less but has %s; drop it from the allowlist", m, src)
			}
			continue
		}
		if !ok {
			t.Errorf("%s has no Kiln source under assets_src (want %s.sculpt.yaml, .cad.yaml or .assembly.yaml)", m, strings.TrimSuffix(m, ".glb"))
		}
	}
	for m := range modelsWithoutKilnSource {
		if !slices.Contains(models, m) {
			t.Errorf("allowlisted %s is not shipped any more; drop it from the allowlist", m)
		}
	}
	for m := range vrmPackedModels {
		if !slices.Contains(models, m) {
			t.Errorf("VRM-packed %s is not shipped any more; drop it from vrmPackedModels", m)
		}
	}
}

var kilnFlagsHeader = regexp.MustCompile(`^# kiln-flags: (-\S+( \S+)*)\n`)

// Every sculpt source must compile to a shipped model (so no sculpt is dead weight or silently unbuilt) and carry the "# kiln-flags:" first line the build-models Makefile loop reads.
func TestEverySculptSourceHasAShippedModel(t *testing.T) {
	models := shippedModels(t)
	var sculpts int
	err := filepath.WalkDir(assetSrcRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sculpt.yaml") {
			return err
		}
		sculpts++
		rel, err := filepath.Rel(assetSrcRoot, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		model := strings.TrimSuffix(rel, ".sculpt.yaml") + ".glb"
		if !slices.Contains(models, model) {
			t.Errorf("%s compiles to %s, which is not shipped under %v", rel, model, shippedModelRoots)
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !kilnFlagsHeader.Match(body) {
			t.Errorf("%s: first line must be \"# kiln-flags: <kiln sculpt flags>\" for make build-models", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if sculpts == 0 {
		t.Fatal("no sculpt sources found under", assetSrcRoot)
	}
}
