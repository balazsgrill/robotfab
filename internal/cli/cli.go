package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// Run dispatches CLI arguments, writing JSON or text output to stdout and
// returning process exit code: 0 (ok), 1 (domain error), 2 (usage/IO error).
func Run(args []string, stdout, stderr io.Writer, runMCP func() error) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "version", "--version", "-v":
		env := diag.Envelope{
			OK:          true,
			Command:     "version",
			Version:     model.Version,
			Diagnostics: []diag.Diagnostic{},
			Data:        map[string]any{"apiVersion": model.APIVersion},
		}
		writeOutput(stdout, env, "json")
		return 0

	case "help", "--help", "-h":
		printUsage(stdout)
		return 0

	case "mcp":
		if runMCP == nil {
			fmt.Fprintln(stderr, "error: MCP server handler not configured")
			return 2
		}
		if err := runMCP(); err != nil {
			fmt.Fprintf(stderr, "error: mcp server failed: %v\n", err)
			return 2
		}
		return 0

	case "validate":
		return runValidate(args[1:], stdout, stderr)

	case "component":
		if len(args) < 2 || args[1] != "inspect" {
			fmt.Fprintln(stderr, "usage: robotfab component inspect <file> [--out-svg <path>] [--format json|text]")
			return 2
		}
		return runComponentInspect(args[2:], stdout, stderr)

	case "schematic":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: robotfab schematic <compile|erc|render> <file> [flags]")
			return 2
		}
		switch args[1] {
		case "compile":
			return runSchematicCompile(args[2:], stdout, stderr)
		case "erc":
			return runSchematicERC(args[2:], stdout, stderr)
		case "render":
			return runSchematicRender(args[2:], stdout, stderr)
		default:
			fmt.Fprintf(stderr, "unknown schematic subcommand %q\n", args[1])
			return 2
		}

	case "sim":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: robotfab sim <netlist|run> <testbench.yaml> [flags]")
			return 2
		}
		switch args[1] {
		case "netlist":
			return runSimNetlist(args[2:], stdout, stderr)
		case "run":
			return runSimRun(args[2:], stdout, stderr)
		default:
			fmt.Fprintf(stderr, "unknown sim subcommand %q\n", args[1])
			return 2
		}

	case "pcb":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: robotfab pcb <layout|drc|export|mech> <board.yaml> [flags]")
			return 2
		}
		switch args[1] {
		case "layout":
			return runPCBLayout(args[2:], stdout, stderr)
		case "drc":
			return runPCBDRC(args[2:], stdout, stderr)
		case "export":
			return runPCBExport(args[2:], stdout, stderr)
		case "mech":
			return runPCBMech(args[2:], stdout, stderr)
		default:
			fmt.Fprintf(stderr, "unknown pcb subcommand %q\n", args[1])
			return 2
		}

	case "build":
		return runBuild(args[1:], stdout, stderr)

	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "auto", "expected kind: auto|component|schematic|board")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab validate <file> [--kind auto|component|schematic|board] [--format json|text]")
		return 2
	}
	env, err := Validate(pos[0], *kind)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runComponentInspect(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("component inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outSVG := fs.String("out-svg", "", "output path for pinout SVG diagram")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab component inspect <file> [--out-svg <path>] [--format json|text]")
		return 2
	}
	env, err := ComponentInspect(pos[0], *outSVG)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runSchematicCompile(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("schematic compile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var libs stringSlice
	fs.Var(&libs, "lib", "additional component library directory (repeatable)")
	out := fs.String("out", "", "output path for compiled netlist JSON")
	outBOM := fs.String("out-bom", "", "output path for preliminary BOM CSV")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab schematic compile <file> [--lib <dir>]... [--out <netlist.json>] [--out-bom <bom.csv>] [--format json|text]")
		return 2
	}
	env, err := SchematicCompile(pos[0], libs, *out, *outBOM)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runSchematicERC(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("schematic erc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var libs stringSlice
	fs.Var(&libs, "lib", "additional component library directory (repeatable)")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab schematic erc <file> [--lib <dir>]... [--format json|text]")
		return 2
	}
	env, err := SchematicERC(pos[0], libs)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runSchematicRender(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("schematic render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var libs stringSlice
	fs.Var(&libs, "lib", "additional component library directory (repeatable)")
	out := fs.String("out", "", "output path for schematic SVG")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 || *out == "" {
		fmt.Fprintln(stderr, "usage: robotfab schematic render <file> [--lib <dir>]... --out <schematic.svg> [--format json|text]")
		return 2
	}
	env, err := SchematicRender(pos[0], libs, *out)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runSimNetlist(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("sim netlist", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "output path for generated SPICE deck (.cir)")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab sim netlist <testbench.yaml> [--out <deck.cir>] [--format json|text]")
		return 2
	}
	env, err := SimNetlist(pos[0], *out)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runSimRun(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("sim run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out-dir", "", "output directory for deck.cir, metrics.json, and waveforms/*.svg")
	ngspice := fs.String("ngspice", "ngspice", "path or name of ngspice executable")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab sim run <testbench.yaml> [--out-dir <dir>] [--ngspice <bin>] [--format json|text]")
		return 2
	}
	env, err := SimRun(pos[0], *outDir, *ngspice)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runPCBLayout(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("pcb layout", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out-dir", "", "output directory for layout JSON, DSN, DRC, and PCB SVGs")
	ses := fs.String("ses", "", "optional Specctra .ses routing session to import")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab pcb layout <board.yaml> [--out-dir <dir>] [--ses <file.ses>] [--format json|text]")
		return 2
	}
	env, err := PCBLayout(pos[0], *outDir, *ses)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runPCBDRC(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("pcb drc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: robotfab pcb drc <board.yaml> [--format json|text]")
		return 2
	}
	env, err := PCBDRC(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runPCBExport(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("pcb export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out-dir", "", "output directory for Gerbers, Excellon drill, CPL, BOM, checklist, and PCB SVGs")
	ses := fs.String("ses", "", "optional Specctra .ses routing session to import")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 || *outDir == "" {
		fmt.Fprintln(stderr, "usage: robotfab pcb export <board.yaml> --out-dir <dir> [--ses <file.ses>] [--format json|text]")
		return 2
	}
	env, err := PCBExport(pos[0], *outDir, *ses)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runPCBMech(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("pcb mech", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out-dir", "", "output directory for 3D STLs, dimensions.json, enclosure_guide.md, and mechanical_drawing.svg")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 || *outDir == "" {
		fmt.Fprintln(stderr, "usage: robotfab pcb mech <board.yaml> --out-dir <dir> [--format json|text]")
		return 2
	}
	env, err := PCBMech(pos[0], *outDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

func runBuild(args []string, stdout, stderr io.Writer) int {
	pos, rest := splitPositional(args)
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var libs stringSlice
	fs.Var(&libs, "lib", "additional component library directory (repeatable)")
	outDir := fs.String("out-dir", "", "output directory for build artifacts and review bundle")
	tbPath := fs.String("testbench", "", "optional Testbench YAML to run SPICE verification and include plots")
	ngspice := fs.String("ngspice", "ngspice", "path or name of ngspice executable")
	boardPath := fs.String("board", "", "optional Board YAML to run PCB placement, routing, DRC, and fab export")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	pos = append(pos, fs.Args()...)
	if len(pos) != 1 || *outDir == "" {
		fmt.Fprintln(stderr, "usage: robotfab build <schematic.yaml> [--lib <dir>]... [--testbench <tb.yaml>] [--board <board.yaml>] --out-dir <dir> [--format json|text]")
		return 2
	}
	env, err := ProjectBuildWithOptions(pos[0], libs, *outDir, *tbPath, *ngspice, *boardPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	writeOutput(stdout, env, *format)
	if env.OK {
		return 0
	}
	return 1
}

// splitPositional separates leading positional arguments from flags so users
// can write `robotfab build schematic.yaml --out-dir build` naturally with stdlib flag.
func splitPositional(args []string) (pos, flags []string) {
	i := 0
	for i < len(args) && !strings.HasPrefix(args[i], "-") {
		pos = append(pos, args[i])
		i++
	}
	return pos, args[i:]
}

func writeOutput(w io.Writer, env diag.Envelope, format string) {
	if strings.EqualFold(format, "text") {
		status := "OK"
		if !env.OK {
			status = "FAILED"
		}
		fmt.Fprintf(w, "[%s] %s (robotfab v%s)\n", status, env.Command, env.Version)
		for _, d := range env.Diagnostics {
			fmt.Fprintf(w, "  %-7s %-9s %s\n", d.Severity, d.Code, d.Message)
		}
		for _, a := range env.Artifacts {
			fmt.Fprintf(w, "  artifact %-14s %s\n", a.Kind, a.Path)
		}
		return
	}
	b, _ := json.MarshalIndent(env, "", "  ")
	_, _ = fmt.Fprintf(w, "%s\n", b)
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `robotfab — AI-first, text-based EDA CLI & MCP server

Usage:
  robotfab version
  robotfab validate <file> [--kind auto|component|schematic|board|testbench] [--format json|text]
  robotfab component inspect <file> [--out-svg <path>] [--format json|text]
  robotfab schematic compile <file> [--lib <dir>]... [--out <netlist.json>] [--out-bom <bom.csv>] [--format json|text]
  robotfab schematic erc <file> [--lib <dir>]... [--format json|text]
  robotfab schematic render <file> [--lib <dir>]... --out <schematic.svg> [--format json|text]
  robotfab sim netlist <testbench.yaml> [--out <deck.cir>] [--format json|text]
  robotfab sim run <testbench.yaml> [--out-dir <dir>] [--ngspice <bin>] [--format json|text]
  robotfab pcb layout <board.yaml> [--out-dir <dir>] [--ses <file.ses>] [--format json|text]
  robotfab pcb drc <board.yaml> [--format json|text]
  robotfab pcb export <board.yaml> --out-dir <dir> [--ses <file.ses>] [--format json|text]
  robotfab pcb mech <board.yaml> --out-dir <dir> [--format json|text]
  robotfab build <schematic.yaml> [--lib <dir>]... [--testbench <tb.yaml>] [--board <board.yaml>] --out-dir <dir> [--format json|text]
  robotfab mcp
`)
}
