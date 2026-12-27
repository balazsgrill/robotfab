package diag

import "sort"

// Severity classifies a diagnostic finding.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Location pinpoints where a diagnostic occurred.
type Location struct {
	File      string `json:"file,omitempty"`
	Component string `json:"component,omitempty"`
	Pin       string `json:"pin,omitempty"`
	Net       string `json:"net,omitempty"`
	Field     string `json:"field,omitempty"`
}

// Diagnostic represents a single structured finding from validation,
// compilation, ERC, rendering, or export tools.
type Diagnostic struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Location Location `json:"location,omitempty"`
	Hint     string   `json:"hint,omitempty"`
}

// Artifact describes a generated output file.
type Artifact struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// Envelope is the canonical JSON output returned by every CLI subcommand and
// MCP tool call.
type Envelope struct {
	OK          bool         `json:"ok"`
	Command     string       `json:"command"`
	Version     string       `json:"version"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Data        any          `json:"data,omitempty"`
	Artifacts   []Artifact   `json:"artifacts,omitempty"`
}

func severityRank(s Severity) int {
	switch s {
	case SeverityError:
		return 0
	case SeverityWarning:
		return 1
	case SeverityInfo:
		return 2
	default:
		return 3
	}
}

// SortDiagnostics orders diagnostics deterministically for reproducible output.
func SortDiagnostics(ds []Diagnostic) {
	sort.SliceStable(ds, func(i, j int) bool {
		ri, rj := severityRank(ds[i].Severity), severityRank(ds[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if ds[i].Code != ds[j].Code {
			return ds[i].Code < ds[j].Code
		}
		if ds[i].Location.File != ds[j].Location.File {
			return ds[i].Location.File < ds[j].Location.File
		}
		if ds[i].Location.Component != ds[j].Location.Component {
			return ds[i].Location.Component < ds[j].Location.Component
		}
		if ds[i].Location.Pin != ds[j].Location.Pin {
			return ds[i].Location.Pin < ds[j].Location.Pin
		}
		if ds[i].Location.Net != ds[j].Location.Net {
			return ds[i].Location.Net < ds[j].Location.Net
		}
		if ds[i].Location.Field != ds[j].Location.Field {
			return ds[i].Location.Field < ds[j].Location.Field
		}
		return ds[i].Message < ds[j].Message
	})
}

// HasErrors reports whether any diagnostic has error severity.
func HasErrors(ds []Diagnostic) bool {
	for _, d := range ds {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Counts returns (errors, warnings, infos).
func Counts(ds []Diagnostic) (errs, warns, infos int) {
	for _, d := range ds {
		switch d.Severity {
		case SeverityError:
			errs++
		case SeverityWarning:
			warns++
		case SeverityInfo:
			infos++
		}
	}
	return errs, warns, infos
}
