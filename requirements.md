# Project Requirements: AI-First Text-Based EDA System

## 1. Vision & Core Philosophy

Build a headless, text-first Electronic Design Automation (EDA) platform designed for an **AI-orchestrated, human-validated** hardware engineering workflow.

* **Text as Source of Truth:** Every design stage is represented by clean, version-controllable, Git-diffable plain-text artifacts.
* **Agent-Driven Orchestration:** An AI agent drives the end-to-end engineering loop using modular **Skills** (domain workflows/playbooks) and deterministic **CLI/MCP tools**.
* **Human-in-the-Loop (HITL) Governance:** The human engineer never manipulates raw netlists or traces manually; instead, they review generated visual diagrams, simulation plots, and structured engineering reports at each stage gate to approve or direct refinements.
* **Clean-Room Architecture:** Decoupled from legacy GUI EDA tools (KiCad, Altium, Eagle) internally, while outputting 100% industry-standard manufacturing artifacts.

---

## 2. System Architecture & Roles

| Layer | Responsibility | Key Interfaces |
| --- | --- | --- |
| **Orchestrator Agent** | Interprets high-level requirements, selects components, authors stage artifacts, interprets tool/simulation errors, and iterates until constraints pass. | Skills (procedural playbooks), MCP Client |
| **Deterministic Tooling** | Executes hard engineering math: schema validation, ERC, SPICE simulation, schematic auto-layout, PCB macro-placement/autorouting, DRC, and fab export. | Standalone CLIs wrapped as MCP Servers |
| **Artifact Store (Git)** | Holds the decoupled plain-text design files, testbenches, and generated review bundles per project revision. | Local filesystem / Git repo |
| **Human Review Layer** | Presents human-readable schematics (SVG), PCB previews (2D/3D), waveform plots, BOMs, and pass/fail summaries for sign-off and feedback. | Static HTML / Markdown reports + SVG/PNG renders |

---

## 3. Pipeline Stages & Handoff Contracts

Each stage consumes the validated output of the previous stage, produces its own text artifact, and generates a human-reviewable report before the workflow advances.

| Stage | Inputs | Agent Actions | Deterministic Tools (CLI / MCP) | Outputs (Machine + Human) |
| --- | --- | --- | --- | --- |
| **1. Component Ingestion** | Component datasheets (PDF), part specs | Extract pins, electrical limits, footprint dimensions, and SPICE model bindings | Schema validator, IPC-7351 footprint generator, pin-map sanity checker | **Machine:** Component Descriptor (YAML/TOML/JSON)<br>

<br>**Human:** Pinout diagram (SVG) + spec summary table |
| **2. Schematic Design** | Component descriptors, functional requirements | Define instances, nets, power rails, labels, and design assertions | Netlist compiler, ERC engine, schematic auto-layout renderer (e.g., ELK/Graphviz-based) | **Machine:** Schematic Netlist file<br>

<br>**Human:** Auto-laid-out Schematic (SVG) + ERC report + preliminary BOM |
| **3. Circuit Verification** | Schematic netlist, verification goals | Author SPICE testbenches; inspect simulation metrics and adjust component values/topology | Headless SPICE runner (`ngspice` / `Xyce`), waveform/metric parser | **Machine:** SPICE netlist + structured JSON metrics<br>

<br>**Human:** Waveform plots (SVG/PNG) + pass/fail margin report |
| **4. PCB Layout & Routing** | Verified netlist, board outline, mechanical constraints | Define functional zones, critical component placement, keep-outs, and routing rules (trace widths, clearances) | Placement solver, autorouter (e.g., Specctra DSN/SES / Freerouting or custom), DRC engine | **Machine:** Routed PCB layout file<br>

<br>**Human:** Layer-by-layer PCB render (SVG/PNG) + DRC & utilization report |
| **5. Production Export** | DRC-clean PCB layout | Trigger release build and verify fab-house compliance | Deterministic Gerber/Excellon/BOM/CPL exporter | **Machine/Fab:** Gerber RS-274X, Excellon drill, BOM (CSV), Pick-and-Place CPL<br>

<br>**Human:** Final manufacturing checklist & Gerber preview |

---

## 4. Functional Requirements

* **FR-1 (Decoupled Text Schemas):** Every pipeline stage must have a strictly versioned, self-contained plain-text schema (e.g., YAML/TOML/JSON or minimal declarative DSL) so stages can be independently inspected, edited, mocked, or replaced.
* **FR-2 (Dual-Mode Tooling):** Every verification, layout, simulation, and export tool must operate as a deterministic standalone CLI returning structured JSON diagnostics (errors, warnings, coordinates, metrics) and be exposed via MCP for agent consumption.
* **FR-3 (Closed-Loop Refinement):** The system must allow the agent to run a tool (ERC, SPICE, DRC), parse structured failures or out-of-spec metrics, modify the corresponding text artifact, and re-run autonomously up to a configurable iteration budget.
* **FR-4 (Human Stage Gates):** The orchestrator must pause or emit a standardized Review Bundle (rendered diagrams + plain-language rationale + validation metrics) at configurable milestones (post-Component, post-Schematic, post-Simulation, post-PCB) so the human engineer can approve or inject natural-language change requests.
* **FR-5 (Modular Agent Skills):** Engineering best practices (e.g., datasheet extraction checklist, decoupling capacitor rules, power-supply verification, thermal/clearance guidelines) must be encoded as modular, versioned Skill definitions rather than hardcoded into tool binaries.
* **FR-6 (Traceability):** Every net, component value, and placement constraint should support optional inline rationale/metadata so human review reports explain *why* the agent made a specific design choice.

---

## 5. Non-Functional Requirements

* **Determinism & Reproducibility:** Given identical text artifacts and tool versions, builds, ERC/DRC checks, and Gerber outputs must be bit-for-bit reproducible.
* **Headless & Cross-Platform (Linux-First):** All tools and rendering pipelines must run headlessly in a standard Linux CLI / container environment with zero GUI window-manager dependencies.
* **Zero Legacy EDA Lock-In:** No runtime dependency on KiCad, Altium, or proprietary binary formats inside the core design loop.
* **Standard Fab Compatibility:** Final manufacturing outputs must pass automated DFM checks of standard PCB fabricators (e.g., JLCPCB, PCBWay, Eurocircuits) for 2-layer and 4-layer boards.
* **Low Runtime Overhead:** Prefer compiled, single-binary CLI tools (e.g., Go/Rust) or lightweight Python wrappers for numerical/SPICE glue to keep agent tool-call latency low.

---

## 6. Explicit Non-Goals (v1 / MVP Scope)

* **No Interactive GUI Editor:** Manual drag-and-drop schematic editing or interactive trace pushing is out of scope.
* **No High-Speed / RF Layout in v1:** Differential pair length matching, controlled-impedance RF waveguides, and rigid-flex boards are deferred; v1 targets low-to-medium complexity 2-layer digital/mixed-signal/MCU boards.
* **No Custom SPICE Solver or Custom Autorouter from Scratch:** v1 wraps proven open-source deterministic engines (`ngspice`, Freerouting/DSN, standard layout libraries) behind clean CLI/MCP adapters.

---

## 7. Suggested MVP Milestones

1. **M1 — Contracts & Skeleton:** Define the exact text schemas for Component, Schematic, and Board; establish the repository layout, CLI interface conventions, and MCP server wrapper pattern.
2. **M2 — Schematic + ERC + Visuals:** Implement Component ingestion, Schematic compiler, ERC validator, and SVG auto-layout renderer; validate with a simple reference circuit (e.g., LDO power regulator or LED blinker).
3. **M3 — Closed-Loop Simulation:** Add the SPICE netlist generator, headless `ngspice` runner, metric extractor, and waveform plotter; verify an agent can tune a resistor/capacitor value to hit a target voltage/frequency.
4. **M4 — Layout, Routing & Fab Export:** Add macro-placement constraints, autorouter bridge (Specctra DSN/SES), DRC engine, PCB SVG renderer, and Gerber/Excellon/BOM/CPL generator; produce a manufacturable 2-layer reference board.
5. **M5 — Orchestration Skills & Review Dashboard:** Author the agent Skills for each stage and unify the human-facing Markdown/HTML review bundle generator.