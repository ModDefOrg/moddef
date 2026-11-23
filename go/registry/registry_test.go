// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"os"
	"path/filepath"
	"testing"
)

const sample = `version: 1
devices:
- vendor: Zeta
  model: Z1
  category: solar-inverter
  doc_id: zeta.z1
  profile: solar-inverter/zeta-z1/zeta-z1.moddef.yaml
  transports: [MODBUS_TCP]
  points: 12
  status: vendor-confirmed
- vendor: Alpha
  model: A2
  category: energy-meter
  doc_id: alpha.a2
  profile: energy-meter/alpha-a2/alpha-a2.moddef.yaml
  transports: [MODBUS_RTU, MODBUS_TCP]
  points: 40
  status: hardware-verified
- vendor: Beta
  model: Grid
  category: switchgear
  doc_id: beta.grid
  profile: switchgear/beta-grid/beta-grid.moddef.yaml
  transports: [MODBUS_RTU]
`

func TestLoadSortAndLabels(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries", len(entries))
	}
	if want := filepath.Join(dir, "solar-inverter/zeta-z1/zeta-z1.moddef.yaml"); entries[0].Profile != want {
		t.Errorf("profile = %s, want %s", entries[0].Profile, want)
	}
	if entries[0].RTUCapable() || !entries[1].RTUCapable() {
		t.Errorf("RTUCapable wrong: %v %v", entries[0].RTUCapable(), entries[1].RTUCapable())
	}

	Sort(entries)
	got := []string{entries[0].DocID, entries[1].DocID, entries[2].DocID}
	want := []string{"alpha.a2", "zeta.z1", "beta.grid"} // Energy meters, Solar inverters, Switchgear
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sorted = %v, want %v", got, want)
		}
	}
	if CategoryLabel("switchgear") != "Switchgear" || CategoryLabel("ev-charger") != "EV chargers" {
		t.Errorf("labels: %q %q", CategoryLabel("switchgear"), CategoryLabel("ev-charger"))
	}

	// Load also accepts the index file path directly.
	if _, err := Load(filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRealRegistryIfPresent(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "devices")
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Skip("sibling devices registry not checked out")
	}
	entries, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, err := os.Stat(e.Profile); err != nil {
			t.Errorf("%s: profile %s: %v", e.DocID, e.Profile, err)
		}
	}
}
