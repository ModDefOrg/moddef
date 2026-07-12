// SPDX-License-Identifier: Apache-2.0

// Package pkg builds reusable ModDef packages (spec §19.4 / §29.1.5 pack) and
// reads/writes the dependency lockfile (moddef.lock, ADR-0005). Integrity is
// the sha256 of a document's canonical binary form.
package pkg

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"github.com/ModDefOrg/moddef/go/resolve"
	"gopkg.in/yaml.v3"
)

// ManifestName is the package manifest filename within a package directory.
const ManifestName = "moddef.pkg.yaml"

// LockName is the dependency lockfile name.
const LockName = "moddef.lock"

// Manifest is the package manifest (spec §19.4).
type Manifest struct {
	PackageID         string   `yaml:"package_id"`
	Version           string   `yaml:"version"`
	Files             []string `yaml:"files"`
	Dependencies      []string `yaml:"dependencies"`
	ChecksumAlgorithm string   `yaml:"checksum_algorithm"`
}

// Lockfile pins resolved imports for reproducible builds (ADR-0005).
type Lockfile struct {
	Version int         `yaml:"version"`
	Imports []LockEntry `yaml:"imports"`
}

// LockEntry is one transitive import.
type LockEntry struct {
	URI       string `yaml:"uri"`
	PkgVer    string `yaml:"version,omitempty"`
	Integrity string `yaml:"integrity"`
}

// Integrity returns "sha256:<hex>" over the document's canonical binary.
func Integrity(doc *moddefv1.ModDefDocument) (string, error) {
	b, err := core.Marshal(doc, core.FormatBinary)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Pack reads the manifest in dir, validates its files, writes a deterministic
// .zip archive to outPath, and returns the manifest and the package integrity.
func Pack(dir, outPath string) (*Manifest, string, error) {
	mraw, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return nil, "", fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := yaml.Unmarshal(mraw, &m); err != nil {
		return nil, "", fmt.Errorf("parse manifest: %w", err)
	}
	if m.PackageID == "" || m.Version == "" {
		return nil, "", fmt.Errorf("manifest must set package_id and version")
	}
	if len(m.Files) == 0 {
		return nil, "", fmt.Errorf("manifest lists no files")
	}

	// Hash each file's canonical binary; the package integrity is the sha256
	// of the sorted "<file>\t<hash>" lines (independent of archive layout).
	files := append([]string(nil), m.Files...)
	sort.Strings(files)
	var lines []string
	contents := map[string][]byte{}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, "", fmt.Errorf("read %s: %w", f, err)
		}
		doc, _, err := core.Load(filepath.Join(dir, f))
		if err != nil {
			return nil, "", fmt.Errorf("validate %s: %w", f, err)
		}
		h, err := Integrity(doc)
		if err != nil {
			return nil, "", err
		}
		lines = append(lines, f+"\t"+h)
		contents[f] = raw
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	integrity := "sha256:" + hex.EncodeToString(sum[:])

	if outPath != "" {
		if err := writeZip(outPath, mraw, files, contents); err != nil {
			return nil, "", err
		}
	}
	return &m, integrity, nil
}

func writeZip(outPath string, manifest []byte, files []string, contents map[string][]byte) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	epoch := time.Unix(0, 0).UTC() // deterministic timestamps

	write := func(name string, data []byte) error {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: epoch}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := write(ManifestName, manifest); err != nil {
		return err
	}
	for _, f := range files { // already sorted
		if err := write(f, contents[f]); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

// BuildLock resolves the transitive imports of doc (located at fromPath) and
// returns a deterministic lockfile pinning each by version + integrity.
func BuildLock(doc *moddefv1.ModDefDocument, fromPath string, loader resolve.Loader) (*Lockfile, error) {
	seen := map[string]bool{}
	entries := map[string]LockEntry{}

	var walk func(d *moddefv1.ModDefDocument, from string) error
	walk = func(d *moddefv1.ModDefDocument, from string) error {
		for _, imp := range d.GetImports() {
			uri := imp.GetUri()
			if seen[uri] {
				continue
			}
			seen[uri] = true
			child, key, err := loader.Load(uri, from)
			if err != nil {
				return fmt.Errorf("resolve %q: %w", uri, err)
			}
			integ, err := Integrity(child)
			if err != nil {
				return err
			}
			entries[uri] = LockEntry{URI: uri, PkgVer: versionFromURI(uri), Integrity: integ}
			if err := walk(child, key); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(doc, fromPath); err != nil {
		return nil, err
	}

	lock := &Lockfile{Version: 1}
	for _, e := range entries {
		lock.Imports = append(lock.Imports, e)
	}
	sort.Slice(lock.Imports, func(i, j int) bool { return lock.Imports[i].URI < lock.Imports[j].URI })
	return lock, nil
}

// Marshal renders the lockfile as deterministic YAML.
func (l *Lockfile) Marshal() ([]byte, error) {
	header := []byte("# Generated by `moddef lock` — do not edit by hand.\n")
	body, err := yaml.Marshal(l)
	if err != nil {
		return nil, err
	}
	return append(header, body...), nil
}

// LoadLock reads a lockfile.
func LoadLock(path string) (*Lockfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l Lockfile
	if err := yaml.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func versionFromURI(uri string) string {
	if !resolve.IsPackageURI(uri) {
		return ""
	}
	parts := strings.Split(uri, ":")
	return parts[len(parts)-1]
}
