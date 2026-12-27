package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/schemas"
)

var (
	compileOnce sync.Once
	compileErr  error
	compiled    map[string]*jsonschema.Schema
)

var kindToSchemaFile = map[string]string{
	"component": "v0.1/component.schema.json",
	"schematic": "v0.1/schematic.schema.json",
	"board":     "v0.1/board.schema.json",
	"testbench": "v0.1/testbench.schema.json",
}

func loadSchemas() (map[string]*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		compiler := jsonschema.NewCompiler()
		compiler.Draft = jsonschema.Draft2020

		compiled = make(map[string]*jsonschema.Schema, len(kindToSchemaFile))
		for kind, relPath := range kindToSchemaFile {
			raw, err := schemas.FS.ReadFile(relPath)
			if err != nil {
				compileErr = fmt.Errorf("read embedded schema %s: %w", relPath, err)
				return
			}
			url := "https://robotfab.dev/schemas/" + relPath
			if err := compiler.AddResource(url, bytes.NewReader(raw)); err != nil {
				compileErr = fmt.Errorf("add schema resource %s: %w", relPath, err)
				return
			}
			s, err := compiler.Compile(url)
			if err != nil {
				compileErr = fmt.Errorf("compile schema %s: %w", relPath, err)
				return
			}
			compiled[kind] = s
		}
	})
	return compiled, compileErr
}

// NormalizeYAML converts yaml.v3 decoded structures into strict JSON-typed values
// suitable for JSON Schema validation.
func NormalizeYAML(v any) (any, error) {
	norm := convertMaps(v)
	b, err := json.Marshal(norm)
	if err != nil {
		return nil, err
	}
	var out any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func convertMaps(v any) any {
	switch t := v.(type) {
	case map[any]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[fmt.Sprint(k)] = convertMaps(val)
		}
		return m
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[k] = convertMaps(val)
		}
		return m
	case []any:
		arr := make([]any, len(t))
		for i, val := range t {
			arr[i] = convertMaps(val)
		}
		return arr
	default:
		return v
	}
}

// ValidateFile reads a YAML file and validates it against the appropriate v0.1 JSON Schema.
func ValidateFile(path string, expectedKind string) (string, []diag.Diagnostic, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("read %s: %w", path, err)
	}
	return ValidateBytes(data, path, expectedKind)
}

// ValidateBytes validates raw YAML bytes against the appropriate v0.1 JSON Schema.
// If expectedKind is "" or "auto", the manifest's `kind` field is inspected.
func ValidateBytes(data []byte, source string, expectedKind string) (string, []diag.Diagnostic, error) {
	schemasMap, err := loadSchemas()
	if err != nil {
		return "", nil, err
	}

	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", []diag.Diagnostic{{
			Code:     "SCHEMA001",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("invalid YAML syntax: %v", err),
			Location: diag.Location{File: source},
		}}, nil
	}

	norm, err := NormalizeYAML(raw)
	if err != nil {
		return "", []diag.Diagnostic{{
			Code:     "SCHEMA001",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to normalize YAML to JSON types: %v", err),
			Location: diag.Location{File: source},
		}}, nil
	}

	obj, ok := norm.(map[string]any)
	if !ok {
		return "", []diag.Diagnostic{{
			Code:     "SCHEMA001",
			Severity: diag.SeverityError,
			Message:  "manifest root must be a YAML mapping/object",
			Location: diag.Location{File: source},
		}}, nil
	}

	docKind, _ := obj["kind"].(string)
	targetKind := strings.ToLower(strings.TrimSpace(expectedKind))
	if targetKind == "" || targetKind == "auto" {
		targetKind = strings.ToLower(strings.TrimSpace(docKind))
	}

	if targetKind == "" {
		return "", []diag.Diagnostic{{
			Code:     "SCHEMA002",
			Severity: diag.SeverityError,
			Message:  "missing required field 'kind' (expected Component, Schematic, Board, or Testbench)",
			Location: diag.Location{File: source, Field: "/kind"},
		}}, nil
	}

	s, ok := schemasMap[targetKind]
	if !ok {
		return docKind, []diag.Diagnostic{{
			Code:     "SCHEMA002",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("unsupported manifest kind %q (expected Component, Schematic, Board, or Testbench)", targetKind),
			Location: diag.Location{File: source, Field: "/kind"},
		}}, nil
	}

	if err := s.Validate(norm); err != nil {
		if ve, ok := err.(*jsonschema.ValidationError); ok {
			var diags []diag.Diagnostic
			flattenValidationError(ve, source, &diags)
			diag.SortDiagnostics(diags)
			return canonicalKind(targetKind), diags, nil
		}
		return canonicalKind(targetKind), []diag.Diagnostic{{
			Code:     "SCHEMA001",
			Severity: diag.SeverityError,
			Message:  err.Error(),
			Location: diag.Location{File: source},
		}}, nil
	}

	return canonicalKind(targetKind), nil, nil
}

func canonicalKind(k string) string {
	switch k {
	case "component":
		return "Component"
	case "schematic":
		return "Schematic"
	case "board":
		return "Board"
	case "testbench":
		return "Testbench"
	default:
		return k
	}
}

func flattenValidationError(ve *jsonschema.ValidationError, source string, out *[]diag.Diagnostic) {
	if len(ve.Causes) == 0 {
		field := ve.InstanceLocation
		if field == "" {
			field = "/"
		}
		*out = append(*out, diag.Diagnostic{
			Code:     "SCHEMA001",
			Severity: diag.SeverityError,
			Message:  ve.Message,
			Location: diag.Location{
				File:  source,
				Field: field,
			},
		})
		return
	}
	for _, cause := range ve.Causes {
		flattenValidationError(cause, source, out)
	}
}
