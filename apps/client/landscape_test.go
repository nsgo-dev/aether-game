package main

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo/gpu"
)

// shippedLandscapeSheets decodes the landscape zone's sheets from resources/zones/landscape/.
func shippedLandscapeSheets(t *testing.T) landscapeImages {
	t.Helper()
	var out landscapeImages
	for file, dst := range map[string]**image.RGBA{"ground.jpg": &out.ground, "craft.jpg": &out.craft, "leaf.png": &out.leaf, "landmarks.png": &out.landmarks, "tides.jpg": &out.tides} {
		raw, err := os.ReadFile(filepath.Join("resources", "zones", zoneLandscape, file))
		if err != nil {
			t.Fatal(err)
		}
		img, err := decodeArtBytes(file, raw)
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != landscapeSheetSize || b.Dy() != landscapeSheetSize {
			t.Fatalf("%s is %v, want %d square", file, b, landscapeSheetSize)
		}
		*dst = img
	}
	return out
}

// The renderer paints same-sized placeholders until the landscape zone downloads, then the shipped sheets.
func TestLandscapeSheetsComeFromTheLandscapeZone(t *testing.T) {
	saved := zoneAssets
	t.Cleanup(func() { zoneAssets = saved })
	zoneAssets = newZoneAssetStore()

	if _, err := downloadedLandscape(); !errors.Is(err, errZoneAssetPending) {
		t.Fatalf("before the download: err = %v, want errZoneAssetPending", err)
	}
	lt := newLandscapeTextures()
	if lt.painted {
		t.Fatal("placeholders reported as painted")
	}
	for name, img := range map[string]*image.RGBA{"ground": lt.sheets.ground, "craft": lt.sheets.craft, "leaf": lt.sheets.leaf, "landmarks": lt.sheets.landmarks, "tides": lt.sheets.tides} {
		if b := img.Bounds(); b.Dx() != landscapeSheetSize || b.Dy() != landscapeSheetSize {
			t.Errorf("%s placeholder is %v; UpdateImage needs the sheet size", name, b)
		}
	}
	for i := 3; i < len(lt.sheets.leaf.Pix); i += 4 {
		if lt.sheets.leaf.Pix[i] != 0 {
			t.Fatal("the leaf placeholder must be transparent so leaf cards stay hidden")
		}
	}

	l := newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{}
	l.attach(reader.read)
	l.request(zoneLandscape)
	reader.flush()
	if st := l.state(zoneLandscape); !st.complete() {
		t.Fatalf("landscape zone after download: %+v", st)
	}
	got, err := downloadedLandscape()
	if err != nil {
		t.Fatal(err)
	}
	want := shippedLandscapeSheets(t)
	for name, pair := range map[string][2]*image.RGBA{"ground": {got.ground, want.ground}, "craft": {got.craft, want.craft}, "leaf": {got.leaf, want.leaf}, "landmarks": {got.landmarks, want.landmarks}, "tides": {got.tides, want.tides}} {
		if !bytes.Equal(pair[0].Pix, pair[1].Pix) {
			t.Errorf("downloaded %s sheet differs from the shipped file", name)
		}
	}
	if !newLandscapeTextures().painted {
		t.Error("a renderer set up after the download should paint the real sheets at once")
	}
}

// The dungeon floor mosaics are not embedded: the renderer uploads same-sized placeholders until the landscape zone downloads, then repaints them with the shipped files.
func TestDungeonFloorsComeFromTheLandscapeZone(t *testing.T) {
	if _, err := decodeEmbeddedArtImage("floor_frost.jpg"); err == nil {
		t.Fatal("floor_frost.jpg is still embedded")
	}
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{}
	zoneLoader.attach(reader.read)

	if _, err := downloadedDungeonFloors(); !errors.Is(err, errZoneAssetPending) {
		t.Fatalf("before the download: err = %v, want errZoneAssetPending", err)
	}
	ph, painted := newDungeonFloors()
	if painted {
		t.Fatal("placeholders reported as painted")
	}
	for name, img := range map[string]*image.RGBA{"frost": ph.frost, "astral": ph.astral} {
		if b := img.Bounds(); b.Dx() != dungeonFloorSize || b.Dy() != dungeonFloorSize {
			t.Errorf("%s placeholder is %v; UpdateImage needs the mosaic size", name, b)
		}
	}

	sr := gpu.NewSoftwareRendererWithConfig(32, 32, gpu.FormatRGBA8Unorm, gpu.FormatDepth32Float, 1)
	defer sr.Close()
	dev := sr.Device()
	var r toonRenderer
	if err := r.setup(nil, dev, ""); err != nil {
		t.Fatal(err)
	}
	if r.landscape.floorsPainted || r.landscape.frost == nil || r.landscape.astral == nil {
		t.Fatal("setup should hold placeholder floor textures while the zone is pending")
	}
	reader.flush()
	r.syncLandscape(dev)
	if !r.landscape.floorsPainted {
		t.Fatal("syncLandscape did not repaint the floors after the download")
	}
	got, err := downloadedDungeonFloors()
	if err != nil {
		t.Fatal(err)
	}
	for file, img := range map[string]*image.RGBA{"floor_frost.jpg": got.frost, "floor_astral.jpg": got.astral} {
		raw, err := os.ReadFile(filepath.Join("resources", "zones", zoneLandscape, file))
		if err != nil {
			t.Fatal(err)
		}
		want, err := decodeArtBytes(file, raw)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(img.Pix, want.Pix) {
			t.Errorf("downloaded %s differs from the shipped file", file)
		}
	}
}

func TestLandscapeReliefRetry(t *testing.T) {
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	missing := "zones/landscape/relief/pylon_fine.glb"
	reader := &diskZoneReader{missing: map[string]bool{missing: true}}
	zoneLoader.attach(reader.read)
	sr := gpu.NewSoftwareRendererWithConfig(32, 32, gpu.FormatRGBA8Unorm, gpu.FormatDepth32Float, 1)
	defer sr.Close()
	dev := sr.Device()
	var r toonRenderer
	if err := r.setup(nil, dev, ""); err != nil {
		t.Fatal(err)
	}
	base := len(r.hubStaticProps)
	r.syncLandscape(dev)
	if len(r.field["sun_gate"].parts) == 0 || r.landscape.painted || len(r.hubStaticProps) != base {
		t.Fatal("expected the base building while the landscape is pending")
	}
	reader.flush()
	r.syncLandscape(dev)
	if !r.landscape.painted || len(r.hubStaticProps) != base || zoneLoader.state(zoneLandscape).err == nil {
		t.Fatal("missing relief should leave painted buildings available for retry")
	}
	delete(reader.missing, missing)
	zoneLoader.retry(zoneLandscape)
	reader.flush()
	r.syncLandscape(dev)
	loaded := len(r.hubStaticProps)
	if loaded <= base || len(r.field["sun_gate"].relief) != 2 || len(r.field["sail_mill"].relief) != 2 {
		t.Fatal("retry did not install both relief layers in the hub")
	}
	r.syncLandscape(dev)
	if len(r.hubStaticProps) != loaded {
		t.Fatal("repeated sync duplicated relief draws")
	}
}

// The loading screen waits for the landscape sheets as well as the world zone, shows the landscape download first, and lets a failed landscape through to the placeholders.
func TestWorldEntryWaitsForTheLandscapeZone(t *testing.T) {
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{missing: map[string]bool{}}
	zoneLoader.attach(reader.read)

	zoneLoader.request(zoneHero)
	zoneLoader.request(zoneWorld)
	reader.flush()
	if !zoneLoader.state(zoneWorld).complete() {
		t.Fatal("world zone did not download")
	}
	if worldZoneReadyToEnter() {
		t.Fatal("entered the world before the landscape sheets were even requested")
	}
	reader.missing["zones/landscape/leaf.png"] = true
	zoneLoader.request(zoneLandscape)
	if st := worldEntryZoneState(); st.label != zoneLoader.state(zoneLandscape).label || st.complete() {
		t.Fatalf("loading screen shows %+v while the landscape downloads", st)
	}
	if worldZoneReadyToEnter() {
		t.Fatal("entered the world while the landscape downloads")
	}
	reader.flush()
	if st := zoneLoader.state(zoneLandscape); st.err == nil {
		t.Fatalf("missing leaf sheet not reported: %+v", st)
	}
	if !worldZoneReadyToEnter() {
		t.Fatal("a failed landscape download must not block the world: the placeholders stay")
	}
	if st := worldEntryZoneState(); !st.complete() || st.label != zoneLoader.state(zoneWorld).label {
		t.Fatalf("after the landscape failed the loading screen shows %+v, want the finished world zone", st)
	}
	delete(reader.missing, "zones/landscape/leaf.png")
	zoneLoader.retry(zoneLandscape)
	reader.flush()
	if !zoneLoader.state(zoneLandscape).complete() {
		t.Fatal("landscape zone did not recover on retry")
	}
	if _, err := downloadedLandscape(); err != nil {
		t.Fatal(err)
	}
}

// Repainting the placeholder atlases with the downloaded sheets must give exactly the atlases a renderer set up with the sheets already downloaded builds, district swatches included.
func TestLandscapeRepaintMatchesAFreshPaint(t *testing.T) {
	shipped := shippedLandscapeSheets(t)
	build := func(sheets landscapeImages) *landscapeTextures {
		t.Helper()
		a, err := newLandscapeAtlas(sheets)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range districtProps {
			m, pal, err := paletteModel(fieldFile(name))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.project(name, m, pal); err != nil {
				t.Fatal(err)
			}
		}
		lt := &landscapeTextures{sheets: sheets, atlas: a}
		for _, name := range []string{"world_cottage.glb", "world_tavern.glb"} {
			raw, err := embeddedWorldFS.ReadFile("assets/models/world/" + name)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := gltf.Load(raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			img, err := houseAtlas(doc, name == "world_tavern.glb", sheets.craft)
			if err != nil {
				t.Fatal(err)
			}
			lt.houses = append(lt.houses, houseTexture{image: img})
		}
		return lt
	}
	repainted := build(placeholderLandscape())
	if err := repainted.repaintImages(shipped); err != nil {
		t.Fatal(err)
	}
	fresh := build(shipped)
	if !bytes.Equal(repainted.atlas.image.Pix, fresh.atlas.image.Pix) {
		t.Error("the repainted district atlas differs from one painted with the downloaded sheets")
	}
	for i := range fresh.houses {
		if !bytes.Equal(repainted.houses[i].image.Pix, fresh.houses[i].image.Pix) {
			t.Errorf("house atlas %d differs after repainting", i)
		}
	}
	if repainted.sheets.craft != shipped.craft {
		t.Error("repaintImages did not record the downloaded sheets")
	}
}

// The hero is not embedded: the renderer sets up without it and uploads it once its zone has downloaded, and the world waits for it.
func TestHeroComesFromItsZone(t *testing.T) {
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{}
	zoneLoader.attach(reader.read)

	sr := gpu.NewSoftwareRendererWithConfig(32, 32, gpu.FormatRGBA8Unorm, gpu.FormatDepth32Float, 1)
	defer sr.Close()
	dev := sr.Device()
	var r toonRenderer
	if err := r.setup(nil, dev, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.syncHero(time.Now()); err != nil || len(r.vrmParts) != 0 {
		t.Fatalf("before the download: %d hero parts, err %v", len(r.vrmParts), err)
	}
	snap := protocol.Snapshot{Zone: protocol.ZoneHub, Players: []protocol.PlayerSnapshot{{PeerID: 1}}}
	build := func() int {
		if _, err := r.buildScene(dev, 32, 32, snap, 1, 0, 0, .3, 8, 0, 0, 0, nil, time.Now(), false, 0, false); err != nil {
			t.Fatal(err)
		}
		return len(r.charDraws)
	}
	before := build()
	reader.flush()
	if !zoneLoader.state(zoneHero).complete() {
		t.Fatal("renderer setup did not request the hero zone")
	}
	if after := build(); len(r.vrmParts) == 0 || after <= before {
		t.Fatalf("after the download: %d hero parts, %d character draws, %d before", len(r.vrmParts), after, before)
	}
}

// The world has no retry button and the hero no fallback, so a failed hero download is tried again until it arrives.
func TestFailedHeroIsRetried(t *testing.T) {
	savedLoader, savedStore := zoneLoader, zoneAssets
	t.Cleanup(func() { zoneLoader, zoneAssets = savedLoader, savedStore })
	zoneAssets = newZoneAssetStore()
	zoneLoader = newZoneAssetLoader(zoneAssets, lazyAssetZones())
	reader := &diskZoneReader{missing: map[string]bool{"zones/hero/" + heroModelFile: true}}
	zoneLoader.attach(reader.read)
	zoneLoader.request(zoneHero)
	reader.flush()

	uploaded := false
	r := toonRenderer{loadHero: func() error { uploaded = true; return nil }}
	now := time.Unix(1000, 0)
	step := func(d time.Duration, wantReads int) {
		t.Helper()
		now = now.Add(d)
		if err := r.syncHero(now); err != nil {
			t.Fatal(err)
		}
		reader.flush()
		if len(reader.urls) != wantReads {
			t.Fatalf("%d reads, want %d", len(reader.urls), wantReads)
		}
	}
	step(0, 1)
	step(heroRetryDelay/2, 1)
	step(heroRetryDelay/2, 2)
	step(0, 2)
	reader.missing = nil
	step(heroRetryDelay, 3)
	if step(0, 3); !uploaded {
		t.Fatal("the hero was not uploaded after the retry succeeded")
	}
}
