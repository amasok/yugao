package archtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

const modulePath = "github.com/amasok/yugao"

// graph is the module's packages as `go list -deps` gives them, for the three GOOS that
// matter (files built for one OS only are seen too).
type graph struct {
	imports map[string]map[string]bool // module package (relative) -> import paths
	deps    map[string]map[string]bool // module package (relative) -> every package it reaches
	std     map[string]bool            // import paths of the standard library
	pkgs    map[string]*pkgInfo        // module package (relative) -> its folder and files
}

// pkgInfo is where the files of a module package are, for the checks that parse them
// (the text checks of texts_test.go).
type pkgInfo struct {
	dir   string
	files []string // non-test Go files, for any of linux, darwin and windows
	// tagged are the non-test Go files that none of linux, darwin and windows builds (a
	// `unix && !linux && !darwin` file, say). Only the text checks read them
	// (parsePackage); their imports are not in the graph.
	tagged []string
}

// TestDependencyDirection checks the imports of every package of the module against the
// tables in rules_test.go.
func TestDependencyDirection(t *testing.T) {
	g := loadModule(t)
	report(t, unknownPackages(g), "packages without a layer (add them to layers in rules_test.go)")
	report(t, importViolations(g), "imports that break the rules (ADR 0003, 0004)")
	report(t, indirectExternal(g), "external modules reached from domain, app, shared types or common (ADR 0004)")
	report(t, unusedExternal(g), "entries of external no longer used (delete them)")
}

// TestTablesFollowTheRules checks that the tables do not loosen the rules themselves.
func TestTablesFollowTheRules(t *testing.T) {
	var problems []string
	for mod, pkgs := range external {
		for _, p := range pkgs {
			l, ok := layerOf(p)
			if !ok || (l != layerAdapter && l != layerEntry && l != layerEntryCommon && l != layerWire) {
				problems = append(problems, fmt.Sprintf("external[%s] lets %s (layer %q) use it: only adapters, entry points (and what they share) and the wiring may", mod, p, l))
			}
		}
	}
	for p := range entryAdapters {
		if l, _ := layerOf(p); l != layerAdapter {
			problems = append(problems, fmt.Sprintf("entryAdapters has %s, which is not an adapter", p))
		}
		if p == "internal/store" || p == "internal/github" || p == "internal/config" || p == "internal/gitrepo" {
			problems = append(problems, fmt.Sprintf("entryAdapters has %s: the entry points reach it through the use cases", p))
		}
	}
	report(t, problems, "tables that break the rules")
}

func report(t *testing.T, problems []string, header string) {
	t.Helper()
	if len(problems) == 0 {
		return
	}
	sort.Strings(problems)
	t.Errorf("%s:\n  %s", header, strings.Join(problems, "\n  "))
}

// layerOf is the layer of the module package p (relative to the module).
func layerOf(p string) (layer, bool) {
	if l, ok := layers[p]; ok {
		return l, true
	}
	best, found := "", layer("")
	for k, l := range layers {
		dir, ok := strings.CutSuffix(k, "/...")
		if !ok {
			continue
		}
		if (p == dir || strings.HasPrefix(p, dir+"/")) && len(dir) > len(best) {
			best, found = dir, l
		}
	}
	return found, best != ""
}

// moduleRel is the module-relative path of import path imp, and whether it is in the module.
func moduleRel(imp string) (string, bool) {
	if imp == modulePath {
		return "", true
	}
	rel, ok := strings.CutPrefix(imp, modulePath+"/")
	return rel, ok
}

// externalModule is the entry of external that imp belongs to ("" if none).
func externalModule(imp string) string {
	for mod := range external {
		if imp == mod || strings.HasPrefix(imp, mod+"/") {
			return mod
		}
	}
	return ""
}

func under(imp string, roots []string) bool {
	for _, r := range roots {
		if imp == r || strings.HasPrefix(imp, r+"/") {
			return true
		}
	}
	return false
}

// importRule says why from (a module package) may not import imp ("" when it may). std
// says whether imp is in the standard library.
func importRule(from, imp string, std bool) string {
	fl, ok := layerOf(from)
	if !ok {
		return "" // reported by unknownPackages
	}
	if std {
		switch {
		case fl == layerDomain && under(imp, domainForbidden):
			return "the domain does not reach files, the network, processes or randomness"
		case (fl == layerEntry || fl == layerEntryCommon) && under(imp, entryForbidden):
			return "entry points run commands through adapters (gitrepo, browser)"
		}
		return ""
	}
	to, inModule := moduleRel(imp)
	if !inModule {
		mod := externalModule(imp)
		if mod == "" {
			return "an external module not in external (add it with the packages that may use it)"
		}
		if !slices.Contains(external[mod], from) {
			return fmt.Sprintf("only %s may import %s", strings.Join(external[mod], ", "), mod)
		}
		return ""
	}
	tl, ok := layerOf(to)
	if !ok {
		return "" // reported by unknownPackages
	}
	switch tl {
	case layerTest:
		return "nothing imports a package of tests"
	case layerTestSupport:
		if fl != layerTestSupport {
			return "only tests import testguard and testsupport"
		}
		return ""
	}
	allowed := map[layer][]layer{
		layerDomain:      {layerDomain},
		layerApp:         {layerApp, layerDomain, layerShared, layerCommon},
		layerAdapter:     {layerDomain, layerShared, layerCommon},
		layerEntry:       {layerApp, layerDomain, layerShared, layerCommon, layerEntryCommon},
		layerEntryCommon: {layerDomain, layerShared, layerCommon},
		layerShared:      {layerDomain, layerShared, layerCommon},
		layerCommon:      {},
		layerTestSupport: {layerTestSupport},
		layerWire:        {layerDomain, layerApp, layerAdapter, layerEntry, layerEntryCommon, layerShared, layerCommon, layerWire},
	}
	if fl == layerEntry && entryAdapters[to] {
		return ""
	}
	if fl == layerAdapter && slices.Contains(adapterImports[from], to) {
		return ""
	}
	if slices.Contains(envImporters, from) && to == "internal/env" {
		return ""
	}
	if slices.Contains(allowed[fl], tl) {
		return ""
	}
	return fmt.Sprintf("a %s package may not import a %s package", fl, tl)
}

func (g *graph) packages() []string {
	var ps []string
	for p := range g.imports {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	return ps
}

func unknownPackages(g *graph) []string {
	var out []string
	for _, p := range g.packages() {
		if _, ok := layerOf(p); !ok {
			out = append(out, p)
		}
	}
	return out
}

func importViolations(g *graph) []string {
	var out []string
	for _, p := range g.packages() {
		for imp := range g.imports[p] {
			if why := importRule(p, imp, g.std[imp]); why != "" {
				out = append(out, fmt.Sprintf("%s imports %s: %s", p, imp, why))
			}
		}
	}
	return out
}

// indirectExternal finds external packages reached, through any chain of imports, from a
// package of the domain, app, shared or common layers.
func indirectExternal(g *graph) []string {
	var out []string
	for _, p := range g.packages() {
		l, _ := layerOf(p)
		if l != layerDomain && l != layerApp && l != layerShared && l != layerCommon {
			continue
		}
		for d := range g.deps[p] {
			if _, in := moduleRel(d); !in && !g.std[d] {
				out = append(out, fmt.Sprintf("%s (%s) reaches %s", p, l, d))
			}
		}
	}
	return out
}

func unusedExternal(g *graph) []string {
	var out []string
	for mod, pkgs := range external {
		for _, p := range pkgs {
			if _, exists := g.imports[p]; !exists {
				continue // the package is not made yet
			}
			used := false
			for imp := range g.imports[p] {
				if imp == mod || strings.HasPrefix(imp, mod+"/") {
					used = true
				}
			}
			if !used {
				out = append(out, fmt.Sprintf("external[%s] lists %s, which does not import it", mod, p))
			}
		}
	}
	return out
}

type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	CgoFiles   []string
	// IgnoredGoFiles are the files the build constraints leave out for this GOOS (test
	// files among them too).
	IgnoredGoFiles []string
	Standard       bool
	Imports        []string
	Deps           []string
	Module         *struct{ Path string }
}

// threeSystems are the GOOS yugao is built for.
var threeSystems = []string{"linux", "darwin", "windows"}

// loadModule runs `go list -deps -json ./...` at the module's root for linux, darwin and
// windows, and merges what they say.
func loadModule(t *testing.T) *graph {
	t.Helper()
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	g := &graph{imports: map[string]map[string]bool{}, deps: map[string]map[string]bool{}, std: map[string]bool{}, pkgs: map[string]*pkgInfo{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	errs := make([]error, len(threeSystems))
	for i, goos := range threeSystems {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pkgs, err := goList(gocmd, root, goos)
			if err != nil {
				errs[i] = fmt.Errorf("GOOS=%s: %w", goos, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, p := range pkgs {
				if p.Standard {
					g.std[p.ImportPath] = true
					continue
				}
				rel, ok := moduleRel(p.ImportPath)
				if !ok {
					continue
				}
				if g.imports[rel] == nil {
					g.imports[rel], g.deps[rel] = map[string]bool{}, map[string]bool{}
				}
				for _, imp := range p.Imports {
					g.imports[rel][imp] = true
				}
				for _, d := range p.Deps {
					g.deps[rel][d] = true
				}
				info := g.pkgs[rel]
				if info == nil {
					info = &pkgInfo{dir: p.Dir}
					g.pkgs[rel] = info
				}
				for _, f := range slices.Concat(p.GoFiles, p.CgoFiles) {
					if !slices.Contains(info.files, f) {
						info.files = append(info.files, f)
					}
				}
				for _, f := range p.IgnoredGoFiles {
					if !strings.HasSuffix(f, "_test.go") && !slices.Contains(info.tagged, f) {
						info.tagged = append(info.tagged, f)
					}
				}
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if len(g.imports) == 0 {
		t.Fatal("go list found no package of the module")
	}
	for _, p := range g.pkgs { // a file some system builds is in files, not tagged
		p.tagged = slices.DeleteFunc(p.tagged, func(f string) bool { return slices.Contains(p.files, f) })
	}
	return g
}

func goList(gocmd, dir, goos string) ([]listedPackage, error) {
	cmd := exec.Command(gocmd, "list", "-deps", "-json", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOWORK=off", "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, stderr.String())
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}
