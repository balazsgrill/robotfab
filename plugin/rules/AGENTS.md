# robotfab Workflow Rules

When working on a hardware design managed by `robotfab`:

- **Edit source YAML manifests only:** Modify `components/*.yaml`, `schematic.yaml`, `testbench.yaml`, and `board.yaml`. Never hand-edit generated outputs (`netlist.json`, `bom.csv`, `erc.json`, `deck.cir`, `metrics.json`, `board_layout.json`, `gerbers/`, `fab/`, `review.md`, or `review.html`).
- **Always verify through `robotfab` MCP tools (or the `robotfab` CLI):**
  - Schema check: `validate_schema`
  - Components: `component_inspect`
  - Schematic & ERC: `schematic_compile`, `schematic_erc`, `schematic_render`
  - Simulation (`ngspice`): `sim_netlist`, `sim_run`
  - PCB & Fab: `pcb_layout`, `pcb_drc`, `pcb_export`
  - Full review bundle: `project_build`
- **Close the loop before handing back:** After modifying any manifest, re-run the affected verification tool(s) and confirm ERC, simulation checks, and DRC pass (or clearly report the exact remaining diagnostics and margins).
- **Pause at human review gates:** Share the path to the generated `review.html` / `review.md` along with a concise summary of key ERC, simulation margin, and DRC/routing metrics so the human engineer can approve or request refinements.
