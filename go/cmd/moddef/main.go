// SPDX-License-Identifier: Apache-2.0

// Command moddef is the ModDef CLI. Implemented subcommands (spec §29.1):
// convert, lint, inspect, build, fmt, gen, pack, lock, plus the interactive
// tui live dashboard.
//
// Exit codes (spec §29.2): 0 success, 1 validation error, 2 parse error,
// 5 internal error.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ModDefOrg/moddef/go/core"
	"github.com/ModDefOrg/moddef/go/gen/goclient"
	"github.com/ModDefOrg/moddef/go/gen/pyclient"
	"github.com/ModDefOrg/moddef/go/internal/tui"
	"github.com/ModDefOrg/moddef/go/linter"
	"github.com/ModDefOrg/moddef/go/pkg"
	"github.com/ModDefOrg/moddef/go/registry"
	"github.com/ModDefOrg/moddef/go/resolve"
	"github.com/ModDefOrg/moddef/go/transport/modbus"
)

// packageRoots returns the directories searched for package-URI imports. It is
// configurable via MODDEF_PACKAGE_ROOTS (os path-list separated) so a consumer
// repo (e.g. the device registry) can resolve moddef:stdlib:* against a checked
// out stdlib; it defaults to "stdlib" relative to the working directory.
func packageRoots() []string {
	if v := os.Getenv("MODDEF_PACKAGE_ROOTS"); v != "" {
		return filepath.SplitList(v)
	}
	return []string{"stdlib"}
}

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
		Catalog: s.Catalog, Imports: s.Imports, Findings: findings,
	}
}

const usage = `moddef: ModDef tooling

usage:
  moddef convert <in> <out>     convert between .moddef.yaml/.json/.moddef
  moddef lint <file>            validate a document (rules: spec §30)
  moddef inspect <file>         print a human-readable summary
  moddef build <in> [out]       build .moddef binary (default: <in>.moddef)
  moddef fmt [--check] <file>   rewrite a document in canonical form
  moddef gen --lang go --package <p> --input <f> [--out <file>]
                                generate a typed client/catalog
  moddef pack <dir> [--out <zip>]
                                build a reusable package from a manifest
  moddef lock <file>            write moddef.lock pinning resolved imports
  moddef tui [flags] [file]     live dashboard over Modbus RTU/TCP: watch
                                values, write points, run commands
                                (moddef tui -h for flags)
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
	case "fmt":
		os.Exit(cmdFmt(os.Args[2:]))
	case "gen":
		os.Exit(cmdGen(os.Args[2:]))
	case "pack":
		os.Exit(cmdPack(os.Args[2:]))
	case "lock":
		os.Exit(cmdLock(os.Args[2:]))
	case "tui":
		os.Exit(cmdTUI(os.Args[2:]))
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
	syms := resolve.Resolve(doc, args[0], &resolve.FSLoader{PackageRoots: packageRoots()})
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

func cmdFmt(args []string) int {
	check := false
	if len(args) > 0 && args[0] == "--check" {
		check = true
		args = args[1:]
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: moddef fmt [--check] <file>")
		return 2
	}
	doc, format, err := core.Load(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2
	}
	canonical, err := core.Marshal(doc, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fmt: %v\n", err)
		return 5
	}
	current, _ := os.ReadFile(args[0])
	if string(current) == string(canonical) {
		return 0
	}
	if check {
		fmt.Fprintf(os.Stderr, "%s is not canonically formatted\n", args[0])
		return 1
	}
	if err := os.WriteFile(args[0], canonical, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "fmt: %v\n", err)
		return 5
	}
	fmt.Fprintf(os.Stderr, "formatted %s\n", args[0])
	return 0
}

func cmdGen(args []string) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	lang := fs.String("lang", "go", "target language (go|python)")
	pkg := fs.String("package", "moddefclient", "generated package/module name")
	input := fs.String("input", "", "input .moddef document")
	out := fs.String("out", "", "output file (default: stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *input == "" {
		fmt.Fprintln(os.Stderr, "gen: --input is required")
		return 2
	}
	doc, _, err := core.Load(*input)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2
	}
	var src []byte
	switch *lang {
	case "go":
		src, err = goclient.Generate(doc, *pkg)
	case "python", "py":
		src, err = pyclient.Generate(doc, *pkg)
	default:
		fmt.Fprintf(os.Stderr, "gen: unsupported --lang %q (go|python)\n", *lang)
		return 2
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 4 // §29.2 generation error
	}
	if *out == "" || *out == "-" {
		os.Stdout.Write(src)
		return 0
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 4
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d bytes)\n", *out, len(src))
	return 0
}

func cmdPack(args []string) int {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	out := fs.String("out", "", "output .zip path (default: <dir>/<name>-<version>.zip)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: moddef pack <dir> [--out <zip>]")
		return 2
	}
	dir := fs.Arg(0)
	outPath := *out
	if outPath == "" {
		// Probe the manifest for a default archive name.
		if m, _, err := pkg.Pack(dir, ""); err == nil {
			parts := strings.Split(m.PackageID, ":")
			outPath = filepath.Join(dir, parts[len(parts)-1]+"-"+m.Version+".zip")
		}
	}
	m, integrity, err := pkg.Pack(dir, outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pack: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "packed %s@%s -> %s\n  integrity: %s\n", m.PackageID, m.Version, outPath, integrity)
	return 0
}

func cmdLock(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: moddef lock <file>")
		return 2
	}
	doc, _, err := core.Load(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		return 2
	}
	loader := &resolve.FSLoader{PackageRoots: packageRoots()}
	lock, err := pkg.BuildLock(doc, args[0], loader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lock: %v\n", err)
		return 3 // §29.2 import resolution error
	}
	data, err := lock.Marshal()
	if err != nil {
		fmt.Fprintf(os.Stderr, "lock: %v\n", err)
		return 5
	}
	outPath := filepath.Join(filepath.Dir(args[0]), pkg.LockName)
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "lock: %v\n", err)
		return 5
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d import(s))\n", outPath, len(lock.Imports))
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

func cmdTUI(args []string) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `usage: moddef tui [flags] [file]

Interactive live dashboard. Pick a profile (a .moddef file, or from a registry
with --registry), connect over Modbus RTU or TCP, then watch decoded values,
write points and run commands. Writes and commands ask for confirmation.

With a file and --rtu or --tcp it connects straight away.

flags:
`)
		fs.PrintDefaults()
	}
	reg := fs.String("registry", os.Getenv("MODDEF_REGISTRY"), "device registry directory or registry.yaml (default $MODDEF_REGISTRY)")
	device := fs.String("device", "", "device_id to use when the document has several")
	rtu := fs.String("rtu", "", "serial port for Modbus RTU, e.g. /dev/ttyUSB0")
	tcp := fs.String("tcp", "", "host[:port] for Modbus TCP (port defaults to 502)")
	baud := fs.Uint("baud", 9600, "RTU baud rate")
	parity := fs.String("parity", "none", "RTU parity: none|even|odd")
	stop := fs.Uint("stopbits", 1, "RTU stop bits: 1|2")
	unit := fs.Uint("unit", 0, "Modbus unit id (default: profile default_unit_id, else 1)")
	timeout := fs.Duration("timeout", time.Second, "per-request timeout")
	interval := fs.Duration("interval", time.Second, "poll interval (min 250ms)")
	// Accept flags before and after the file argument.
	var files []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		files = append(files, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(files) > 1 {
		fs.Usage()
		return 2
	}
	if *rtu != "" && *tcp != "" {
		fmt.Fprintln(os.Stderr, "tui: use either --rtu or --tcp, not both")
		return 2
	}
	if *unit > 247 {
		fmt.Fprintln(os.Stderr, "tui: --unit must be 0-247")
		return 2
	}

	opts := tui.Options{
		DeviceID: *device,
		Interval: *interval,
		Conn: modbus.Config{
			Port: *rtu, Addr: *tcp, Baud: *baud, Parity: *parity, StopBits: *stop,
			UnitID: uint8(*unit), Timeout: *timeout,
		},
	}
	switch {
	case *rtu != "":
		opts.Conn.Mode = modbus.RTU
	case *tcp != "":
		opts.Conn.Mode = modbus.TCP
	}

	if len(files) == 1 {
		path := files[0]
		doc, _, err := core.Load(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
			return 2
		}
		if len(doc.GetDevices()) == 0 {
			fmt.Fprintf(os.Stderr, "tui: %s has no device profiles\n", path)
			return 1
		}
		if *device != "" {
			found := false
			for _, d := range doc.GetDevices() {
				found = found || d.GetDeviceId() == *device
			}
			if !found {
				fmt.Fprintf(os.Stderr, "tui: device %q not in %s\n", *device, path)
				return 1
			}
		}
		opts.Doc, opts.DocLabel = doc, filepath.Base(path)
		opts.AutoStart = opts.Conn.Mode != ""
	} else {
		if *reg == "" {
			fmt.Fprintln(os.Stderr, "tui: pass a .moddef file, or --registry <dir> (or set MODDEF_REGISTRY)")
			return 2
		}
		entries, err := registry.Load(*reg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tui: registry: %v\n", err)
			return 2
		}
		if len(entries) == 0 {
			fmt.Fprintf(os.Stderr, "tui: registry %s lists no devices\n", *reg)
			return 1
		}
		opts.Registry = entries
	}

	if err := tui.Run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "tui: %v\n", err)
		return 5
	}
	return 0
}
