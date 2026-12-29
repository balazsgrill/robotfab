---
name: robotfab-pcb-layout
description: Author robotfab v0.1 Board YAML constraints, run deterministic placement, via-minimizing 45-degree routing, cleared GND pours, HV isolation, DRC (DRC001-DRC012), Specctra DSN/SES exchange, Gerber/Excellon/CPL/BOM export, and 3D STL enclosure documentation.
---

# PCB Layout, Production Export & Mechanical Skill (`robotfab`)

Use this playbook to turn a verified schematic into a DRC-clean, manufacturable 2-layer PCB and enclosure-ready 3D STL package.

## Rules & Defaults

- **Minimize vias & optimize routing:** The built-in 8-way octilinear router uses 45° slopes to shorten traces, prefers keeping copper on `F.Cu` to keep the `B.Cu` return plane continuous, and strongly penalizes vias to reduce EMI and manufacturing cost.
- **Assembly preference (SMD vs. THT):** Set `spec.assembly_preference` (`smd`, `tht`, or `mixed`) to match the user's preference (`DRC012` flags mismatches).
- **Default GND copper pour:** Unless instructed otherwise (`gnd_pour: false`), keep `GND` poured on `B.Cu` (or declared zones) to reduce EM sensitivity and etchant usage.
- **High-voltage (`100+V`) isolation:** Assign `voltage` on schematic nets/rails or `voltage_v` on `net_classes`. For nets `>= 100V`, `robotfab` enforces elevated creepage (`>= 2.5mm` scaling with voltage) across routing, GND pour cutouts, `DRC010`, and dashed `HV` separation fences on silkscreen.
- **Assembly-friendly silkscreen:** Set `spec.design_date` (`YYYY-MM-DD`, deterministic — never wall-clock time). Silkscreen automatically includes board name + revision + date, polarity/orientation marks (`+` on polarized caps, cathode bar on diodes/LEDs, pin-1 dot on ICs/connectors), and external connector pin names/nets.
- **Default M3 corner mounting holes:** Unless instructed otherwise (`mounting_holes: { enabled: false }` or `size: M2|M2.5` or `custom`), `robotfab` places 4 corner M3 holes (`Ø3.2mm` drill, `Ø6.0mm` clearance) and keeps placements, traces, and pours clear (`DRC011`).

## Workflow

1. **Author `board.yaml` (`kind: Board`)**
   - Set `spec.schematic`, `spec.outline_mm`, `spec.layers`, `spec.design_date`, `spec.assembly_preference`, and `spec.design_rules` meeting fabricator minimums (e.g., JLCPCB 2-layer: trace/clearance `>= 0.127mm`, drill `>= 0.3mm`, annular ring `>= 0.13mm`).
   - Group power/HV rails into `spec.net_classes` with appropriate `trace_mm`, `clearance_mm`, and `voltage_v`.
   - Pin external connectors/key parts in `spec.placements` and reserve special areas in `spec.keepouts`.

2. **Place, Route & DRC**
   - Run `pcb_layout` (MCP) or `robotfab pcb layout board.yaml --out-dir build/pcb`.
   - Review `pcb/drc.json` and `pcb/pcb.svg` (`pcb_f_cu.svg` / `pcb_b_cu.svg`) for 0 errors (`DRC001`–`DRC012`).
   - Optionally route `pcb/<name>.dsn` externally (e.g., Freerouting) and import via `--ses routed.ses`.

3. **Export Fab Package & Mechanical 3D STLs**
   - Run `pcb_export` (MCP) or `robotfab pcb export board.yaml --out-dir build/fab` (emits `gerbers/`, `fab/`, and `mech/`).
   - Run `pcb_mech` standalone if you only want to regenerate `mech/` (`*-board.stl`, `*-mounting-screws.stl`, `*-components.stl`, `*-openings.stl`, `*-assembly.stl`, `dimensions.json`, `enclosure_guide.md`, `mechanical_drawing.svg`).
   - Annotate `components/*.yaml` with `spec.mechanical` (`body_mm`, `pin_height_mm`, `enclosure_cutout`) for displays, sensors, LEDs, switches, and connectors to guarantee exact enclosure openings.

4. **Human Stage Gate**
   - Present `fab/checklist.md`, `mech/enclosure_guide.md`, and the unified `review.html` / `review.md` for human sign-off before ordering boards or printing enclosures.
