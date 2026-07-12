// SPDX-License-Identifier: Apache-2.0

// Command moddef-jsonschema derives schema/moddef.schema.json from a Protobuf
// FileDescriptorSet (produced by `buf build -o <set>`).
//
//	buf build -o build/descriptor.binpb
//	go run ./cmd/moddef-jsonschema -in build/descriptor.binpb -out ../schema/moddef.schema.json
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/ModDefOrg/moddef/go/gen/jsonschema"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func main() {
	in := flag.String("in", "", "path to a Protobuf FileDescriptorSet (binpb)")
	out := flag.String("out", "", "output path for the JSON Schema (default: stdout)")
	flag.Parse()

	if *in == "" {
		fail("missing -in <descriptorset.binpb>")
	}

	raw, err := os.ReadFile(*in)
	if err != nil {
		fail("read descriptor set: %v", err)
	}
	fds := &descriptorpb.FileDescriptorSet{}
	if err := proto.Unmarshal(raw, fds); err != nil {
		fail("unmarshal descriptor set: %v", err)
	}

	schema, err := jsonschema.Generate(fds)
	if err != nil {
		fail("generate schema: %v", err)
	}
	schema = append(schema, '\n')

	if *out == "" || *out == "-" {
		os.Stdout.Write(schema)
		return
	}
	if err := os.WriteFile(*out, schema, 0o644); err != nil {
		fail("write %s: %v", *out, err)
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d bytes)\n", *out, len(schema))
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "moddef-jsonschema: "+format+"\n", a...)
	os.Exit(1)
}
