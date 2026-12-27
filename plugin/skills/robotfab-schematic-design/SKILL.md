---
name: robotfab-schematic-design
description: Author, compile, ERC-verify, and render robotfab v0.1 Schematic YAML manifests with traceability rationale and human review bundles.
---

# Schematic Design Skill (`robotfab`)

Use this playbook when designing or modifying a circuit in `schematic.yaml`.

## Workflow

1. **Confirm component availability**
   - Ensure every part referenced in `spec.components[].component` exists in `./components` (or a directory passed via `--lib` / `lib_dirs`) and passes `component_inspect`.

2. **Declare power rails & rationale**
   - Populate `spec.power_rails` with nominal `voltage`, expected `max_current_ma`, and `external: true` for rails supplied off-board.
   - Add concise `rationale` strings to every power rail, component instance, and net (FR-6 traceability) so the human review bundle explains *why* choices were made.

3. **Add decoupling, stability & assertions**
   - Place local bypass/decoupling capacitors on every IC power pin (check regulator datasheets for ESR requirements, e.g., tantalum on AMS1117).
   - Provide explicit `value` on every resistor, capacitor, and inductor (`ERC012`).
   - Explicitly list intentionally unused pins in `no_connect` (`ERC009`).
   - Encode Stage 3 verification goals in `spec.assertions`.

4. **Closed-loop ERC verification**
   - Run `schematic_erc` (MCP) or `robotfab schematic erc schematic.yaml`.
   - Resolve all `ERC001`–`ERC012` and `NET001`–`NET003` errors and warnings autonomously, re-running after each edit until `"ok": true` with zero errors.

5. **Generate Human Review Bundle**
   - Run `project_build` (MCP) or:
     ```bash
     robotfab build schematic.yaml --out-dir build
     ```
   - Share `build/review.html` (self-contained) or `build/review.md` + `build/schematic.svg` with the human engineer and pause for stage-gate approval before advancing to SPICE simulation or PCB layout.
