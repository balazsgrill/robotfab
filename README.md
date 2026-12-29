# robotfab

An AI-first, text-based Electronic Design Automation (EDA) platform for **AI-orchestrated, human-validated** hardware engineering workflows.

Every design stage (`Component`, `Schematic`, `Testbench`, `Board`) is stored as a versioned, Git-diffable YAML manifest validated against embedded JSON Schemas (`robotfab/v0.1`). A single deterministic Go binary serves as both a standalone CLI and a stdio MCP server, paired with portable Agent Skills and reproducible visual review bundles.

## Prerequisites

- **Go 1.22+** (to build and install the `robotfab` binary)
- **ngspice** (for SPICE circuit verification)
  - Debian / Ubuntu: `sudo apt install ngspice`
  - macOS: `brew install ngspice`

## Install the Binary

Install `robotfab` into a directory on your `PATH` (for example `~/.local/bin`):

```bash
mkdir -p ~/.local/bin
go build -o ~/.local/bin/robotfab ./cmd/robotfab
robotfab version
```

If `robotfab: command not found`, add `~/.local/bin` to your shell `PATH`:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

## Setup with Antigravity CLI (`agy`)

### Option 1: Install the `robotfab` Plugin (Recommended)

The bundled plugin under [`plugin/`](plugin/) configures the `robotfab` MCP server, always-on workflow rules, and all 4 stage skills in one step:

```bash
agy plugin install ./plugin
agy plugin list
```

### Option 2: Register the MCP Server Only

If you only want the MCP tools without the bundled rules and skills:

```bash
agy mcp add robotfab robotfab mcp
agy mcp list
```

### Verify and Start Collaborating

Launch `agy` in the repository root or inside a design directory such as `examples/ldo-3v3`:

```bash
cd examples/ldo-3v3
agy
```

Inside `agy`, run `/mcp` to confirm the `robotfab` server is connected with all 12 tools. Then ask the agent to inspect or refine the design in plain language, for example:

- *"Inspect `examples/ldo-3v3` and summarize the schematic, simulation margins, and PCB layout."*
- *"Move `U1` closer to `J1`, widen the `power` net class trace to `0.8mm` in `examples/ldo-3v3/board.yaml`, re-run DRC, and rebuild `build/ldo-3v3`."*
- *"Resize the PCB outline to `40x30mm`, relocate the mounting hole keepout to the top-right corner, and regenerate the review bundle and Gerbers."*

Open `build/ldo-3v3/review.html` (or `review.md`) after each iteration to inspect the updated schematic, SPICE waveforms, PCB layers, and diagnostics.

## Setup with Other MCP Clients

For Claude Code, Cursor, or any other stdio MCP host, register `robotfab mcp`:

```json
{
  "mcpServers": {
    "robotfab": {
      "command": "robotfab",
      "args": ["mcp"]
    }
  }
}
```

Portable domain playbooks (Agent Skills) live in [`plugin/skills/`](plugin/skills/):

- [`plugin/skills/robotfab-component-ingestion/SKILL.md`](plugin/skills/robotfab-component-ingestion/SKILL.md)
- [`plugin/skills/robotfab-schematic-design/SKILL.md`](plugin/skills/robotfab-schematic-design/SKILL.md)
- [`plugin/skills/robotfab-circuit-verification/SKILL.md`](plugin/skills/robotfab-circuit-verification/SKILL.md)
- [`plugin/skills/robotfab-pcb-layout/SKILL.md`](plugin/skills/robotfab-pcb-layout/SKILL.md)

## Standalone CLI Quickstart

Run the full end-to-end pipeline on the included 5V-to-3.3V regulator example:

```bash
robotfab build examples/ldo-3v3/schematic.yaml \
  --testbench examples/ldo-3v3/testbench.yaml \
  --board examples/ldo-3v3/board.yaml \
  --out-dir build/ldo-3v3
```

Generated artifacts in `build/ldo-3v3/`:

- `review.html` — self-contained HTML5 review dashboard with inline SVGs
- `review.md` — Git-friendly Markdown review report
- `schematic.svg` & `pinouts/*.svg` — auto-laid-out schematic and component pinout diagrams
- `netlist.json`, `bom.csv`, `erc.json` — canonical netlist, BOM, and structured diagnostics
- `deck.cir`, `metrics.json`, `waveforms/*.svg` — self-contained `ngspice` deck, assertion margins, and plots
- `pcb/` — `board_layout.json`, `drc.json`, Specctra `.dsn`, and composite/`F.Cu`/`B.Cu` PCB SVGs
- `gerbers/` — RS-274X copper, solder mask, silkscreen, and outline Gerbers plus Excellon `.drl` drill file
- `fab/` — JLCPCB-compatible `cpl.csv`, `bom.csv`, and `checklist.md`
- `mech/` — 3D ASCII STL meshes (`board`, `mounting-screws`, `components`, `openings`, `assembly`), `dimensions.json`, `enclosure_guide.md`, and `mechanical_drawing.svg`

All outputs are bit-for-bit reproducible across runs.

## CLI Reference

| Command | Description |
| --- | --- |
| `robotfab version` | Print tool and API version envelope |
| `robotfab validate <file> [--kind auto\|component\|schematic\|board\|testbench]` | Validate YAML manifest against embedded v0.1 JSON Schema |
| `robotfab component inspect <file> [--out-svg <path>]` | Run schema + pin/footprint/rating/SPICE checks and optional pinout SVG |
| `robotfab schematic compile <file> [--lib <dir>]... [--out <netlist.json>] [--out-bom <bom.csv>]` | Compile schematic YAML into canonical netlist and BOM |
| `robotfab schematic erc <file> [--lib <dir>]...` | Run deterministic ERC rules (`ERC001`–`ERC012`) |
| `robotfab schematic render <file> [--lib <dir>]... --out <schematic.svg>` | Render auto-laid-out schematic SVG |
| `robotfab sim netlist <testbench.yaml> [--out <deck.cir>]` | Generate a self-contained deterministic `ngspice` deck |
| `robotfab sim run <testbench.yaml> [--out-dir <dir>] [--ngspice <bin>]` | Run headless `ngspice`, evaluate assertion margins, and plot waveform SVGs |
| `robotfab pcb layout <board.yaml> [--out-dir <dir>] [--ses <file.ses>]` | Place, route (or import SES), run DRC, and emit layout JSON/DSN/SVGs |
| `robotfab pcb drc <board.yaml>` | Run deterministic geometric & connectivity DRC (`DRC001`–`DRC012`) |
| `robotfab pcb export <board.yaml> --out-dir <dir> [--ses <file.ses>]` | Export RS-274X Gerbers, Excellon drill, CPL, BOM, checklist, PCB SVGs, and `mech/` STLs |
| `robotfab pcb mech <board.yaml> --out-dir <dir>` | Generate 3D ASCII STL meshes, `dimensions.json`, `enclosure_guide.md`, and `mechanical_drawing.svg` |
| `robotfab build <schematic.yaml> [--lib <dir>]... [--testbench <tb.yaml>] [--board <board.yaml>] --out-dir <dir>` | Generate the unified end-to-end artifact and human review bundle |
| `robotfab mcp` | Start the JSON-RPC 2.0 MCP server over stdio |

Pass `--format text` for concise terminal output; the default is `--format json`.
Exit codes: `0` (ok), `1` (validation/ERC/simulation/DRC errors), `2` (usage or I/O error).

## MCP Tools

`robotfab mcp` exposes 12 tools over stdio:

- `validate_schema`
- `component_inspect`
- `schematic_compile`
- `schematic_erc`
- `schematic_render`
- `sim_netlist`
- `sim_run`
- `pcb_layout`
- `pcb_drc`
- `pcb_export`
- `pcb_mech`
- `project_build`

## License

MIT — see [LICENSE](LICENSE).
