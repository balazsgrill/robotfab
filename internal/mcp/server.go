package mcp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/robotfab/robotfab/internal/cli"
	"github.com/robotfab/robotfab/internal/model"
)

const protocolVersion = "2024-11-05"

// Server implements a zero-dependency JSON-RPC 2.0 MCP server over stdio.
type Server struct {
	reader *bufio.Reader
	out    io.Writer
}

// NewServer constructs a stdio MCP server reading newline-delimited JSON-RPC
// requests from in and writing single-line JSON-RPC responses to out.
func NewServer(in io.Reader, out io.Writer) *Server {
	return &Server{
		reader: bufio.NewReader(in),
		out:    out,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve processes requests sequentially until EOF.
func (s *Server) Serve() error {
	for {
		line, err := s.reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				s.handleLine([]byte(trimmed))
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) handleLine(data []byte) {
	var req rpcRequest
	if err := json.Unmarshal(data, &req); err != nil {
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}

	// JSON-RPC notifications omit `id` and must never receive a response.
	if len(req.ID) == 0 {
		return
	}

	switch req.Method {
	case "initialize":
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "robotfab",
					"version": model.Version,
				},
			},
		})

	case "ping":
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})

	case "tools/list":
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": toolDefinitions(),
			},
		})

	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.writeResponse(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid params: " + err.Error()},
			})
			return
		}
		res := callTool(params.Name, params.Arguments)
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		})

	default:
		s.writeResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		})
	}
}

func (s *Server) writeResponse(resp rpcResponse) {
	b, _ := json.Marshal(resp)
	_, _ = fmt.Fprintf(s.out, "%s\n", b)
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "validate_schema",
			"description": "Validate a robotfab Component, Schematic, or Board YAML manifest against v0.1 JSON Schema.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Path to the YAML manifest"},
					"kind": map[string]any{"type": "string", "enum": []string{"auto", "component", "schematic", "board", "testbench"}, "description": "Optional expected manifest kind"},
				},
			},
		},
		{
			"name":        "component_inspect",
			"description": "Validate and sanity-check a Component YAML manifest, optionally rendering its pinout SVG.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Component YAML manifest"},
					"out_svg": map[string]any{"type": "string", "description": "Optional output path for pinout SVG"},
				},
			},
		},
		{
			"name":        "schematic_compile",
			"description": "Compile a Schematic YAML manifest into a deterministic netlist JSON and optional BOM CSV.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":        map[string]any{"type": "string", "description": "Path to the Schematic YAML manifest"},
					"lib_dirs":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Additional component library directories"},
					"out_netlist": map[string]any{"type": "string", "description": "Optional output path for compiled netlist JSON"},
					"out_bom":     map[string]any{"type": "string", "description": "Optional output path for preliminary BOM CSV"},
				},
			},
		},
		{
			"name":        "schematic_erc",
			"description": "Compile a Schematic YAML manifest and run deterministic Electrical Rules Checks (ERC001-ERC012).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":     map[string]any{"type": "string", "description": "Path to the Schematic YAML manifest"},
					"lib_dirs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Additional component library directories"},
				},
			},
		},
		{
			"name":        "schematic_render",
			"description": "Compile, run ERC, and render an auto-laid-out SVG schematic diagram.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path", "out_svg"},
				"properties": map[string]any{
					"path":     map[string]any{"type": "string", "description": "Path to the Schematic YAML manifest"},
					"out_svg":  map[string]any{"type": "string", "description": "Output path for schematic SVG"},
					"lib_dirs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Additional component library directories"},
				},
			},
		},
		{
			"name":        "sim_netlist",
			"description": "Generate a self-contained deterministic ngspice deck from a Testbench YAML manifest.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Testbench YAML manifest"},
					"out_cir": map[string]any{"type": "string", "description": "Optional output path for deck.cir"},
				},
			},
		},
		{
			"name":        "sim_run",
			"description": "Run headless ngspice simulation for a Testbench YAML manifest, returning metrics, assertion margins, and optional waveform SVGs.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Testbench YAML manifest"},
					"out_dir": map[string]any{"type": "string", "description": "Optional output directory for deck.cir, metrics.json, and waveforms/*.svg"},
					"ngspice": map[string]any{"type": "string", "description": "Optional ngspice binary path"},
				},
			},
		},
		{
			"name":        "pcb_layout",
			"description": "Place and route a Board YAML manifest (or import a Specctra SES), run DRC, and optionally write layout JSON, DSN, DRC JSON, and PCB layer SVGs.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Board YAML manifest"},
					"out_dir": map[string]any{"type": "string", "description": "Optional output directory"},
					"ses":     map[string]any{"type": "string", "description": "Optional Specctra .ses file to import"},
				},
			},
		},
		{
			"name":        "pcb_drc",
			"description": "Run deterministic geometric and connectivity DRC (DRC001-DRC009) on a Board YAML manifest.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Path to the Board YAML manifest"},
				},
			},
		},
		{
			"name":        "pcb_export",
			"description": "Place, route, DRC-check, and export RS-274X Gerbers, Excellon drill, CPL, BOM, checklist, DSN, and PCB layer SVGs.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path", "out_dir"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Board YAML manifest"},
					"out_dir": map[string]any{"type": "string", "description": "Output directory for fab package"},
					"ses":     map[string]any{"type": "string", "description": "Optional Specctra .ses file to import"},
				},
			},
		},
		{
			"name":        "pcb_mech",
			"description": "Generate physical enclosure documentation and 3D ASCII STL meshes (board with mounting holes, screws/standoffs, components, enclosure cutout volumes, combined assembly) plus mechanical_drawing.svg.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path", "out_dir"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to the Board YAML manifest"},
					"out_dir": map[string]any{"type": "string", "description": "Output directory for mech/ STLs and docs"},
				},
			},
		},
		{
			"name":        "project_build",
			"description": "Run the unified schematic + optional SPICE + optional PCB build pipeline and generate the complete human review bundle.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"path", "out_dir"},
				"properties": map[string]any{
					"path":      map[string]any{"type": "string", "description": "Path to the Schematic YAML manifest"},
					"out_dir":   map[string]any{"type": "string", "description": "Output directory for generated artifacts"},
					"lib_dirs":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Additional component library directories"},
					"testbench": map[string]any{"type": "string", "description": "Optional Testbench YAML manifest to run ngspice verification"},
					"board":     map[string]any{"type": "string", "description": "Optional Board YAML manifest to run PCB layout, DRC, and fab export"},
				},
			},
		},
	}
}

func callTool(name string, args map[string]any) map[string]any {
	str := func(k string) string {
		if args == nil {
			return ""
		}
		v, _ := args[k].(string)
		return v
	}
	strSlice := func(k string) []string {
		if args == nil {
			return nil
		}
		raw, ok := args[k].([]any)
		if !ok {
			return nil
		}
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}

	toolErr := func(msg string) map[string]any {
		return map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": msg}},
		}
	}

	var (
		res any
		err error
	)

	switch name {
	case "validate_schema":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		kind := str("kind")
		if kind == "" {
			kind = "auto"
		}
		res, err = cli.Validate(p, kind)

	case "component_inspect":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.ComponentInspect(p, str("out_svg"))

	case "schematic_compile":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.SchematicCompile(p, strSlice("lib_dirs"), str("out_netlist"), str("out_bom"))

	case "schematic_erc":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.SchematicERC(p, strSlice("lib_dirs"))

	case "schematic_render":
		p, out := str("path"), str("out_svg")
		if p == "" || out == "" {
			return toolErr("missing required arguments: path and out_svg")
		}
		res, err = cli.SchematicRender(p, strSlice("lib_dirs"), out)

	case "sim_netlist":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.SimNetlist(p, str("out_cir"))

	case "sim_run":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.SimRun(p, str("out_dir"), str("ngspice"))

	case "pcb_layout":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.PCBLayout(p, str("out_dir"), str("ses"))

	case "pcb_drc":
		p := str("path")
		if p == "" {
			return toolErr("missing required argument: path")
		}
		res, err = cli.PCBDRC(p)

	case "pcb_export":
		p, out := str("path"), str("out_dir")
		if p == "" || out == "" {
			return toolErr("missing required arguments: path and out_dir")
		}
		res, err = cli.PCBExport(p, out, str("ses"))

	case "pcb_mech":
		p, out := str("path"), str("out_dir")
		if p == "" || out == "" {
			return toolErr("missing required arguments: path and out_dir")
		}
		res, err = cli.PCBMech(p, out)

	case "project_build":
		p, out := str("path"), str("out_dir")
		if p == "" || out == "" {
			return toolErr("missing required arguments: path and out_dir")
		}
		res, err = cli.ProjectBuildWithOptions(p, strSlice("lib_dirs"), out, str("testbench"), str("ngspice"), str("board"))

	default:
		return toolErr(fmt.Sprintf("unknown tool: %s", name))
	}

	if err != nil {
		return toolErr(err.Error())
	}

	payload, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return toolErr(err.Error())
	}
	return map[string]any{
		"isError": false,
		"content": []map[string]any{{"type": "text", "text": string(payload)}},
	}
}
