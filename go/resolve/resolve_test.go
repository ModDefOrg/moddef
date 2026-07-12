// SPDX-License-Identifier: Apache-2.0

package resolve

import (
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// memLoader resolves URIs from an in-memory map (a stand-in registry).
type memLoader map[string]*moddefv1.ModDefDocument

func (m memLoader) Load(uri, _ string) (*moddefv1.ModDefDocument, string, error) {
	if d, ok := m[uri]; ok {
		return d, uri, nil
	}
	return nil, uri, errNotFound(uri)
}

type errNotFound string

func (e errNotFound) Error() string { return "not found: " + string(e) }

func doc(imports ...*moddefv1.Import) *moddefv1.ModDefDocument {
	return &moddefv1.ModDefDocument{DocId: "x", Version: "1", Imports: imports}
}

func imp(uri, alias string) *moddefv1.Import {
	return &moddefv1.Import{Uri: uri, Alias: alias}
}

func findingRules(s *Symbols) map[string]bool {
	out := map[string]bool{}
	for _, f := range s.Findings {
		out[f.Rule] = true
	}
	return out
}

func TestResolveSymbolsAndAlias(t *testing.T) {
	measPkg := &moddefv1.ModDefDocument{
		DocId: "meas", Version: "1",
		Measurands: []*moddefv1.MeasurandDefinition{{MeasurandId: "active_power"}},
		Enums:      []*moddefv1.EnumType{{TypeId: "status"}},
	}
	root := doc(imp("moddef:stdlib:measurands:1.0.0", "meas"))
	loader := memLoader{"moddef:stdlib:measurands:1.0.0": measPkg}

	syms := Resolve(root, "root.moddef.yaml", loader)
	if len(syms.Findings) != 0 {
		t.Fatalf("unexpected findings: %v", syms.Findings)
	}
	if !syms.MeasurandIDs["meas:active_power"] {
		t.Error("aliased measurand not registered as meas:active_power")
	}
	if syms.MeasurandIDs["active_power"] {
		t.Error("aliased import should not register the bare id")
	}
	if !syms.EnumIDs["meas:status"] {
		t.Error("aliased enum not registered")
	}
}

func TestResolveUnresolved(t *testing.T) {
	root := doc(imp("./missing.moddef.yaml", ""))
	syms := Resolve(root, "root.moddef.yaml", memLoader{})
	if !findingRules(syms)["MDE201"] {
		t.Errorf("expected MDE201, got %v", syms.Findings)
	}
}

func TestResolveCycle(t *testing.T) {
	a := doc(imp("b", ""))
	b := doc(imp("a", ""))
	loader := memLoader{"a": a, "b": b}
	syms := Resolve(a, "a", loader)
	if !findingRules(syms)["MDE203"] {
		t.Errorf("expected MDE203 (cycle), got %v", syms.Findings)
	}
}

func TestResolveCollision(t *testing.T) {
	p1 := &moddefv1.ModDefDocument{DocId: "p1", Version: "1",
		Enums: []*moddefv1.EnumType{{TypeId: "status"}}}
	p2 := &moddefv1.ModDefDocument{DocId: "p2", Version: "1",
		Enums: []*moddefv1.EnumType{{TypeId: "status"}}}
	root := doc(imp("p1", ""), imp("p2", "")) // both unaliased, same id
	loader := memLoader{"p1": p1, "p2": p2}
	syms := Resolve(root, "root", loader)
	if !findingRules(syms)["MDE204"] {
		t.Errorf("expected MDE204 (collision), got %v", syms.Findings)
	}
}

func TestResolveChecksumMismatch(t *testing.T) {
	pkg := &moddefv1.ModDefDocument{DocId: "p", Version: "1"}
	root := doc(&moddefv1.Import{Uri: "p", ChecksumSha256: "deadbeef"})
	loader := memLoader{"p": pkg}
	syms := Resolve(root, "root", loader)
	if !findingRules(syms)["MDE202"] {
		t.Errorf("expected MDE202 (checksum), got %v", syms.Findings)
	}
}
