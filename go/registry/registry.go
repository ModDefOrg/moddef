// SPDX-License-Identifier: Apache-2.0

// Package registry reads a device registry index (registry.yaml, as published
// by the ModDef device registry) listing curated profiles with their category,
// transports and point counts.
package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// FileName is the index file at the root of a registry directory.
const FileName = "registry.yaml"

// Entry is one device listed in the registry.
type Entry struct {
	Vendor     string   `yaml:"vendor"`
	Model      string   `yaml:"model"`
	Category   string   `yaml:"category"`
	DocID      string   `yaml:"doc_id"`
	Profile    string   `yaml:"profile"` // absolute after Load
	Transports []string `yaml:"transports"`
	Points     int      `yaml:"points"`
	Status     string   `yaml:"status"`
	Source     string   `yaml:"source"`
	SourceURL  string   `yaml:"source_url"`
	Measurands []string `yaml:"measurands"`
}

// RTUCapable reports whether the device lists Modbus RTU among its transports.
func (e Entry) RTUCapable() bool { return slices.Contains(e.Transports, "MODBUS_RTU") }

type index struct {
	Version int     `yaml:"version"`
	Devices []Entry `yaml:"devices"`
}

// Load reads dir/registry.yaml (or the file itself when dir names a file) and
// resolves each entry's profile path against the registry directory.
func Load(dir string) ([]Entry, error) {
	path := dir
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		path = filepath.Join(dir, FileName)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var idx index
	if err := yaml.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	base := filepath.Dir(path)
	for i := range idx.Devices {
		if p := idx.Devices[i].Profile; p != "" && !filepath.IsAbs(p) {
			idx.Devices[i].Profile = filepath.Join(base, p)
		}
	}
	return idx.Devices, nil
}

// categoryLabels mirrors the moddef.org device browser.
var categoryLabels = map[string]string{
	"solar-inverter":  "Solar inverters",
	"energy-meter":    "Energy meters",
	"battery-storage": "Battery storage",
	"ev-charger":      "EV chargers",
	"hvac":            "HVAC",
}

// CategoryLabel is the display label for a category slug.
func CategoryLabel(slug string) string {
	if l, ok := categoryLabels[slug]; ok {
		return l
	}
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// Sort orders entries like the moddef.org browser: categories A→Z by label,
// then doc id (vendor-then-model) within a category.
func Sort(entries []Entry) {
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if c := strings.Compare(CategoryLabel(a.Category), CategoryLabel(b.Category)); c != 0 {
			return c
		}
		return strings.Compare(a.DocID, b.DocID)
	})
}
