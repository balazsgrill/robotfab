---
name: robotfab-component-ingestion
description: Extract datasheet specifications into validated robotfab v0.1 Component YAML manifests with pinout SVG review artifacts.
---

# Component Ingestion Skill (`robotfab`)

Use this playbook when adding or auditing a component definition under `components/*.yaml`.

## Checklist

1. **Gather authoritative datasheet specs**
   - Exact MPN, manufacturer, and package/footprint name.
   - Complete pin table: physical pin `number` (string), logical `name`, electrical `type` (`power_in`, `power_out`, `input`, `output`, `bidirectional`, `passive`, `open_collector`, `open_drain`, `nc`, `unspecified`), and schematic `side` hint (`left`, `right`, `top`, `bottom`).
   - Absolute maximum and recommended operating voltage bounds (`min_voltage`, `max_voltage`) for every power/sensitive pin.
   - Package pad geometry (`spec.footprint.pads`) including thermal tabs or duplicated electrical pads (e.g., SOT-223 pad `4` mapped to pin `"2"`).
   - Optional SPICE binding (`primitive`, `subckt`, or `model`) with exact `pin_order` matching the pin numbers.

2. **Author the YAML manifest**
   - Set `apiVersion: robotfab/v0.1` and `kind: Component`.
   - Use kebab-case `metadata.name` matching the filename stem.
   - Keep numbers quoted when used as pin/pad identifiers (`"1"`, `"2"`).

3. **Validate & inspect deterministically**
   - Run via MCP tool `component_inspect` (or CLI):
     ```bash
     robotfab component inspect components/<name>.yaml --out-svg build/pinouts/<name>.svg
     ```
   - Fix every `SCHEMA001` and `CMP001`–`CMP006` error until `"ok": true` with zero warnings (unless intentional).

4. **Human Gate**
   - Present the generated pinout SVG (`build/pinouts/<name>.svg`) and summarize pin types, voltage limits, and footprint pad count for sign-off before using the part in a schematic.
