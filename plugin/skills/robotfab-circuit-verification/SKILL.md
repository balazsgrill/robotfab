---
name: robotfab-circuit-verification
description: Author robotfab v0.1 SPICE Testbench YAML manifests, run headless ngspice simulations, evaluate assertion margins, and tune component values in a closed loop.
---

# Circuit Verification Skill (`robotfab`)

Use this playbook to verify a compiled schematic using headless `ngspice` (`robotfab sim`).

## Workflow

1. **Bind SPICE models on components**
   - Passives (`resistor`, `capacitor`, `inductor`): `model_type: primitive` with `primitive: R|C|L` and `pin_order`.
   - Semiconductor diodes/LEDs/BJTs: `model_type: model` with `primitive`, `model_name`, and `model_file` (or `inline_model`).
   - ICs/regulators: `model_type: subckt` with `subckt_name`, `model_file` (or `inline_model`), and `pin_order`.

2. **Author `testbench.yaml` (`kind: Testbench`)**
   - Point `spec.schematic` to the schematic YAML.
   - Add stimuli (`vdc`, `vpulse`, `vsine`, `idc`, `resistor`, `capacitor`). When combining `op` and `tran` startup analyses on the same source, set `dc` alongside `pulse` so `op` solves at nominal supply voltage while `tran` ramps from `v1` to `v2`.
   - Define `analyses` (`op`, `tran`, `dc`, `ac`) and `probes` (`voltage` targets a net name; `current` targets a component ref or stimulus name).
   - Encode pass/fail `checks` with `min`/`max` (or `target` + `tolerance_pct`) and explicit engineering `unit` (`V`, `mV`, `mA`, `us`, `%`).

3. **Run closed-loop simulation**
   - Execute via MCP tool `sim_run` (or CLI `robotfab sim run testbench.yaml --out-dir build/sim`).
   - Inspect `diagnostics` (`SIM101` lists exact measured value, bounds, and signed margin) and `metrics.json`.
   - If a check fails, adjust the relevant component value/topology in `schematic.yaml` (never hand-edit generated `deck.cir`), re-run `schematic_erc`, and re-run `sim_run` until all checks pass with positive margin.

4. **Generate unified Review Bundle & Pause**
   - Run `project_build` with `testbench: testbench.yaml` (or CLI `robotfab build schematic.yaml --testbench testbench.yaml --out-dir build`).
   - Present the rendered waveform plots (`waveforms/*.svg`) and assertion margin table in `review.html` / `review.md` for human sign-off before advancing to PCB layout.
