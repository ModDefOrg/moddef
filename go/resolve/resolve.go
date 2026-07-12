// SPDX-License-Identifier: Apache-2.0

// Package resolve resolves ModDef imports (spec §19) into a symbol table the
// linter uses to check cross-document references. It handles local-path and
// package-URI imports, alias namespacing, cycle detection, checksum
// verification, and cross-import collisions (rules MDE201–MDE204, ADR-0005).
package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// Finding is a resolution-time diagnostic (mirrors linter.Finding).
type Finding struct {
	Rule     string
	Severity string
	Message  string
	Path     string
}

// Symbols is the resolved set of identifiers available to a document, keyed by
// bare id and (for aliased imports) by "alias:id".
type Symbols struct {
	EnumIDs      map[string]bool
	StructIDs    map[string]bool
	MeasurandIDs map[string]bool
	// Catalog maps base_quantity -> canonical_unit from resolved measurand
	// definitions, so the linter can validate against the imported catalog
	// (e.g. moddef:stdlib:measurands) rather than a hardcoded mirror.
	Catalog  map[string]string
	Imports  []string // resolved URIs (for unused-import detection)
	Findings []Finding
}

func newSymbols() *Symbols {
	return &Symbols{
		EnumIDs:      map[string]bool{},
		StructIDs:    map[string]bool{},
		MeasurandIDs: map[string]bool{},
		Catalog:      map[string]string{},
	}
}

// Loader fetches an import URI to a document, relative to the importing file.
// resolvedKey uniquely identifies the loaded document (for cycle detection).
type Loader interface {
	Load(uri, fromPath string) (doc *moddefv1.ModDefDocument, resolvedKey string, err error)
}

// FSLoader resolves local paths relative to the importer and package URIs
// against PackageRoots; InMemory entries (keyed by exact URI) take precedence
// and stand in for a registry/cache during tests.
type FSLoader struct {
	PackageRoots []string
	InMemory     map[string]*moddefv1.ModDefDocument
}

// IsPackageURI reports whether uri is a package reference (moddef:/vendor:)
// rather than a filesystem path.
func IsPackageURI(uri string) bool {
	return strings.HasPrefix(uri, "moddef:") || strings.HasPrefix(uri, "vendor:")
}

// Load implements Loader.
func (l *FSLoader) Load(uri, fromPath string) (*moddefv1.ModDefDocument, string, error) {
	if l.InMemory != nil {
		if d, ok := l.InMemory[uri]; ok {
			return d, uri, nil
		}
	}
	if IsPackageURI(uri) {
		path, err := l.packagePath(uri)
		if err != nil {
			return nil, uri, err
		}
		d, _, err := core.Load(path)
		return d, uri, err
	}
	// Local path import, relative to the importing file's directory.
	path := uri
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(fromPath), uri)
	}
	d, _, err := core.Load(path)
	return d, path, err
}

// packagePath maps a package URI to a file under one of PackageRoots, e.g.
// moddef:stdlib:measurands:1.0.0 -> <root>/stdlib/measurands/1.0.0/*.moddef.yaml.
func (l *FSLoader) packagePath(uri string) (string, error) {
	parts := strings.Split(uri, ":")
	if len(parts) < 3 {
		return "", fmt.Errorf("malformed package uri %q", uri)
	}
	version := parts[len(parts)-1]
	chain := parts[:len(parts)-1] // e.g. [moddef stdlib measurands]
	name := chain[len(chain)-1]
	fullRel := filepath.Join(append(append([]string{}, chain...), version)...)
	for _, root := range l.PackageRoots {
		for _, cand := range []string{
			// Compact layout (root is already the scope, e.g. PackageRoots=["stdlib"]):
			filepath.Join(root, name, version, name+".moddef.yaml"),
			filepath.Join(root, name, version, name+".moddef.json"),
			filepath.Join(root, name, name+".moddef.yaml"),
			filepath.Join(root, name+".moddef.yaml"),
			// Full scope-chain layout:
			filepath.Join(root, fullRel, name+".moddef.yaml"),
			filepath.Join(root, fullRel, name+".moddef.json"),
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("package %q not found in roots %v", uri, l.PackageRoots)
}

// Resolve walks the import graph of doc (located at fromPath) and returns the
// resolved symbol table plus any MDE201–MDE204 findings.
func Resolve(doc *moddefv1.ModDefDocument, fromPath string, loader Loader) *Symbols {
	syms := newSymbols()
	source := map[string]string{} // bare id -> uri that defined it (collision tracking)
	stack := map[string]bool{}    // for cycle detection (by resolved key)

	var walk func(d *moddefv1.ModDefDocument, from string)
	walk = func(d *moddefv1.ModDefDocument, from string) {
		for _, imp := range d.GetImports() {
			uri := imp.GetUri()
			if stack[uri] {
				syms.add(Finding{"MDE203", "error", fmt.Sprintf("import cycle detected at %q", uri), "imports"})
				continue
			}
			child, key, err := loader.Load(uri, from)
			if err != nil {
				syms.add(Finding{"MDE201", "error", fmt.Sprintf("import %q does not resolve: %v", uri, err), "imports"})
				continue
			}
			if want := imp.GetChecksumSha256(); want != "" {
				if got := checksum(child); got != want {
					syms.add(Finding{"MDE202", "error",
						fmt.Sprintf("import %q checksum mismatch (want %s, got %s)", uri, want, got), "imports"})
				}
			}
			syms.Imports = append(syms.Imports, uri)
			registerSymbols(child, imp.GetAlias(), uri, syms, source)

			stack[uri] = true
			walk(child, key)
			delete(stack, uri)
		}
	}
	walk(doc, fromPath)
	return syms
}

func registerSymbols(d *moddefv1.ModDefDocument, alias, uri string, syms *Symbols, source map[string]string) {
	reg := func(set map[string]bool, id string) {
		if id == "" {
			return
		}
		if alias != "" {
			set[alias+":"+id] = true
			return
		}
		if prev, ok := source[id]; ok && prev != uri {
			syms.add(Finding{"MDE204", "error",
				fmt.Sprintf("identifier %q imported from both %q and %q without alias", id, prev, uri), "imports"})
		}
		source[id] = uri
		set[id] = true
	}
	for _, e := range d.GetEnums() {
		reg(syms.EnumIDs, e.GetTypeId())
	}
	for _, s := range d.GetStructs() {
		reg(syms.StructIDs, s.GetTypeId())
	}
	for _, m := range d.GetMeasurands() {
		reg(syms.MeasurandIDs, m.GetMeasurandId())
		if bq := m.GetBaseQuantity(); bq != "" {
			syms.Catalog[bq] = m.GetCanonicalUnit()
		}
	}
}

func (s *Symbols) add(f Finding) { s.Findings = append(s.Findings, f) }

func checksum(doc *moddefv1.ModDefDocument) string {
	b, err := core.Marshal(doc, core.FormatBinary)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
