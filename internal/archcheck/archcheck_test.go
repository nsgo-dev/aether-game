package archcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/nsgo-dev/aether-game"

// headlessRoots are the packages that dedicated servers and headless tests build; they must stay free of NSGo UI/GPU code.
var headlessRoots = []string{
	"./data/...",
	"./pkg/protocol/...",
	"./pkg/sim/...",
	"./pkg/server/...",
	"./pkg/client/...",
	"./pkg/auth/...",
}

const (
	nsgoMod = "github.com/nsgo-dev/nsgo"
	gameMod = "github.com/nsgo-dev/game"
)

// uiGPUExact are NSGo packages denied by exact import path: the nsgo root package is nsgo.Run, which opens the application window.
var uiGPUExact = []string{nsgoMod}

// uiGPUTrees are NSGo and NSGo Game package trees that implement the widget tree, windowing, platform backends, GPU devices, shaders, audio devices or renderers. A package is denied when its path equals an entry or lies below it.
var uiGPUTrees = []string{
	nsgoMod + "/apple",
	nsgoMod + "/audio",
	nsgoMod + "/core",
	nsgoMod + "/desktop",
	nsgoMod + "/gamepad",
	nsgoMod + "/gpu",
	nsgoMod + "/icons",
	nsgoMod + "/internal/appstartup",
	nsgoMod + "/internal/audiosession",
	nsgoMod + "/internal/backend",
	nsgoMod + "/internal/devtools",
	nsgoMod + "/internal/driver",
	nsgoMod + "/internal/engine",
	nsgoMod + "/internal/layout",
	nsgoMod + "/internal/platform",
	nsgoMod + "/internal/shader",
	nsgoMod + "/internal/shaderir",
	nsgoMod + "/internal/testhost",
	nsgoMod + "/microphone",
	nsgoMod + "/miniprogram",
	nsgoMod + "/mobile",
	nsgoMod + "/nsgotest",
	nsgoMod + "/screencapture",
	nsgoMod + "/ui",
	nsgoMod + "/web",
	nsgoMod + "/widget",
	gameMod + "/pkg/anim3d",
	gameMod + "/pkg/camera",
	gameMod + "/pkg/editor",
	gameMod + "/pkg/fog",
	gameMod + "/pkg/gameui",
	gameMod + "/pkg/hostbridge",
	gameMod + "/pkg/input",
	gameMod + "/pkg/launcher",
	gameMod + "/pkg/lights2d",
	gameMod + "/pkg/particles",
	gameMod + "/pkg/pixelfx",
	gameMod + "/pkg/postfx",
	gameMod + "/pkg/render3d",
	gameMod + "/pkg/scene3d",
	gameMod + "/pkg/screen",
	gameMod + "/pkg/softraster",
	gameMod + "/pkg/sprite",
	gameMod + "/pkg/text",
}

// frameworkEdges are the only imports of a denied package that the headless graph may contain from a package that is not itself denied. Every one of them is an NSGo Game data/simulation package that couples to NSGo's UI core, GPU or audio packages for helper types, so the headless roots reach them only through NSGo Game, never through code in this repository. No package of this module may appear here. An entry that the graph no longer contains fails the test, so the list shrinks as soon as NSGo Game drops the coupling (https://github.com/nsgo-dev/nsgo-game/issues/3932).
var frameworkEdges = map[string][]string{
	// world3d's heightmaps pull in quality's device classification, which takes a *gpu.Device and *core.Env (quality/device.go).
	gameMod + "/pkg/quality": {nsgoMod + "/core", nsgoMod + "/gpu"},
	// world3d → tilemap → sprite: tile layers carry sprite atlases and core colors.
	gameMod + "/pkg/tilemap": {nsgoMod + "/core", gameMod + "/pkg/sprite"},
	// physics and physics3d expose core.Point/core.Color debug-draw helpers.
	gameMod + "/pkg/physics":   {nsgoMod + "/core"},
	gameMod + "/pkg/physics3d": {nsgoMod + "/core"},
	gameMod + "/pkg/math2d":    {nsgoMod + "/core"},
	// sprite's tint helpers.
	gameMod + "/internal/flashcolor": {nsgoMod + "/core"},
	// progression's save files go through pkg/save, which stores mixer volumes from pkg/sound, which plays through nsgo/audio.
	gameMod + "/pkg/save":  {nsgoMod + "/core"},
	gameMod + "/pkg/sound": {nsgoMod + "/audio", nsgoMod + "/core"},
}

func deniedUIGPU(path string) bool {
	if slices.Contains(uiGPUExact, path) {
		return true
	}
	for _, tree := range uiGPUTrees {
		if path == tree || strings.HasPrefix(path, tree+"/") {
			return true
		}
	}
	return false
}

func inModule(path string) bool {
	return path == module || strings.HasPrefix(path, module+"/")
}

type listedPackage struct {
	ImportPath string
	Imports    []string
	Standard   bool
	CgoFiles   []string
	Error      *struct{ Err string }
}

// repoRoot returns the directory holding the module's go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && bytes.Contains(data, []byte("module "+module+"\n")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod for %s above the test directory", module)
		}
		dir = parent
	}
}

// goTool returns the go command that runs this test: go test puts GOROOT/bin first on PATH, and GOROOT covers a direct run of the test binary.
func goTool(t *testing.T) string {
	t.Helper()
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	if root := runtime.GOROOT(); root != "" {
		path := filepath.Join(root, "bin", "go")
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	t.Skip("archcheck needs the go command (not on PATH and GOROOT is unknown); run it with go test")
	return ""
}

// goList runs go list -json with args and the extra environment, returning every package it prints.
func goList(t *testing.T, env []string, args ...string) []listedPackage {
	t.Helper()
	cmd := exec.Command(goTool(t), append([]string{"list", "-e", "-json=ImportPath,Imports,Standard,CgoFiles,Error"}, args...)...)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %s (%s): %v\n%s", strings.Join(args, " "), strings.Join(env, " "), err, stderr.String())
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// TestHeadlessPackagesAvoidUIGPU fails when data, pkg/protocol, pkg/sim, pkg/server, pkg/client or pkg/auth import an NSGo UI/GPU package directly, or reach one transitively through anything but the documented NSGo Game framework edges.
func TestHeadlessPackagesAvoidUIGPU(t *testing.T) {
	pkgs := goList(t, []string{"CGO_ENABLED=0"}, append([]string{"-deps"}, headlessRoots...)...)
	if len(pkgs) == 0 {
		t.Fatal("go list returned no packages for the headless roots")
	}
	byPath := make(map[string]listedPackage, len(pkgs))
	for _, p := range pkgs {
		byPath[p.ImportPath] = p
	}
	for _, root := range headlessRoots {
		path := module + "/" + strings.TrimSuffix(strings.TrimPrefix(root, "./"), "/...")
		if _, ok := byPath[path]; !ok {
			t.Errorf("headless root %s missing from go list -deps output", path)
		}
	}

	seen := map[string]map[string]bool{}
	var violations []string
	for _, p := range pkgs {
		if p.Error != nil {
			t.Errorf("go list %s: %s", p.ImportPath, p.Error.Err)
		}
		if deniedUIGPU(p.ImportPath) {
			continue // edges inside the framework's own UI layer are only reachable through an admitted edge below.
		}
		for _, imp := range p.Imports {
			if !deniedUIGPU(imp) {
				continue
			}
			if inModule(p.ImportPath) {
				violations = append(violations, p.ImportPath+" imports "+imp+" directly")
				continue
			}
			if slices.Contains(frameworkEdges[p.ImportPath], imp) {
				if seen[p.ImportPath] == nil {
					seen[p.ImportPath] = map[string]bool{}
				}
				seen[p.ImportPath][imp] = true
				continue
			}
			violations = append(violations, p.ImportPath+" imports "+imp+" ("+importChain(byPath, p.ImportPath)+")")
		}
	}
	sort.Strings(violations)
	for _, v := range violations {
		t.Errorf("headless package graph reaches an NSGo UI/GPU package: %s", v)
	}
	for importer, imps := range frameworkEdges {
		if inModule(importer) {
			t.Errorf("frameworkEdges may only list NSGo Game packages, not %s", importer)
		}
		for _, imp := range imps {
			if !seen[importer][imp] {
				t.Errorf("frameworkEdges entry %s -> %s is no longer in the headless graph; remove it", importer, imp)
			}
		}
	}
}

// importChain returns the shortest import chain from a module package to target, for failure messages.
func importChain(byPath map[string]listedPackage, target string) string {
	type step struct {
		path string
		prev *step
	}
	var queue []*step
	visited := map[string]bool{}
	for path := range byPath {
		if inModule(path) {
			queue = append(queue, &step{path: path})
			visited[path] = true
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].path < queue[j].path })
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		if s.path == target {
			var chain []string
			for ; s != nil; s = s.prev {
				chain = append(chain, s.path)
			}
			slices.Reverse(chain)
			return strings.Join(chain, " -> ")
		}
		for _, imp := range byPath[s.path].Imports {
			if !visited[imp] {
				visited[imp] = true
				queue = append(queue, &step{path: imp, prev: s})
			}
		}
	}
	return "via " + target
}

// cgoTargets are the platforms the repository ships to; cgo is enabled so go list reports any file that imports "C" instead of silently dropping it.
var cgoTargets = [][]string{
	{"GOOS=linux", "GOARCH=amd64"},
	{"GOOS=darwin", "GOARCH=arm64"},
	{"GOOS=windows", "GOARCH=amd64"},
	{"GOOS=android", "GOARCH=arm64"},
	{"GOOS=ios", "GOARCH=arm64"},
	{"GOOS=js", "GOARCH=wasm"},
}

// TestNoCgoInModule fails when any package of the module, on any shipped platform, has a cgo file.
func TestNoCgoInModule(t *testing.T) {
	for _, target := range cgoTargets {
		env := append([]string{"CGO_ENABLED=1"}, target...)
		pkgs := goList(t, env, "./...")
		if len(pkgs) == 0 {
			t.Fatalf("go list ./... (%s) returned no packages", strings.Join(target, " "))
		}
		for _, p := range pkgs {
			if inModule(p.ImportPath) && len(p.CgoFiles) > 0 {
				t.Errorf("%s (%s) uses cgo in %s", p.ImportPath, strings.Join(target, " "), strings.Join(p.CgoFiles, ", "))
			}
		}
	}
}

// TestNoImportCInSources parses every Go file in the repository, whatever its build tags, and fails on import "C".
func TestNoImportCInSources(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "bin" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		files++
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "C" {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s imports \"C\"", filepath.ToSlash(rel))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 50 {
		t.Fatalf("scanned only %d Go files under %s", files, root)
	}
}

// simDecls classifies pkg/sim's exported top-level declarations.
type simDecls struct {
	funcs   map[string]bool
	vars    map[string]bool
	consts  map[string]bool
	types   map[string]bool
	mutable map[string]bool // types with a pointer-receiver method
}

func parseSimDecls(t *testing.T, dir string) simDecls {
	t.Helper()
	d := simDecls{funcs: map[string]bool{}, vars: map[string]bool{}, consts: map[string]bool{}, types: map[string]bool{}, mutable: map[string]bool{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil {
					d.funcs[decl.Name.Name] = true
					continue
				}
				if star, ok := decl.Recv.List[0].Type.(*ast.StarExpr); ok {
					if id := receiverIdent(star.X); id != "" {
						d.mutable[id] = true
					}
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						d.types[spec.Name.Name] = true
					case *ast.ValueSpec:
						for _, n := range spec.Names {
							if decl.Tok == token.CONST {
								d.consts[n.Name] = true
							} else {
								d.vars[n.Name] = true
							}
						}
					}
				}
			}
		}
	}
	if len(d.funcs) == 0 || !d.types["World"] {
		t.Fatalf("parsed no pkg/sim API from %s", dir)
	}
	return d
}

func receiverIdent(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return receiverIdent(e.X)
	case *ast.IndexListExpr:
		return receiverIdent(e.X)
	}
	return ""
}

// simRoot returns the sim selector an expression is rooted at (sim.X[i].F → sim.X), or nil.
func simRoot(e ast.Expr, alias string) *ast.SelectorExpr {
	for {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == alias {
				return x
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// clientSimUses reports every way a client source file uses pkg/sim beyond reading constants, read-only variables and method-free types.
func clientSimUses(fset *token.FileSet, f *ast.File, decls simDecls) []string {
	alias := ""
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == module+"/pkg/sim" {
			alias = "sim"
			if imp.Name != nil {
				alias = imp.Name.Name
			}
		}
	}
	if alias == "" {
		return nil
	}
	if alias == "_" || alias == "." {
		return []string{fset.Position(f.Package).String() + ": pkg/sim imported as " + alias}
	}
	var bad []string
	report := func(n ast.Node, msg string) {
		bad = append(bad, fset.Position(n.Pos()).String()+": "+msg)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			id, ok := n.X.(*ast.Ident)
			if !ok || id.Name != alias {
				return true
			}
			name := n.Sel.Name
			switch {
			case decls.consts[name], decls.vars[name]:
			case decls.funcs[name]:
				report(n, "references sim."+name+", a function of the authoritative simulation")
			case decls.types[name] && decls.mutable[name]:
				report(n, "uses sim."+name+", a type with mutating methods")
			case decls.types[name]:
			default:
				report(n, "references unknown sim."+name)
			}
		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				if sel := simRoot(lhs, alias); sel != nil {
					report(lhs, "assigns to sim."+sel.Sel.Name)
				}
			}
		case *ast.IncDecStmt:
			if sel := simRoot(n.X, alias); sel != nil {
				report(n, "modifies sim."+sel.Sel.Name)
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				if sel := simRoot(n.X, alias); sel != nil {
					report(n, "takes the address of sim."+sel.Sel.Name)
				}
			}
		}
		return true
	})
	return bad
}

// TestClientReadsSimOnly fails when apps/client's non-test code calls a pkg/sim function, holds a pkg/sim type with mutating methods (such as *sim.World), or writes a pkg/sim variable. The client may read pkg/sim constants (portal positions, tick rate) but every gameplay change goes through a server command.
func TestClientReadsSimOnly(t *testing.T) {
	root := repoRoot(t)
	decls := parseSimDecls(t, filepath.Join(root, "pkg", "sim"))
	if !decls.mutable["World"] {
		t.Fatal("sim.World has no pointer-receiver methods; the mutation detector is not seeing pkg/sim")
	}
	dir := filepath.Join(root, "apps", "client")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, msg := range clientSimUses(fset, f, decls) {
			t.Error(msg)
		}
	}
	if checked == 0 {
		t.Fatal("no apps/client sources found")
	}
}

// TestClientSimDetector proves the detector flags each mutation shape and accepts constant reads.
func TestClientSimDetector(t *testing.T) {
	decls := simDecls{
		funcs:   map[string]bool{"NewWorld": true},
		vars:    map[string]bool{"Presets": true},
		consts:  map[string]bool{"TickRate": true},
		types:   map[string]bool{"World": true, "Point": true},
		mutable: map[string]bool{"World": true},
	}
	cases := map[string]bool{
		`x := sim.TickRate`:                              false,
		`x := sim.Presets[0]`:                            false,
		`var p sim.Point; _ = p`:                         false,
		`w := sim.NewWorld()`:                            true,
		`var w *sim.World; _ = w`:                        true,
		`sim.Presets[0] = "x"`:                           true,
		`sim.Presets = nil`:                              true,
		`p := &sim.Presets; _ = p`:                       true,
		`sim.Presets[1]++`:                               true,
		`x := sim.Missing`:                               true,
		`var y int; (sim.Presets)[0], y = "a", 1; _ = y`: true,
	}
	for body, want := range cases {
		src := "package p\nimport \"" + module + "/pkg/sim\"\nfunc f() {\n" + body + "\n}\n"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		if got := len(clientSimUses(fset, f, decls)) > 0; got != want {
			t.Errorf("%q: flagged=%v, want %v", body, got, want)
		}
	}
}

// TestDenylistMatching pins the UI/GPU matcher: trees match their subpackages, the nsgo root only exactly.
func TestDenylistMatching(t *testing.T) {
	for path, want := range map[string]bool{
		nsgoMod:                                 true,
		nsgoMod + "/core":                       true,
		nsgoMod + "/gpu":                        true,
		nsgoMod + "/internal/platform/linux":    true,
		nsgoMod + "/ui/chat":                    true,
		gameMod + "/pkg/render3d":               true,
		gameMod + "/pkg/online/netplay":         false,
		gameMod + "/pkg/world3d":                false,
		nsgoMod + "/coreutil":                   false,
		nsgoMod + "/i18n":                       false,
		module + "/pkg/sim":                     false,
		"github.com/nsgo-dev/nsgo-tsx/internal": false,
	} {
		if got := deniedUIGPU(path); got != want {
			t.Errorf("deniedUIGPU(%q) = %v, want %v", path, got, want)
		}
	}
}
