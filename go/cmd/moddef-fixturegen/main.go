// SPDX-License-Identifier: Apache-2.0

// Command moddef-fixturegen builds the binary leg of a golden fixture triple.
//
// It reads a canonical .moddef.json, parses it into the moddef.v1 message via
// protojson (ModDef's JSON convention — snake_case keys, bare enum names,
// tagged oneof — is valid proto3 JSON), then writes a deterministic .moddef
// binary. It self-checks the round-trip: json -> proto -> binary -> proto must
// be proto.Equal, guaranteeing the JSON<->binary legs of §4.4 are lossless.
//
//	go run ./cmd/moddef-fixturegen -json doc.moddef.json -out doc.moddef
package main

import (
	"flag"
	"fmt"
	"os"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func main() {
	in := flag.String("json", "", "canonical .moddef.json input")
	out := flag.String("out", "", "output .moddef binary")
	flag.Parse()
	if *in == "" || *out == "" {
		fail("usage: -json <in.moddef.json> -out <out.moddef>")
	}

	raw, err := os.ReadFile(*in)
	if err != nil {
		fail("read %s: %v", *in, err)
	}

	doc := &moddefv1.ModDefDocument{}
	if err := (protojson.UnmarshalOptions{}).Unmarshal(raw, doc); err != nil {
		fail("parse %s as moddef.v1.ModDefDocument: %v", *in, err)
	}

	bin, err := proto.MarshalOptions{Deterministic: true}.Marshal(doc)
	if err != nil {
		fail("marshal binary: %v", err)
	}

	// Round-trip oracle: binary must decode back to an equal message.
	got := &moddefv1.ModDefDocument{}
	if err := proto.Unmarshal(bin, got); err != nil {
		fail("re-decode binary: %v", err)
	}
	if !proto.Equal(doc, got) {
		fail("round-trip mismatch: json -> binary -> proto is not equal")
	}

	if err := os.WriteFile(*out, bin, 0o644); err != nil {
		fail("write %s: %v", *out, err)
	}
	fmt.Fprintf(os.Stderr, "ok  %s -> %s (%d bytes, round-trip verified)\n", *in, *out, len(bin))
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "moddef-fixturegen: "+format+"\n", a...)
	os.Exit(1)
}
