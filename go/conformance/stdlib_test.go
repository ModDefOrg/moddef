// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"math/big"
	"path/filepath"
	"testing"

	"github.com/ModDefOrg/moddef/go/codec"
	"github.com/ModDefOrg/moddef/go/core"
	"github.com/ModDefOrg/moddef/go/linter"
	"github.com/ModDefOrg/moddef/go/resolve"
)

// Every shipped stdlib package must lint without errors.
func TestStdlibLintsClean(t *testing.T) {
	root := stdlibDir(t)
	for _, p := range []string{"core", "measurands", "ocpp-aliases", "sunspec"} {
		t.Run(p, func(t *testing.T) {
			doc, _, err := core.Load(filepath.Join(root, p, "1.0.0", p+".moddef.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if res := linter.Lint(doc, nil); res.HasErrors() {
				for _, f := range res.Findings {
					t.Logf("  %s", f)
				}
				t.Errorf("stdlib package %q has lint errors", p)
			}
		})
	}
}

func stdlibDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.Abs(filepath.Join("..", "..", "stdlib"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The SunSpec package's measurands dependency resolves against the repo stdlib
// root, with no resolution findings.
func TestStdlibSunSpecResolves(t *testing.T) {
	root := stdlibDir(t)
	path := filepath.Join(root, "sunspec", "1.0.0", "sunspec.moddef.yaml")
	doc, _, err := core.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// sunspec.moddef.yaml itself has no imports; its package manifest declares
	// the measurands dependency, which must resolve from the stdlib root.
	syms := resolve.Resolve(doc, path, &resolve.FSLoader{PackageRoots: []string{root}})
	if len(syms.Findings) != 0 {
		t.Fatalf("unexpected resolution findings: %v", syms.Findings)
	}

	loader := &resolve.FSLoader{PackageRoots: []string{root}}
	measDoc, _, err := loader.Load("moddef:stdlib:measurands:1.0.0", path)
	if err != nil {
		t.Fatalf("measurands package did not resolve from stdlib root: %v", err)
	}
	if len(measDoc.GetMeasurands()) == 0 {
		t.Error("resolved measurands package is empty")
	}
}

// The linter's hardcoded base-quantity mirror must match the stdlib measurands
// package, so the two cannot drift apart.
func TestStdlibCatalogMatchesLinterMirror(t *testing.T) {
	path := filepath.Join(stdlibDir(t), "measurands", "1.0.0", "measurands.moddef.yaml")
	doc, _, err := core.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	stdlibSet := map[string]bool{}
	for _, m := range doc.GetMeasurands() {
		if bq := m.GetBaseQuantity(); bq != "" {
			stdlibSet[bq] = true
		}
	}
	mirror := linter.KnownBaseQuantities()
	for bq := range stdlibSet {
		if !mirror[bq] {
			t.Errorf("stdlib base_quantity %q missing from linter mirror", bq)
		}
	}
	for bq := range mirror {
		if !stdlibSet[bq] {
			t.Errorf("linter mirror base_quantity %q missing from stdlib measurands", bq)
		}
	}
}

// End-to-end: decode the SunSpec inverter block, resolving each scale_ref
// against its scale-factor register (value = raw * 10^sf).
func TestStdlibSunSpecDecode(t *testing.T) {
	path := filepath.Join(stdlibDir(t), "sunspec", "1.0.0", "sunspec.moddef.yaml")
	doc, _, err := core.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pts := codec.AllPoints(doc.GetDevices()[0])

	regs := map[string][]uint16{
		"ac_power_sf":  {0xFFFF}, // -1
		"ac_power":     {2301},   // 2301 * 10^-1 = 230.1
		"frequency_sf": {0xFFFE}, // -2
		"frequency":    {5999},   // 5999 * 10^-2 = 59.99
	}
	out, err := codec.DecodeAll(pts, regs)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := out["ac_power"].(*big.Rat); !ok || r.Cmp(big.NewRat(2301, 10)) != 0 {
		t.Errorf("ac_power = %v, want 230.1", out["ac_power"])
	}
	if r, ok := out["frequency"].(*big.Rat); !ok || r.Cmp(big.NewRat(5999, 100)) != 0 {
		t.Errorf("frequency = %v, want 59.99", out["frequency"])
	}
}
