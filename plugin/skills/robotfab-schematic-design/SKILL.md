---
name: robotfab-schematic-design
description: Author, compile, ERC-verify, and render robotfab v0.1 Schematic YAML manifests with functional zones, local vs. named nets, explicit pin terminations, rationale, and human review bundles.
---

# Schematic Design Skill (`robotfab`)

Use this playbook when designing or modifying a circuit in `schematic.yaml`.

## Workflow

1. **Confirm component availability**
   - Ensure every part referenced in `spec.components[].component` exists in `./components` (or a directory passed via `--lib` / `lib_dirs`) and passes `component_inspect`.

2. **Group into functional zones (`spec.zones` + `group`)**
   - Partition the design into readable functional blocks (e.g., `input`, `conditioning`, `regulator`, `mcu`, `output`, `indicator`).
   - Declare ordered zone metadata under `spec.zones` (`id`, `title`, optional `description`) and assign every component instance a matching `group` ID.

3. **Distinguish local vs. named nets (`scope`)**
   - **Local nets** (`scope: local`, or auto-detected when all pins stay inside a single functional zone) are drawn as direct orthogonal wires within that zone.
   - **Named nets** (`scope: named`, or auto-detected when spanning multiple zones) are rendered with directional net-label tag flags at each connected pin so cross-zone wiring never clutters the diagram.
   - **Power & ground nets** (`class: power|ground`) always use power rail flags and 3-bar GND symbols.

4. **Ensure every pin is explicitly terminated**
   - Every pin must either connect via a wire, named net label, or power/GND flag, OR remain explicitly unconnected (the renderer draws a crisp red `X` no-connect marker on every unconnected pin).
   - List intentionally unused non-NC pins in `no_connect` (`ERC009`).

5. **Add rationale, decoupling & assertions**
   - Populate `spec.power_rails` with nominal `voltage`, `max_current_ma`, and `external: true` for off-board rails.
   - Add `rationale` to every power rail, component, and net (FR-6 traceability).
   - Provide explicit `value` on every resistor, capacitor, and inductor (`ERC012`).
   - Encode Stage 3 verification goals in `spec.assertions`.

6. **Closed-loop ERC verification & Review Bundle**
   - Run `schematic_erc` (MCP) or `robotfab schematic erc schematic.yaml` and resolve all `ERC001`–`ERC012` / `NET001`–`NET003` errors.
   - Run `project_build` (MCP) or `robotfab build schematic.yaml --out-dir build` and share `build/review.html` / `build/review.md` + `build/schematic.svg` for human sign-off.
