// Command moddef is the ModDef CLI. Implemented subcommands (spec §29.1):
// convert, lint, inspect, build. (fmt, pack, gen land in later phases.)
//
// Exit codes (spec §29.2): 0 success, 1 validation error, 2 parse error,
// 5 internal error.
package main

import (
	"fmt"
	"os"

	"github.com/ModDefOrg/moddef/go/core"
	"github.com/ModDefOrg/moddef/go/linter"
	"github.com/ModDefOrg/moddef/go/resolve"
)

// externalFrom adapts resolution output to the linter's External symbol set.
func externalFrom(s *resolve.Symbols) *linter.External {
	findings := make([]linter.Finding, 0, len(s.Findings))
	for _, f := range s.Findings {
		findings = append(findings, linter.Finding{
			Rule: f.Rule, Severity: linter.Severity(f.Severity), Message: f.Message, Path: f.Path,
		})
	}
	return &linter.External{
		EnumIDs: s.EnumIDs, StructIDs: s.StructIDs, MeasurandIDs: s.MeasurandIDs,
		Imports: s.Imports, Findings: findings,
	}
}

const usage = `moddef — ModDef tooling

usage:
  moddef convert <in> <out>     convert between .moddef.yaml/.json/.moddef
  moddef lint <file>            validate a document (rules: spec §30)
  moddef inspect <file>         print a human-readable summary
  moddef build <in> [out]       build .moddef binary (default: <in>.moddef)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "convert":
		os.Exit(cmdConvert(os.Args[2:]))
	case "lint":
		os.Exit(cmdLint(os.Args[2:]))
	case "inspect":
		os.Exit(cmdInspect(os.Args[2:]))
	case "build":
		os.Exit(cmdBuild(os.Args[2:]))
	case "-h", "--help", "help":
		fmt.Print(usage)
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func cmdConvert(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: moddef convert <in> <out>")
		return 2
	}
	if err := core.Convert(args[0], args[1]); err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	return 0
}

func cmdLint(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: moddef lint <file>")
		return 2
	}
	doc, _, err := core.Load(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2 // §29.2 parse error
	}
	syms := resolve.Resolve(doc, args[0], &resolve.FSLoader{PackageRoots: []string{"stdlib"}})
	res := linter.Lint(doc, externalFrom(syms))
	for _, f := range res.Findings {
		fmt.Println(f)
	}
	errs, warns := 0, 0
	for _, f := range res.Findings {
		if f.Severity == linter.Error {
			errs++
		} else {
			warns++
		}
	}
	fmt.Fprintf(os.Stderr, "%d error(s), %d warning(s)\n", errs, warns)
	if errs > 0 {
		return 1 // §29.2 validation error
	}
	return 0
}

func cmdInspect(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: moddef inspect <file>")
		return 2
	}
	doc, format, err := core.Load(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2
	}
	fmt.Printf("doc_id: %s\nname:   %s\nversion: %s\nencoding: %s\n",
		doc.GetDocId(), doc.GetName(), doc.GetVersion(), format)
	fmt.Printf("imports: %d  enums: %d  measurands: %d  devices: %d\n",
		len(doc.GetImports()), len(doc.GetEnums()), len(doc.GetMeasurands()), len(doc.GetDevices()))
	for _, dev := range doc.GetDevices() {
		points := 0
		for _, b := range dev.GetBlocks() {
			points += len(b.GetPoints())
		}
		fmt.Printf("  device %s (%s %s): %d block(s), %d point(s)\n",
			dev.GetDeviceId(), dev.GetVendor(), dev.GetModel(), len(dev.GetBlocks()), points)
	}
	return 0
}

func cmdBuild(args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, "usage: moddef build <in> [out]")
		return 2
	}
	doc, _, err := core.Load(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2
	}
	out := args[0] + ".moddef"
	if len(args) == 2 {
		out = args[1]
	}
	bin, err := core.Marshal(doc, core.FormatBinary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n", err)
		return 5
	}
	if err := os.WriteFile(out, bin, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n", err)
		return 5
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d bytes)\n", out, len(bin))
	return 0
}
