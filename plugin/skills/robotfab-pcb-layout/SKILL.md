---
name: robotfab-pcb-layout
description: Author robotfab v0.1 Board YAML constraints, run deterministic placement, 2-layer routing, DRC (DRC001-DRC009), Specctra DSN/SES exchange, and export manufacturing Gerbers/Excellon/CPL/BOM.
---

# PCB Layout & Production Export Skill (`robotfab`)

Use this playbook to turn a verified schematic into a DRC-clean, manufacturable 2-layer PCB package.

## Workflow

1. **Author `board.yaml` (`kind: Board`)**
   - Reference the verified `spec.schematic`.
   - Set `spec.outline_mm`, `spec.layers` (2 or 4), and `spec.design_rules` meeting your fabricator's baseline (e.g., JLCPCB 2-layer: `min_trace_mm >= 0.127`, `min_clearance_mm >= 0.127`, `min_via_drill_mm >= 0.3`, `min_annular_ring_mm >= 0.13`).
   - Group high-current rails into wider `spec.net_classes` (e.g., `power`: `0.6mm` trace, `0.25mm` clearance).
   - Pin critical connectors/ICs via `spec.placements` and reserve mounting holes or antenna zones with `spec.keepouts`.

2. **Place, Route & DRC**
   - Run `pcb_layout` (MCP) or:
     ```bash
     robotfab pcb layout board.yaml --out-dir build/pcb
     ```
   - Inspect `pcb/drc.json` and `pcb/pcb.svg` (plus `pcb_f_cu.svg` / `pcb_b_cu.svg`).
   - Fix any `DRC001`–`DRC009` violations or `PCB001` unrouted nets by adjusting placements, keepouts, outline dimensions, or net-class rules in `board.yaml`.
   - Optionally route `pcb/<name>.dsn` externally (e.g., Freerouting) and import the resulting session via `--ses routed.ses`.

3. **Export Fab Package & Human Gate**
   - Run `pcb_export` (MCP) or:
     ```bash
     robotfab pcb export board.yaml --out-dir build/fab
     ```
   - Share `fab/checklist.md` and the layer SVGs (or the unified `build/review.html` generated with `robotfab build --testbench --board`) for human sign-off before ordering boards.
