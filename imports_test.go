package etchmarkdown_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePrefix = "ekesti.dev/etch-markdown/"

// TestLayerImportDAG enforces the strict bottom-up tier boundaries of etch-markdown:
//   - ast: stdlib only
//   - parser: ast + github.com/yuin/goldmark/* (+ stdlib)
//   - math: ast + github.com/caelyreth/untie + public ekesti.dev/etch/* (never internal/*)
//   - view: ast, parser, math + ekesti.dev/limn/* + public ekesti.dev/etch/* (never internal/*)
//   - examples/*: ast, parser, math, view + ekesti.dev/limn/* + public ekesti.dev/etch/* (never internal/*)
func TestLayerImportDAG(t *testing.T) {
	t.Parallel()

	allowed := map[string][]string{
		"ast":      {},
		"parser":   {"ast"},
		"math":     {"ast"},
		"view":     {"ast", "parser", "math"},
		"examples": {"ast", "parser", "math", "view"},
	}
	allowEtch := map[string]bool{
		"math":     true,
		"view":     true,
		"examples": true,
	}
	allowLimn := map[string]bool{
		"view":     true,
		"examples": true,
	}
	allowUntie := map[string]bool{
		"math": true,
	}
	allowGoldmark := map[string]bool{
		"parser": true,
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(path), "/")
		if len(parts) < 2 {
			return nil
		}
		layer := parts[0]
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(impPath, "ekesti.dev/etch/internal/") {
				t.Errorf("%s imports forbidden Etch internal package %q", path, impPath)
			}
			if strings.HasPrefix(impPath, "github.com/caelyreth/untie/internal/") {
				t.Errorf("%s imports forbidden Untie internal package %q", path, impPath)
			}
			if strings.HasPrefix(impPath, "ekesti.dev/etch/") || impPath == "ekesti.dev/etch" {
				if !allowEtch[layer] {
					t.Errorf("%s (layer %q) must not import Etch package %q", path, layer, impPath)
				}
			}
			if impPath == "ekesti.dev/limn" || strings.HasPrefix(impPath, "ekesti.dev/limn/") {
				if !allowLimn[layer] {
					t.Errorf("%s (layer %q) must not import limn package %q", path, layer, impPath)
				}
			}
			if impPath == "github.com/caelyreth/untie" || strings.HasPrefix(impPath, "github.com/caelyreth/untie/") {
				if !allowUntie[layer] {
					t.Errorf("%s (layer %q) must not import untie package %q", path, layer, impPath)
				}
			}
			if impPath == "github.com/yuin/goldmark" || strings.HasPrefix(impPath, "github.com/yuin/goldmark/") {
				if !allowGoldmark[layer] {
					t.Errorf("%s (layer %q) must not import goldmark package %q", path, layer, impPath)
				}
				continue
			}
			if strings.HasPrefix(impPath, modulePrefix) {
				target := strings.Split(strings.TrimPrefix(impPath, modulePrefix), "/")[0]
				if target == layer {
					continue
				}
				if rules, ok := allowed[layer]; ok && !slices.Contains(rules, target) {
					t.Errorf("%s (layer %q) imports disallowed sibling/higher layer %q (%q)", path, layer, target, impPath)
				}
			} else if layer == "ast" || layer == "parser" {
				// ast is strictly stdlib; parser allows only ast + github.com/yuin/goldmark/*.
				firstSeg := strings.Split(impPath, "/")[0]
				if strings.Contains(firstSeg, ".") {
					t.Errorf("%s (layer %q) must not import external package %q", path, layer, impPath)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
}
