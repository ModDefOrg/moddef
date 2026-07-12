// SPDX-License-Identifier: Apache-2.0

// Package conformance runs the language-agnostic fixture contract
// (fixtures/manifest.yaml) against the Go implementation: golden round-trips +
// clean lint, and invalid fixtures failing exactly as declared.
package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ModDefOrg/moddef/go/core"
	"github.com/ModDefOrg/moddef/go/linter"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"
)

type manifest struct {
	Golden []struct {
		Name  string `yaml:"name"`
		Files struct {
			JSON   string `yaml:"json"`
			YAML   string `yaml:"yaml"`
			Binary string `yaml:"binary"`
		} `yaml:"files"`
	} `yaml:"golden"`
	Invalid []struct {
		Rule        string `yaml:"rule"`
		File        string `yaml:"file"`
		Severity    string `yaml:"severity"`
		ExitCode    int    `yaml:"exit_code"`
		SchemaValid bool   `yaml:"schema_valid"`
		Description string `yaml:"description"`
	} `yaml:"invalid"`
}

func fixturesDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func loadManifest(t *testing.T) (manifest, string) {
	t.Helper()
	root := fixturesDir(t)
	data, err := os.ReadFile(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	return m, root
}

func TestGoldenRoundTrip(t *testing.T) {
	m, root := loadManifest(t)
	if len(m.Golden) == 0 {
		t.Fatal("no golden fixtures in manifest")
	}
	for _, g := range m.Golden {
		t.Run(g.Name, func(t *testing.T) {
			yamlDoc, _, err := core.Load(filepath.Join(root, g.Files.YAML))
			if err != nil {
				t.Fatalf("load yaml: %v", err)
			}
			jsonDoc, _, err := core.Load(filepath.Join(root, g.Files.JSON))
			if err != nil {
				t.Fatalf("load json: %v", err)
			}
			binDoc, _, err := core.Load(filepath.Join(root, g.Files.Binary))
			if err != nil {
				t.Fatalf("load binary: %v", err)
			}
			// §4.4 all three encodings are information-equivalent.
			if !proto.Equal(yamlDoc, jsonDoc) {
				t.Error("yaml != json")
			}
			if !proto.Equal(jsonDoc, binDoc) {
				t.Error("json != binary")
			}
			// Re-marshal each encoding from the binary form and re-parse: stable.
			for _, f := range []core.Format{core.FormatYAML, core.FormatJSON, core.FormatBinary} {
				b, err := core.Marshal(binDoc, f)
				if err != nil {
					t.Fatalf("marshal %s: %v", f, err)
				}
				back, err := core.Unmarshal(b, f)
				if err != nil {
					t.Fatalf("unmarshal %s: %v", f, err)
				}
				if !proto.Equal(binDoc, back) {
					t.Errorf("round-trip via %s not stable", f)
				}
			}
			// Golden documents must lint without errors.
			if res := linter.Lint(binDoc, nil); res.HasErrors() {
				for _, fnd := range res.Findings {
					t.Logf("  %s", fnd)
				}
				t.Error("golden document has lint errors")
			}
		})
	}
}

func TestInvalidCorpus(t *testing.T) {
	m, root := loadManifest(t)
	if len(m.Invalid) == 0 {
		t.Fatal("no invalid fixtures in manifest")
	}
	for _, inv := range m.Invalid {
		t.Run(inv.Rule, func(t *testing.T) {
			path := filepath.Join(root, inv.File)
			doc, _, err := core.Load(path)

			if !inv.SchemaValid {
				// Parse-layer failures must be rejected at load.
				if err == nil {
					t.Fatalf("expected parse/load to fail for %s, but it succeeded", inv.Rule)
				}
				return
			}

			// schema_valid: must load, then the linter must report the rule.
			if err != nil {
				t.Fatalf("expected %s to load (schema-valid), got: %v", inv.Rule, err)
			}
			res := linter.Lint(doc, nil)
			found := false
			for _, f := range res.Findings {
				if f.Rule == inv.Rule {
					found = true
					if string(f.Severity) != inv.Severity {
						t.Errorf("%s: severity = %s, want %s", inv.Rule, f.Severity, inv.Severity)
					}
				}
			}
			if !found {
				t.Errorf("linter did not report %s; findings: %v", inv.Rule, res.Findings)
			}
		})
	}
}
