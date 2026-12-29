# robotfab Workflow Rules

When working on a hardware design managed by `robotfab`:

- **Edit source YAML manifests only:** Modify `components/*.yaml`, `schematic.yaml`, `testbench.yaml`, and `board.yaml`. Never hand-edit generated outputs (`netlist.json`, `bom.csv`, `erc.json`, `deck.cir`, `metrics.json`, `board_layout.json`, `gerbers/`, `fab/`, `review.md`, or `review.html`).
- **Always verify through `robotfab` MCP tools (or the `robotfab` CLI):**
  - Schema check: `validate_schema`
  - Components: `component_inspect`
  - Schematic & ERC: `schematic_compile`, `schematic_erc`, `schematic_render`
  - Simulation (`ngspice`): `sim_netlist`, `sim_run`
  - PCB, Fab & Mechanical: `pcb_layout`, `pcb_drc`, `pcb_export`, `pcb_mech`
  - Full review bundle: `project_build`
- **Close the loop before handing back:** After modifying any manifest, re-run the affected verification tool(s) and confirm ERC, simulation checks, and DRC (`DRC001`–`DRC012`) pass (or clearly report the exact remaining diagnostics and margins).
- **Follow design readability & DFM defaults:**
  - Group schematics into functional `zones` with local intra-zone wires vs. named cross-zone net labels, and leave no ambiguous pin termination (every pin connects, has a label/flag, or shows an `X` no-connect marker).
  - Minimize PCB vias, respect `assembly_preference` (`smd`/`tht`/`mixed`), keep the default `GND` copper pour, isolate high-voltage (`100+V`) copper/pours with silkscreen barriers, keep M3 corner mounting holes unless instructed otherwise, and set `design_date` for reproducible silkscreen marking.
- **Pause at human review gates:** Share the path to the generated `review.html` / `review.md` (and `mech/enclosure_guide.md` when enclosure STLs are generated) along with a concise summary of key ERC, simulation margin, and DRC/routing metrics so the human engineer can approve or request refinements.
