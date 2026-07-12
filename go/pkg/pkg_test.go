// SPDX-License-Identifier: Apache-2.0

package pkg

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

type memLoader map[string]*moddefv1.ModDefDocument

func (m memLoader) Load(uri, _ string) (*moddefv1.ModDefDocument, string, error) {
	if d, ok := m[uri]; ok {
		return d, uri, nil
	}
	return nil, uri, os.ErrNotExist
}

func writePkg(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	manifest := `package_id: moddef:stdlib:demo
version: 1.0.0
files:
  - demo.moddef.yaml
dependencies: []
checksum_algorithm: sha256
`
	doc := `doc_id: demo
name: Demo
version: 1.0.0
`
	os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644)
	os.WriteFile(filepath.Join(dir, "demo.moddef.yaml"), []byte(doc), 0o644)
	return dir
}

func TestPackDeterministicAndZip(t *testing.T) {
	dir := writePkg(t)
	out := filepath.Join(dir, "demo.zip")

	m, integ1, err := Pack(dir, out)
	if err != nil {
		t.Fatal(err)
	}
	if m.PackageID != "moddef:stdlib:demo" || m.Version != "1.0.0" {
		t.Errorf("manifest = %+v", m)
	}
	if integ1 == "" || integ1[:7] != "sha256:" {
		t.Errorf("bad integrity %q", integ1)
	}

	// Deterministic: re-pack yields the same integrity.
	_, integ2, err := Pack(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if integ1 != integ2 {
		t.Errorf("integrity not deterministic: %s vs %s", integ1, integ2)
	}

	// The archive contains the manifest and the listed file.
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names[ManifestName] || !names["demo.moddef.yaml"] {
		t.Errorf("archive missing entries: %v", names)
	}
}

func TestBuildLock(t *testing.T) {
	dep := &moddefv1.ModDefDocument{DocId: "meas", Version: "1.0.0"}
	root := &moddefv1.ModDefDocument{
		DocId: "root", Version: "1.0.0",
		Imports: []*moddefv1.Import{{Uri: "moddef:stdlib:measurands:1.0.0", Alias: "meas"}},
	}
	loader := memLoader{"moddef:stdlib:measurands:1.0.0": dep}

	lock, err := BuildLock(root, "root.moddef.yaml", loader)
	if err != nil {
		t.Fatal(err)
	}
	if len(lock.Imports) != 1 {
		t.Fatalf("imports = %d, want 1", len(lock.Imports))
	}
	e := lock.Imports[0]
	if e.URI != "moddef:stdlib:measurands:1.0.0" || e.PkgVer != "1.0.0" || e.Integrity[:7] != "sha256:" {
		t.Errorf("entry = %+v", e)
	}

	// Lockfile round-trips through YAML.
	data, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), LockName)
	os.WriteFile(p, data, 0o644)
	back, err := LoadLock(p)
	if err != nil || len(back.Imports) != 1 || back.Imports[0].Integrity != e.Integrity {
		t.Errorf("lock round-trip failed: %+v err=%v", back, err)
	}
}
