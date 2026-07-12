// SPDX-License-Identifier: Apache-2.0

package pyclient

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

func sampleDoc() *moddefv1.ModDefDocument {
	return &moddefv1.ModDefDocument{
		DocId: "example.meter",
		Enums: []*moddefv1.EnumType{{TypeId: "device_status", Values: []*moddefv1.EnumValue{
			{Value: 0, Name: "OK"}, {Value: 2, Name: "FAULT"},
		}}},
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "m",
			Blocks: []*moddefv1.RegisterBlock{{
				Points: []*moddefv1.Point{{
					PointId: "frequency", Name: "Grid Frequency", Unit: "Hz",
					StorageType: moddefv1.StorageType_U16,
					Access:      moddefv1.AccessMode_READ_ONLY,
					Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_INPUT_REGISTER, Offset: 70, LengthWords: 1},
					Measurand:   &moddefv1.MeasurandRef{BaseQuantity: "frequency"},
				}},
			}},
		}},
	}
}

func TestGeneratePythonContent(t *testing.T) {
	src, err := Generate(sampleDoc(), "meterclient")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for _, want := range []string{
		"from enum import IntEnum",
		"class DeviceStatus(IntEnum):",
		"OK = 0",
		"FAULT = 2",
		"POINTS = {",
		`"frequency":`,
		`"base_quantity": "frequency"`,
		`"space": "INPUT_REGISTER"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("generated python missing %q", want)
		}
	}
}

func TestGeneratedPythonCompiles(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	src, err := Generate(sampleDoc(), "meterclient")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "meterclient.py")
	if err := os.WriteFile(f, src, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(py, "-m", "py_compile", f).CombinedOutput()
	if err != nil {
		t.Fatalf("py_compile failed: %v\n%s", err, out)
	}
}
