package model

// Version is the tool and schema build version reported in CLI/MCP envelopes.
const Version = "0.2.0"

// APIVersion is the supported manifest version for v0.1 schemas.
const APIVersion = "robotfab/v0.1"

// Metadata is shared across Component, Schematic, and Board manifests.
type Metadata struct {
	Name        string   `yaml:"name" json:"name"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Revision    string   `yaml:"revision,omitempty" json:"revision,omitempty"`
	Author      string   `yaml:"author,omitempty" json:"author,omitempty"`
	Tags        []string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Component defines a reusable electronic part with electrical pins, footprint,
// ratings, symbol hint, and optional SPICE binding.
type Component struct {
	APIVersion string        `yaml:"apiVersion" json:"apiVersion"`
	Kind       string        `yaml:"kind" json:"kind"`
	Metadata   Metadata      `yaml:"metadata" json:"metadata"`
	Spec       ComponentSpec `yaml:"spec" json:"spec"`
}

type ComponentSpec struct {
	Category     string          `yaml:"category" json:"category"`
	MPN          string          `yaml:"mpn,omitempty" json:"mpn,omitempty"`
	Manufacturer string          `yaml:"manufacturer,omitempty" json:"manufacturer,omitempty"`
	Datasheet    string          `yaml:"datasheet,omitempty" json:"datasheet,omitempty"`
	DefaultValue string          `yaml:"default_value,omitempty" json:"default_value,omitempty"`
	Symbol       SymbolSpec      `yaml:"symbol" json:"symbol"`
	Pins         []PinSpec       `yaml:"pins" json:"pins"`
	Ratings      *RatingsSpec    `yaml:"ratings,omitempty" json:"ratings,omitempty"`
	Footprint    FootprintSpec   `yaml:"footprint" json:"footprint"`
	Spice        *SpiceModelSpec `yaml:"spice,omitempty" json:"spice,omitempty"`
	Mechanical   *MechanicalSpec `yaml:"mechanical,omitempty" json:"mechanical,omitempty"`
}

type MechanicalSpec struct {
	Role            string               `yaml:"role,omitempty" json:"role,omitempty"`
	BodyMM          *Body3DSpec          `yaml:"body_mm,omitempty" json:"body_mm,omitempty"`
	PinHeightMM     *float64             `yaml:"pin_height_mm,omitempty" json:"pin_height_mm,omitempty"`
	EnclosureCutout *EnclosureCutoutSpec `yaml:"enclosure_cutout,omitempty" json:"enclosure_cutout,omitempty"`
}

type Body3DSpec struct {
	Width     float64  `yaml:"width" json:"width"`
	Length    float64  `yaml:"length" json:"length"`
	Height    float64  `yaml:"height" json:"height"`
	ZOffsetMM *float64 `yaml:"z_offset_mm,omitempty" json:"z_offset_mm,omitempty"`
}

type EnclosureCutoutSpec struct {
	Kind        string   `yaml:"kind" json:"kind"`
	Face        string   `yaml:"face" json:"face"`
	WidthMM     float64  `yaml:"width_mm" json:"width_mm"`
	HeightMM    float64  `yaml:"height_mm" json:"height_mm"`
	ClearanceMM *float64 `yaml:"clearance_mm,omitempty" json:"clearance_mm,omitempty"`
	Notes       string   `yaml:"notes,omitempty" json:"notes,omitempty"`
}

type SymbolSpec struct {
	Kind      string `yaml:"kind" json:"kind"`
	RefPrefix string `yaml:"ref_prefix" json:"ref_prefix"`
}

type PinSpec struct {
	Number      string   `yaml:"number" json:"number"`
	Name        string   `yaml:"name" json:"name"`
	Type        string   `yaml:"type" json:"type"`
	Side        string   `yaml:"side,omitempty" json:"side,omitempty"`
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	MinVoltage  *float64 `yaml:"min_voltage,omitempty" json:"min_voltage,omitempty"`
	MaxVoltage  *float64 `yaml:"max_voltage,omitempty" json:"max_voltage,omitempty"`
}

type RatingsSpec struct {
	VCCMin       *float64 `yaml:"vcc_min,omitempty" json:"vcc_min,omitempty"`
	VCCMax       *float64 `yaml:"vcc_max,omitempty" json:"vcc_max,omitempty"`
	MaxCurrentMA *float64 `yaml:"max_current_ma,omitempty" json:"max_current_ma,omitempty"`
	PowerMW      *float64 `yaml:"power_mw,omitempty" json:"power_mw,omitempty"`
	TempMinC     *float64 `yaml:"temp_min_c,omitempty" json:"temp_min_c,omitempty"`
	TempMaxC     *float64 `yaml:"temp_max_c,omitempty" json:"temp_max_c,omitempty"`
}

type FootprintSpec struct {
	Name        string         `yaml:"name" json:"name"`
	Package     string         `yaml:"package,omitempty" json:"package,omitempty"`
	CourtyardMM *CourtyardSpec `yaml:"courtyard_mm,omitempty" json:"courtyard_mm,omitempty"`
	Pads        []PadSpec      `yaml:"pads,omitempty" json:"pads,omitempty"`
}

type CourtyardSpec struct {
	Width  float64 `yaml:"width" json:"width"`
	Height float64 `yaml:"height" json:"height"`
}

type PadSpec struct {
	Number   string   `yaml:"number" json:"number"`
	Pin      string   `yaml:"pin" json:"pin"`
	XMM      float64  `yaml:"x_mm" json:"x_mm"`
	YMM      float64  `yaml:"y_mm" json:"y_mm"`
	WidthMM  float64  `yaml:"width_mm" json:"width_mm"`
	HeightMM float64  `yaml:"height_mm" json:"height_mm"`
	Shape    string   `yaml:"shape" json:"shape"`
	DrillMM  *float64 `yaml:"drill_mm,omitempty" json:"drill_mm,omitempty"`
}

type SpiceModelSpec struct {
	ModelType   string   `yaml:"model_type" json:"model_type"`
	Primitive   string   `yaml:"primitive,omitempty" json:"primitive,omitempty"`
	SubcktName  string   `yaml:"subckt_name,omitempty" json:"subckt_name,omitempty"`
	ModelName   string   `yaml:"model_name,omitempty" json:"model_name,omitempty"`
	InlineModel string   `yaml:"inline_model,omitempty" json:"inline_model,omitempty"`
	ModelFile   string   `yaml:"model_file,omitempty" json:"model_file,omitempty"`
	PinOrder    []string `yaml:"pin_order,omitempty" json:"pin_order,omitempty"`
}

// Schematic describes a logical circuit connectivity graph with rationale and assertions.
type Schematic struct {
	APIVersion string        `yaml:"apiVersion" json:"apiVersion"`
	Kind       string        `yaml:"kind" json:"kind"`
	Metadata   Metadata      `yaml:"metadata" json:"metadata"`
	Spec       SchematicSpec `yaml:"spec" json:"spec"`
}

type SchematicSpec struct {
	Libraries  []string            `yaml:"libraries,omitempty" json:"libraries,omitempty"`
	Zones      []SchematicZoneSpec `yaml:"zones,omitempty" json:"zones,omitempty"`
	PowerRails []PowerRailSpec     `yaml:"power_rails,omitempty" json:"power_rails,omitempty"`
	Components []ComponentInstance `yaml:"components" json:"components"`
	Nets       []NetSpec           `yaml:"nets" json:"nets"`
	Assertions []AssertionSpec     `yaml:"assertions,omitempty" json:"assertions,omitempty"`
}

type SchematicZoneSpec struct {
	ID          string `yaml:"id" json:"id"`
	Title       string `yaml:"title" json:"title"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

type PowerRailSpec struct {
	Net          string   `yaml:"net" json:"net"`
	Voltage      float64  `yaml:"voltage" json:"voltage"`
	MaxCurrentMA *float64 `yaml:"max_current_ma,omitempty" json:"max_current_ma,omitempty"`
	External     bool     `yaml:"external,omitempty" json:"external,omitempty"`
	Rationale    string   `yaml:"rationale,omitempty" json:"rationale,omitempty"`
}

type ComponentInstance struct {
	Ref       string   `yaml:"ref" json:"ref"`
	Component string   `yaml:"component" json:"component"`
	Value     string   `yaml:"value,omitempty" json:"value,omitempty"`
	MPN       string   `yaml:"mpn,omitempty" json:"mpn,omitempty"`
	DNP       bool     `yaml:"dnp,omitempty" json:"dnp,omitempty"`
	Group     string   `yaml:"group,omitempty" json:"group,omitempty"`
	NoConnect []string `yaml:"no_connect,omitempty" json:"no_connect,omitempty"`
	Rationale string   `yaml:"rationale,omitempty" json:"rationale,omitempty"`
}

type NetSpec struct {
	Name        string   `yaml:"name" json:"name"`
	Class       string   `yaml:"class,omitempty" json:"class,omitempty"`
	Scope       string   `yaml:"scope,omitempty" json:"scope,omitempty"`
	Voltage     *float64 `yaml:"voltage,omitempty" json:"voltage,omitempty"`
	External    bool     `yaml:"external,omitempty" json:"external,omitempty"`
	Connections []string `yaml:"connections" json:"connections"`
	Rationale   string   `yaml:"rationale,omitempty" json:"rationale,omitempty"`
}

type AssertionSpec struct {
	ID          string   `yaml:"id" json:"id"`
	Description string   `yaml:"description" json:"description"`
	Net         string   `yaml:"net,omitempty" json:"net,omitempty"`
	Metric      string   `yaml:"metric,omitempty" json:"metric,omitempty"`
	Min         *float64 `yaml:"min,omitempty" json:"min,omitempty"`
	Max         *float64 `yaml:"max,omitempty" json:"max,omitempty"`
	Target      *float64 `yaml:"target,omitempty" json:"target,omitempty"`
	Unit        string   `yaml:"unit,omitempty" json:"unit,omitempty"`
}

// Board describes physical PCB constraints for Stage 4 layout and export.
type Board struct {
	APIVersion string    `yaml:"apiVersion" json:"apiVersion"`
	Kind       string    `yaml:"kind" json:"kind"`
	Metadata   Metadata  `yaml:"metadata" json:"metadata"`
	Spec       BoardSpec `yaml:"spec" json:"spec"`
}

type BoardSpec struct {
	Schematic          string              `yaml:"schematic" json:"schematic"`
	Layers             int                 `yaml:"layers" json:"layers"`
	ThicknessMM        *float64            `yaml:"thickness_mm,omitempty" json:"thickness_mm,omitempty"`
	DesignDate         string              `yaml:"design_date,omitempty" json:"design_date,omitempty"`
	AssemblyPreference string              `yaml:"assembly_preference,omitempty" json:"assembly_preference,omitempty"`
	GNDPour            *bool               `yaml:"gnd_pour,omitempty" json:"gnd_pour,omitempty"`
	MountingHoles      *MountingHolesSpec  `yaml:"mounting_holes,omitempty" json:"mounting_holes,omitempty"`
	OutlineMM          OutlineSpec         `yaml:"outline_mm" json:"outline_mm"`
	DesignRules        DesignRulesSpec     `yaml:"design_rules" json:"design_rules"`
	NetClasses         []NetClassSpec      `yaml:"net_classes,omitempty" json:"net_classes,omitempty"`
	Zones              []ZoneSpec          `yaml:"zones,omitempty" json:"zones,omitempty"`
	Placements         []PlacementSpec     `yaml:"placements,omitempty" json:"placements,omitempty"`
	Keepouts           []KeepoutSpec       `yaml:"keepouts,omitempty" json:"keepouts,omitempty"`
}

type MountingHolesSpec struct {
	Enabled *bool            `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Size    string           `yaml:"size,omitempty" json:"size,omitempty"`
	InsetMM *float64         `yaml:"inset_mm,omitempty" json:"inset_mm,omitempty"`
	Plated  *bool            `yaml:"plated,omitempty" json:"plated,omitempty"`
	Custom  []CustomHoleSpec `yaml:"custom,omitempty" json:"custom,omitempty"`
}

type CustomHoleSpec struct {
	XMM         float64  `yaml:"x_mm" json:"x_mm"`
	YMM         float64  `yaml:"y_mm" json:"y_mm"`
	DrillMM     float64  `yaml:"drill_mm" json:"drill_mm"`
	ClearanceMM *float64 `yaml:"clearance_mm,omitempty" json:"clearance_mm,omitempty"`
}

type OutlineSpec struct {
	Width          float64  `yaml:"width" json:"width"`
	Height         float64  `yaml:"height" json:"height"`
	CornerRadiusMM *float64 `yaml:"corner_radius_mm,omitempty" json:"corner_radius_mm,omitempty"`
}

type DesignRulesSpec struct {
	MinTraceMM       float64  `yaml:"min_trace_mm" json:"min_trace_mm"`
	MinClearanceMM   float64  `yaml:"min_clearance_mm" json:"min_clearance_mm"`
	MinViaDrillMM    float64  `yaml:"min_via_drill_mm" json:"min_via_drill_mm"`
	MinViaDiameterMM float64  `yaml:"min_via_diameter_mm" json:"min_via_diameter_mm"`
	MinAnnularRingMM *float64 `yaml:"min_annular_ring_mm,omitempty" json:"min_annular_ring_mm,omitempty"`
	EdgeClearanceMM  *float64 `yaml:"edge_clearance_mm,omitempty" json:"edge_clearance_mm,omitempty"`
}

type NetClassSpec struct {
	Name          string   `yaml:"name" json:"name"`
	TraceMM       float64  `yaml:"trace_mm" json:"trace_mm"`
	ClearanceMM   float64  `yaml:"clearance_mm" json:"clearance_mm"`
	ViaDrillMM    *float64 `yaml:"via_drill_mm,omitempty" json:"via_drill_mm,omitempty"`
	ViaDiameterMM *float64 `yaml:"via_diameter_mm,omitempty" json:"via_diameter_mm,omitempty"`
	VoltageV      *float64 `yaml:"voltage_v,omitempty" json:"voltage_v,omitempty"`
	Nets          []string `yaml:"nets,omitempty" json:"nets,omitempty"`
}

type ZoneSpec struct {
	Name        string      `yaml:"name" json:"name"`
	Layer       string      `yaml:"layer" json:"layer"`
	Net         string      `yaml:"net" json:"net"`
	ClearanceMM *float64    `yaml:"clearance_mm,omitempty" json:"clearance_mm,omitempty"`
	BoundsMM    *BoundsSpec `yaml:"bounds_mm,omitempty" json:"bounds_mm,omitempty"`
}

type BoundsSpec struct {
	X      float64 `yaml:"x" json:"x"`
	Y      float64 `yaml:"y" json:"y"`
	Width  float64 `yaml:"width" json:"width"`
	Height float64 `yaml:"height" json:"height"`
}

type PlacementSpec struct {
	Ref         string   `yaml:"ref" json:"ref"`
	XMM         float64  `yaml:"x_mm" json:"x_mm"`
	YMM         float64  `yaml:"y_mm" json:"y_mm"`
	RotationDeg *float64 `yaml:"rotation_deg,omitempty" json:"rotation_deg,omitempty"`
	Side        string   `yaml:"side,omitempty" json:"side,omitempty"`
	Locked      bool     `yaml:"locked,omitempty" json:"locked,omitempty"`
}

type KeepoutSpec struct {
	Name     string   `yaml:"name" json:"name"`
	Layers   []string `yaml:"layers,omitempty" json:"layers,omitempty"`
	XMM      float64  `yaml:"x_mm" json:"x_mm"`
	YMM      float64  `yaml:"y_mm" json:"y_mm"`
	WidthMM  float64  `yaml:"width_mm" json:"width_mm"`
	HeightMM float64  `yaml:"height_mm" json:"height_mm"`
	Reason   string   `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// CompiledNetlist is the canonical, deterministically ordered output of schematic compilation.
type CompiledNetlist struct {
	SchemaVersion string              `json:"schema_version"`
	Metadata      Metadata            `json:"metadata"`
	Zones         []SchematicZoneSpec `json:"zones,omitempty"`
	PowerRails    []PowerRailSpec     `json:"power_rails,omitempty"`
	Instances     []CompiledInstance  `json:"instances"`
	Nets          []CompiledNet       `json:"nets"`
	BOM           []BOMEntry          `json:"bom"`
	Assertions    []AssertionSpec     `json:"assertions,omitempty"`
}

type CompiledInstance struct {
	Ref       string        `json:"ref"`
	Component string        `json:"component"`
	Category  string        `json:"category"`
	Value     string        `json:"value,omitempty"`
	Footprint string        `json:"footprint"`
	MPN       string        `json:"mpn,omitempty"`
	DNP       bool          `json:"dnp,omitempty"`
	Group     string        `json:"group,omitempty"`
	NoConnect []string      `json:"no_connect,omitempty"`
	Rationale string        `json:"rationale,omitempty"`
	Pins      []CompiledPin `json:"pins"`
}

type CompiledPin struct {
	Number     string   `json:"number"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Net        string   `json:"net,omitempty"`
	MinVoltage *float64 `json:"min_voltage,omitempty"`
	MaxVoltage *float64 `json:"max_voltage,omitempty"`
}

type CompiledNet struct {
	Name        string   `json:"name"`
	Class       string   `json:"class"`
	Scope       string   `json:"scope,omitempty"`
	Voltage     *float64 `json:"voltage,omitempty"`
	External    bool     `json:"external,omitempty"`
	Rationale   string   `json:"rationale,omitempty"`
	Connections []PinRef `json:"connections"`
}

type PinRef struct {
	Ref       string `json:"ref"`
	PinNumber string `json:"pin_number"`
	PinName   string `json:"pin_name"`
	PinType   string `json:"pin_type"`
}

type BOMEntry struct {
	Refs      []string `json:"refs"`
	Quantity  int      `json:"quantity"`
	Component string   `json:"component"`
	Value     string   `json:"value,omitempty"`
	Footprint string   `json:"footprint"`
	MPN       string   `json:"mpn,omitempty"`
	DNP       bool     `json:"dnp,omitempty"`
}

// Testbench defines a Stage 3 SPICE verification harness for a Schematic.
type Testbench struct {
	APIVersion string        `yaml:"apiVersion" json:"apiVersion"`
	Kind       string        `yaml:"kind" json:"kind"`
	Metadata   Metadata      `yaml:"metadata" json:"metadata"`
	Spec       TestbenchSpec `yaml:"spec" json:"spec"`
}

type TestbenchSpec struct {
	Schematic string         `yaml:"schematic" json:"schematic"`
	Libraries []string       `yaml:"libraries,omitempty" json:"libraries,omitempty"`
	Models    []string       `yaml:"models,omitempty" json:"models,omitempty"`
	Stimuli   []StimulusSpec `yaml:"stimuli,omitempty" json:"stimuli,omitempty"`
	Analyses  []AnalysisSpec `yaml:"analyses" json:"analyses"`
	Checks    []CheckSpec    `yaml:"checks,omitempty" json:"checks,omitempty"`
}

type StimulusSpec struct {
	Name      string     `yaml:"name" json:"name"`
	Kind      string     `yaml:"kind" json:"kind"`
	PosNet    string     `yaml:"pos_net" json:"pos_net"`
	NegNet    string     `yaml:"neg_net,omitempty" json:"neg_net,omitempty"`
	Value     string     `yaml:"value,omitempty" json:"value,omitempty"`
	DC        string     `yaml:"dc,omitempty" json:"dc,omitempty"`
	Pulse     *PulseSpec `yaml:"pulse,omitempty" json:"pulse,omitempty"`
	Sine      *SineSpec  `yaml:"sine,omitempty" json:"sine,omitempty"`
	Rationale string     `yaml:"rationale,omitempty" json:"rationale,omitempty"`
}

type PulseSpec struct {
	V1  float64 `yaml:"v1" json:"v1"`
	V2  float64 `yaml:"v2" json:"v2"`
	TD  string  `yaml:"td" json:"td"`
	TR  string  `yaml:"tr" json:"tr"`
	TF  string  `yaml:"tf" json:"tf"`
	PW  string  `yaml:"pw" json:"pw"`
	Per string  `yaml:"per" json:"per"`
}

type SineSpec struct {
	VO   float64 `yaml:"vo" json:"vo"`
	VA   float64 `yaml:"va" json:"va"`
	Freq string  `yaml:"freq" json:"freq"`
	TD   string  `yaml:"td,omitempty" json:"td,omitempty"`
}

type AnalysisSpec struct {
	ID         string      `yaml:"id" json:"id"`
	Type       string      `yaml:"type" json:"type"`
	Step       string      `yaml:"step,omitempty" json:"step,omitempty"`
	Stop       string      `yaml:"stop,omitempty" json:"stop,omitempty"`
	Start      string      `yaml:"start,omitempty" json:"start,omitempty"`
	Source     string      `yaml:"source,omitempty" json:"source,omitempty"`
	SweepStart string      `yaml:"sweep_start,omitempty" json:"sweep_start,omitempty"`
	SweepStop  string      `yaml:"sweep_stop,omitempty" json:"sweep_stop,omitempty"`
	SweepStep  string      `yaml:"sweep_step,omitempty" json:"sweep_step,omitempty"`
	Variation  string      `yaml:"variation,omitempty" json:"variation,omitempty"`
	Points     int         `yaml:"points,omitempty" json:"points,omitempty"`
	FStart     string      `yaml:"fstart,omitempty" json:"fstart,omitempty"`
	FStop      string      `yaml:"fstop,omitempty" json:"fstop,omitempty"`
	Probes     []ProbeSpec `yaml:"probes" json:"probes"`
}

type ProbeSpec struct {
	Name   string `yaml:"name" json:"name"`
	Kind   string `yaml:"kind" json:"kind"`
	Target string `yaml:"target" json:"target"`
	Unit   string `yaml:"unit,omitempty" json:"unit,omitempty"`
}

type CheckSpec struct {
	ID           string   `yaml:"id" json:"id"`
	Description  string   `yaml:"description" json:"description"`
	Analysis     string   `yaml:"analysis" json:"analysis"`
	Probe        string   `yaml:"probe" json:"probe"`
	Metric       string   `yaml:"metric" json:"metric"`
	Unit         string   `yaml:"unit,omitempty" json:"unit,omitempty"`
	Min          *float64 `yaml:"min,omitempty" json:"min,omitempty"`
	Max          *float64 `yaml:"max,omitempty" json:"max,omitempty"`
	Target       *float64 `yaml:"target,omitempty" json:"target,omitempty"`
	TolerancePct *float64 `yaml:"tolerance_pct,omitempty" json:"tolerance_pct,omitempty"`
}

// SimResult holds structured, deterministic metrics and assertion evaluations from ngspice.
type SimResult struct {
	SchemaVersion string           `json:"schema_version"`
	Testbench     Metadata         `json:"testbench"`
	Schematic     Metadata         `json:"schematic"`
	Simulator     string           `json:"simulator"`
	Passed        bool             `json:"passed"`
	Analyses      []AnalysisResult `json:"analyses"`
	Checks        []CheckResult    `json:"checks"`
}

type AnalysisResult struct {
	ID          string                  `json:"id"`
	Type        string                  `json:"type"`
	SampleCount int                     `json:"sample_count"`
	Metrics     map[string]ProbeMetrics `json:"metrics"`
}

type ProbeMetrics struct {
	Kind         string   `json:"kind"`
	Target       string   `json:"target"`
	Unit         string   `json:"unit"`
	DC           *float64 `json:"dc,omitempty"`
	Initial      *float64 `json:"initial,omitempty"`
	Final        *float64 `json:"final,omitempty"`
	Mean         *float64 `json:"mean,omitempty"`
	Min          *float64 `json:"min,omitempty"`
	Max          *float64 `json:"max,omitempty"`
	SteadyMean   *float64 `json:"steady_mean,omitempty"`
	RipplePP     *float64 `json:"ripple_pp,omitempty"`
	OvershootPct *float64 `json:"overshoot_pct,omitempty"`
	RiseTimeS    *float64 `json:"rise_time_s,omitempty"`
}

type CheckResult struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Analysis    string   `json:"analysis"`
	Probe       string   `json:"probe"`
	Metric      string   `json:"metric"`
	Unit        string   `json:"unit"`
	Measured    float64  `json:"measured"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Target      *float64 `json:"target,omitempty"`
	Margin      float64  `json:"margin"`
	Passed      bool     `json:"passed"`
}

// WaveformSeries holds parsed ngspice sweep/transient data for plotting.
type WaveformSeries struct {
	AnalysisID   string    `json:"analysis_id"`
	AnalysisType string    `json:"analysis_type"`
	XLabel       string    `json:"x_label"`
	XUnit        string    `json:"x_unit"`
	X            []float64 `json:"x"`
	Traces       []Trace   `json:"traces"`
}

type Trace struct {
	Name   string    `json:"name"`
	Kind   string    `json:"kind"`
	Target string    `json:"target"`
	Unit   string    `json:"unit"`
	Values []float64 `json:"values"`
}

// RoutedBoard is the canonical physical PCB layout output of Stage 4 placement/routing.
type RoutedBoard struct {
	SchemaVersion      string              `json:"schema_version"`
	Metadata           Metadata            `json:"metadata"`
	Layers             int                 `json:"layers"`
	ThicknessMM        float64             `json:"thickness_mm"`
	DesignDate         string              `json:"design_date,omitempty"`
	AssemblyPreference string              `json:"assembly_preference,omitempty"`
	Outline            OutlineSpec         `json:"outline_mm"`
	DesignRules        DesignRulesSpec     `json:"design_rules"`
	NetClasses         []NetClassSpec      `json:"net_classes,omitempty"`
	NetVoltages        map[string]float64  `json:"net_voltages,omitempty"`
	Zones              []ZoneSpec          `json:"zones,omitempty"`
	Keepouts           []KeepoutSpec       `json:"keepouts,omitempty"`
	MountingHoles      []BoardMountingHole `json:"mounting_holes,omitempty"`
	CopperPours        []CopperPourRect    `json:"copper_pours,omitempty"`
	HVIsolationBoxes   []HVIsolationBox    `json:"hv_isolation_boxes,omitempty"`
	Footprints         []PlacedFootprint   `json:"footprints"`
	Tracks             []TrackSegment      `json:"tracks"`
	Vias               []Via               `json:"vias"`
	Stats              BoardStats          `json:"stats"`
}

type BoardMountingHole struct {
	Name        string  `json:"name"`
	Size        string  `json:"size"`
	XMM         float64 `json:"x_mm"`
	YMM         float64 `json:"y_mm"`
	DrillMM     float64 `json:"drill_mm"`
	ClearanceMM float64 `json:"clearance_mm"`
	Plated      bool    `json:"plated"`
}

type CopperPourRect struct {
	Zone  string  `json:"zone"`
	Layer string  `json:"layer"`
	Net   string  `json:"net"`
	X1MM  float64 `json:"x1_mm"`
	Y1MM  float64 `json:"y1_mm"`
	X2MM  float64 `json:"x2_mm"`
	Y2MM  float64 `json:"y2_mm"`
}

type HVIsolationBox struct {
	Net         string  `json:"net"`
	VoltageV    float64 `json:"voltage_v"`
	ClearanceMM float64 `json:"clearance_mm"`
	X1MM        float64 `json:"x1_mm"`
	Y1MM        float64 `json:"y1_mm"`
	X2MM        float64 `json:"x2_mm"`
	Y2MM        float64 `json:"y2_mm"`
}

type PlacedFootprint struct {
	Ref         string            `json:"ref"`
	Component   string            `json:"component"`
	Category    string            `json:"category,omitempty"`
	SymbolKind  string            `json:"symbol_kind,omitempty"`
	Value       string            `json:"value,omitempty"`
	Footprint   string            `json:"footprint"`
	MPN         string            `json:"mpn,omitempty"`
	DNP         bool              `json:"dnp,omitempty"`
	XMM         float64           `json:"x_mm"`
	YMM         float64           `json:"y_mm"`
	RotationDeg float64           `json:"rotation_deg"`
	Side        string            `json:"side"`
	Locked      bool              `json:"locked,omitempty"`
	CourtyardMM CourtyardSpec     `json:"courtyard_mm"`
	PinNames    map[string]string `json:"pin_names,omitempty"`
	Mechanical  *MechanicalSpec   `json:"mechanical,omitempty"`
	Pads        []BoardPad        `json:"pads"`
}

type BoardPad struct {
	Number      string   `json:"number"`
	Pin         string   `json:"pin"`
	Net         string   `json:"net,omitempty"`
	XMM         float64  `json:"x_mm"`
	YMM         float64  `json:"y_mm"`
	WidthMM     float64  `json:"width_mm"`
	HeightMM    float64  `json:"height_mm"`
	Shape       string   `json:"shape"`
	DrillMM     *float64 `json:"drill_mm,omitempty"`
	ThroughHole bool     `json:"through_hole,omitempty"`
	Layer       string   `json:"layer"`
}

type TrackSegment struct {
	Net     string  `json:"net"`
	Layer   string  `json:"layer"`
	WidthMM float64 `json:"width_mm"`
	X1MM    float64 `json:"x1_mm"`
	Y1MM    float64 `json:"y1_mm"`
	X2MM    float64 `json:"x2_mm"`
	Y2MM    float64 `json:"y2_mm"`
}

type Via struct {
	Net        string  `json:"net"`
	XMM        float64 `json:"x_mm"`
	YMM        float64 `json:"y_mm"`
	DrillMM    float64 `json:"drill_mm"`
	DiameterMM float64 `json:"diameter_mm"`
	FromLayer  string  `json:"from_layer"`
	ToLayer    string  `json:"to_layer"`
}

type BoardStats struct {
	FootprintCount     int      `json:"footprint_count"`
	PadCount           int      `json:"pad_count"`
	TrackCount         int      `json:"track_count"`
	ViaCount           int      `json:"via_count"`
	TotalTraceLengthMM float64  `json:"total_trace_length_mm"`
	UnroutedNets       []string `json:"unrouted_nets,omitempty"`
	BoardAreaMM2       float64  `json:"board_area_mm2"`
	CourtyardAreaMM2   float64  `json:"courtyard_area_mm2"`
	UtilizationPct     float64  `json:"utilization_pct"`
}

// MechanicalSummary holds physical envelope and enclosure cutout documentation for CAD/3D export.
type MechanicalSummary struct {
	SchemaVersion  string              `json:"schema_version"`
	BoardName      string              `json:"board_name"`
	Revision       string              `json:"revision,omitempty"`
	DesignDate     string              `json:"design_date,omitempty"`
	BoardWidthMM   float64             `json:"board_width_mm"`
	BoardHeightMM  float64             `json:"board_height_mm"`
	BoardThickMM   float64             `json:"board_thickness_mm"`
	MaxTopHeightMM float64             `json:"max_top_height_mm"`
	MaxBotDepthMM  float64             `json:"max_bottom_depth_mm"`
	TotalHeightMM  float64             `json:"total_height_mm"`
	MountingHoles  []BoardMountingHole `json:"mounting_holes,omitempty"`
	Openings       []EnclosureOpening  `json:"openings,omitempty"`
	STLFiles       []STLArtifact       `json:"stl_files"`
}

type EnclosureOpening struct {
	Ref         string  `json:"ref"`
	Component   string  `json:"component"`
	Kind        string  `json:"kind"`
	Face        string  `json:"face"`
	CenterXMM   float64 `json:"center_x_mm"`
	CenterYMM   float64 `json:"center_y_mm"`
	CenterZMM   float64 `json:"center_z_mm"`
	WidthMM     float64 `json:"width_mm"`
	HeightMM    float64 `json:"height_mm"`
	ClearanceMM float64 `json:"clearance_mm"`
	Notes       string  `json:"notes,omitempty"`
}

type STLArtifact struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Triangles   int    `json:"triangles"`
	Description string `json:"description"`
}
