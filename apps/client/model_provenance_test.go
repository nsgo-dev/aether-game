package main

import (
	"fmt"
	"io/fs"
	"maps"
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

// fieldSculpts are the sculpt sources `make build-field` compiles into the field scenery set instead of <name>.glb next to the source.
var fieldSculpts = map[string]string{
	"cloud.sculpt.yaml": "field/cloud.glb",
	"ridge.sculpt.yaml": "field/ridge.glb",
}

// fieldPyModels are the root-level models assets_src/field.py writes with kiln cad; every other model under field/ comes from field.py or districts.py too.
var fieldPyModels = map[string]bool{
	"boss_astral.glb":   true,
	"boss_colossus.glb": true,
	"boss_frost.glb":    true,
	"glider.glb":        true,
}

// sanctuaryModels are the Sanctuary buildings, mounts, pets and summons assets_src/sanctuary.py writes with kiln cad (`make build-sanctuary`).
var sanctuaryModels = map[string]bool{
	"world/world_castle.glb": true, "world/world_cottage.glb": true, "world/world_tavern.glb": true, "world/world_windmill.glb": true,
	"world/world_well.glb": true, "world/world_pillar.glb": true, "world/world_arch.glb": true, "world/world_torch.glb": true,
	"world/world_chest.glb": true, "world/world_tree_green.glb": true, "world/world_tree_sakura.glb": true, "world/world_bush.glb": true,
	"mounts/mount_steed.glb": true, "mounts/mount_wolf.glb": true, "mounts/mount_broom.glb": true, "mounts/mount_sword.glb": true, "mounts/mount_phoenix.glb": true,
	"pets/pet_fox.glb": true, "pets/pet_owl.glb": true, "pets/pet_cub.glb": true, "pets/pet_dragon.glb": true, "pets/pet_lotus.glb": true, "pets/pet_wisp.glb": true,
	"pets/beast_panther.glb": true, "pets/summon_elemental.glb": true, "pets/summon_turret.glb": true, "pets/summon_totem.glb": true,
}

// generatorFor returns the Kiln CAD generator scripts (relative to assetSrcRoot) that write model, or nil when no generator does.
func generatorFor(model string) []string {
	switch {
	case fieldPyModels[model]:
		return []string{"field.py"}
	case sanctuaryModels[model]:
		return []string{"sanctuary.py"}
	case strings.HasPrefix(model, "field/") && !slices.Contains(slices.Collect(maps.Values(fieldSculpts)), model):
		return []string{"field.py", "districts.py"}
	case strings.HasPrefix(model, "relief/"):
		return []string{"architecture.py"}
	}
	return nil
}

// generatorNamesModel reports whether one of the scripts spells the model's name, or its kind after the first underscore ("fox" for pets/pet_fox.glb), as a string literal.
func generatorNamesModel(t *testing.T, scripts []string, model string) bool {
	t.Helper()
	stem := strings.TrimSuffix(filepath.Base(model), ".glb")
	names := []string{stem}
	if _, kind, ok := strings.Cut(stem, "_"); ok {
		names = append(names, kind)
	}
	for _, s := range scripts {
		body, err := os.ReadFile(filepath.Join(assetSrcRoot, s))
		if err != nil {
			t.Errorf("%s: generator %s is not committed: %v", model, s, err)
			continue
		}
		for _, n := range names {
			if strings.Contains(string(body), `"`+n+`"`) {
				return true
			}
		}
	}
	return false
}

// readModelFile reads a shipped model by its path relative to a shipped model root.
func readModelFile(model string) ([]byte, error) {
	if raw, err := os.ReadFile(filepath.Join("assets/models", filepath.FromSlash(model))); err == nil {
		return raw, nil
	}
	matches, err := filepath.Glob(filepath.Join("resources/zones", "*", filepath.FromSlash(model)))
	if err != nil || len(matches) == 0 {
		return nil, fmt.Errorf("model %s is not shipped: %v", model, err)
	}
	return os.ReadFile(matches[0])
}

// vrmPackedModels are the hero and her outfits. They are skinned to the 25-bone VRoid humanoid rig and carry the VRMC_vrm extension that pkg/toonchar's VRM loader needs, which no Kiln format (sculpt, cad or assembly) can express, so they come from CC0 VRoid sample models through the committed Go packers, or from a committed Blender script, instead (credited in assets/models/wardrobe/PROVENANCE.md). The test still requires each one's packer to be committed, and fails if a model is added to this group without one.
var vrmPackedModels = map[string]string{
	"aeloria_hero.glb":              "wardrobe/pack_hero.go",
	"wardrobe/outfit_royal.glb":     "wardrobe/pack_outfit.go",
	"wardrobe/outfit_sakura.glb":    "wardrobe/pack_outfit.go",
	"wardrobe/outfit_shino.glb":     "wardrobe/pack_outfit.go",
	"wardrobe/outfit_starfall.glb":  "wardrobe/pack_outfit.go",
	"wardrobe/outfit_tide.glb":      "wardrobe/pack_outfit.go",
	"wardrobe/outfit_verdant.glb":   "wardrobe/pack_outfit.go",
	"wardrobe/outfit_wayfinder.glb": "wardrobe/wayfinder/build_outfit.py",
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
	models := shippedModels(t)
	for _, m := range models {
		if packer, ok := vrmPackedModels[m]; ok {
			if _, err := os.Stat(filepath.Join(assetSrcRoot, filepath.FromSlash(packer))); err != nil {
				t.Errorf("%s: its packer %s is not committed: %v", m, packer, err)
			}
			continue
		}
		src, hasSource := kilnSourceFor(m)
		if scripts := generatorFor(m); scripts != nil {
			if hasSource {
				t.Errorf("%s is written by %v but also has the Kiln source %s", m, scripts, src)
			}
			if !generatorNamesModel(t, scripts, m) {
				t.Errorf("%s: none of %v names it", m, scripts)
			}
			continue
		}
		if !hasSource && !slices.Contains(slices.Collect(maps.Values(fieldSculpts)), m) {
			t.Errorf("%s has no Kiln source under assets_src (want %s.sculpt.yaml, .cad.yaml or .assembly.yaml) and no generator writes it", m, strings.TrimSuffix(m, ".glb"))
		}
	}
	for m := range fieldPyModels {
		if !slices.Contains(models, m) {
			t.Errorf("field.py model %s is not shipped", m)
		}
	}
	for m := range sanctuaryModels {
		if !slices.Contains(models, m) {
			t.Errorf("sanctuary.py model %s is not shipped", m)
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
		if field, ok := fieldSculpts[rel]; ok {
			// make build-field compiles these with explicit flags, not the "# kiln-flags:" loop.
			if !slices.Contains(models, field) {
				t.Errorf("%s compiles to %s, which is not shipped", rel, field)
			}
			return nil
		}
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
