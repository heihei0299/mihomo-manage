package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/heihei0299/mihomo-manage"

// internalDependencyAllowlist records the permitted edges between the
// repository's internal packages. The composition root (this package) may
// import them all; every other edge is a deliberate architecture decision and
// must be recorded here together with its reason.
var internalDependencyAllowlist = map[string]map[string]bool{
	"internal/manager": {
		"internal/configmerge": true, // pure override-merge engine (ADR-0013)
		"internal/lock":        true, // file-lock mechanics below manager
		"internal/platform":    true, // shared unsupported-platform contract
		"internal/release":     true, // release HTTP/GitHub mechanics
		"internal/scheduler":   true, // ADR-0009 platform mechanics below manager
		"internal/service":     true, // systemd / Service Control Manager mechanics
	},
	"internal/cli": {
		"internal/manager": true, // caller-facing role contracts
		"internal/editor":  true, // launch the user's editor for config files
		"internal/logs":    true, // logs command adapter
	},
	"internal/tui": {
		"internal/manager": true, // caller-facing role contracts
		"internal/editor":  true, // launch the user's editor for config files
	},
	"internal/ownership": {},
	"internal/logs": {
		"internal/platform": true, // shared unsupported-platform contract
	},
	"internal/elevation":   {},
	"internal/editor":      {},
	"internal/configmerge": {},
	"internal/lock": {
		"internal/platform": true, // shared unsupported-platform contract
	},
	"internal/platform":  {},
	"internal/release":   {},
	"internal/scheduler": {},
	"internal/service": {
		"internal/platform": true, // shared unsupported-platform contract
	},
	"internal/system": {
		"internal/platform": true, // shared layout and permission contract
		"internal/release":  true, // release HTTP/GitHub mechanics
	},
}

func internalPackagePath(importPath string) string {
	if importPath == modulePrefix {
		return "."
	}
	if !strings.HasPrefix(importPath, modulePrefix+"/") {
		return ""
	}
	return strings.TrimPrefix(importPath, modulePrefix+"/")
}

// TestInternalPackageDependenciesStayOneWay keeps the presentation packages
// (cli, tui) from reaching into each other or into implementation packages, so
// manager contracts remain the only shared vocabulary.
func TestInternalPackageDependenciesStayOneWay(t *testing.T) {
	entries, err := os.ReadDir("internal")
	if err != nil {
		t.Fatalf("read internal: %v", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkgPath := filepath.ToSlash(filepath.Join("internal", entry.Name()))
		if _, declared := internalDependencyAllowlist[pkgPath]; !declared {
			t.Errorf("%s has no declared dependency contract; add it to internalDependencyAllowlist", pkgPath)
		}
	}

	fileset := token.NewFileSet()
	for pkgPath, allowed := range internalDependencyAllowlist {
		dir := filepath.FromSlash(pkgPath)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fileset, filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatalf("unquote import in %s: %v", name, err)
				}
				target := internalPackagePath(importPath)
				if target == "" || target == pkgPath {
					continue
				}
				if !allowed[target] {
					t.Errorf("%s imports %s; record this edge in architecture_test.go if it is intentional", filepath.Join(pkgPath, name), importPath)
				}
			}
		}
	}
}

// TestInternalPackagesDocumentTheirBoundary keeps each package's role visible
// at its entry point, so a new package cannot land without stating what it
// owns and what stays outside it.
func TestInternalPackagesDocumentTheirBoundary(t *testing.T) {
	entries, err := os.ReadDir("internal")
	if err != nil {
		t.Fatalf("read internal: %v", err)
	}
	fileset := token.NewFileSet()
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkgPath := filepath.Join("internal", entry.Name())
		files, err := os.ReadDir(pkgPath)
		if err != nil {
			t.Fatalf("read %s: %v", pkgPath, err)
		}
		documented := false
		for _, file := range files {
			name := file.Name()
			if file.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(fileset, filepath.Join(pkgPath, name), nil, parser.ParseComments)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			if parsed.Doc != nil && strings.TrimSpace(parsed.Doc.Text()) != "" {
				documented = true
				break
			}
		}
		if !documented {
			t.Errorf("%s has no package comment stating its boundary", pkgPath)
		}
	}
}
