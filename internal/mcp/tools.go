package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// Tool 是一个 MCP 工具：名字、说明、完整 JSON Schema，以及执行函数。
//
// Call 返回的值会被编成紧凑 JSON 放进一个 text content block，
// 因此智能体拿到的就是 bridge 原语的原始结构，而不是二次包装的字符串。
type Tool struct {
	Name        string                                                       `json:"name"`
	Description string                                                       `json:"description"`
	InputSchema json.RawMessage                                              `json:"inputSchema"`
	Call        func(ctx context.Context, args json.RawMessage) (any, error) `json:"-"`
}

// 工具名。与 bridge 的方法一一对应，方便人机对照。
const (
	ToolPing        = "wishframe_ping"
	ToolSummary     = "wishframe_summary"
	ToolTree        = "wishframe_tree"
	ToolInspect     = "wishframe_inspect"
	ToolDiff        = "wishframe_diff"
	ToolPatch       = "wishframe_patch"
	ToolSave        = "wishframe_save"
	ToolAnnotations = "wishframe_annotations"
	ToolCheck       = "wishframe_check"
	ToolSnapshot    = "wishframe_snapshot"
	ToolSchema      = "wishframe_schema"
	ToolSearch      = "wishframe_search"
	ToolUndo        = "wishframe_undo"
	ToolRedo        = "wishframe_redo"
	ToolKitList     = "wishframe_kit_list"
	ToolKitStamp    = "wishframe_kit_stamp"
	ToolKitSave     = "wishframe_kit_save"
	ToolFlow        = "wishframe_flow"
)

// ToolNames 按定义顺序列出全部工具名。
var ToolNames = []string{
	ToolPing, ToolSummary, ToolTree, ToolInspect, ToolDiff, ToolPatch, ToolSave,
	ToolAnnotations, ToolCheck, ToolSnapshot, ToolSchema,
	// 三个 M-02 新增工具排在末尾，与 defineTools 的顺序保持一致。
	ToolSearch, ToolUndo, ToolRedo,
	// M5.5 自定义控件集。
	ToolKitList, ToolKitStamp, ToolKitSave,
	// M5.5 Wave 2：页面流转图。
	ToolFlow,
}

// 空对象的 JSON Schema（ping / summary 不需要参数）。
const emptySchema = `{"type":"object","properties":{},"additionalProperties":false}`

func (s *Server) defineTools() []Tool {
	return []Tool{
		{
			Name: ToolPing,
			Description: "Ping the running Wishframe GUI. Returns the pid, the current revision " +
				"and the file being edited.",
			InputSchema: json.RawMessage(emptySchema),
			Call:        s.toolPing,
		},
		{
			Name: ToolSummary,
			Description: "Read a compact document overview: revision, pages with viewports and " +
				"their dynamic states (name, text, visible whitelist, active flag), node and " +
				"annotation counts and unresolved annotations. Start here.",
			InputSchema: json.RawMessage(emptySchema),
			Call:        s.toolSummary,
		},
		{
			Name: ToolTree,
			Description: "Export a page's semantic node tree: ids, names, kinds, declarative rects, " +
				"a derived spatial hint such as top-bar or left-sidebar (computed from the real " +
				"layout, so auto-layout and percentage placement are described correctly), the " +
				"computed rect when it differs from the declared one, the declared layout mode, " +
				"and annotation counts.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"page": {
						"type": "string",
						"description": "Page id or name. Defaults to the first page."
					},
					"depth": {
						"type": "integer",
						"description": "Keep only this many levels below the root: 0 returns the root alone, 1 the root and its direct children. Omit for the whole tree.",
						"minimum": 0
					},
					"kind": {
						"type": "string",
						"description": "Keep only nodes of this kind (container, card, button, table ...). Paths to matching descendants are kept so the tree stays navigable."
					},
					"query": {
						"type": "string",
						"description": "Deprecated in favor of wishframe_search: search text instead of returning the tree (case-insensitive substring over name, label, text, placeholder, items). Returns the same hits; without \"page\" it searches every page."
					}
				},
				"additionalProperties": false
			}`),
			Call: s.toolTree,
		},
		{
			Name: ToolInspect,
			Description: "Inspect one node by name or id: full rect, parent, placement, props, " +
				"annotations, plus the computed rect when auto layout or percentage placement " +
				"puts it somewhere else than its declarative rect. Also returns the node's " +
				"dynamic states (name, text, visible whitelist) and which one is active, so " +
				"states written by set_state can be read back. page defaults to all pages: a " +
				"target found on several pages is an error listing the candidates.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"target": {
						"type": "string",
						"description": "Node id (n_0007) or semantic name (sidebar_tree)."
					},
					"page": {
						"type": "string",
						"description": "Page id or name to search in. Defaults to all pages."
					}
				},
				"required": ["target"],
				"additionalProperties": false
			}`),
			Call: s.toolInspect,
		},
		{
			Name: ToolDiff,
			Description: "Read what changed since a revision: moves, resizes, renames, added and " +
				"removed nodes and annotation updates. Cheap to poll.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"since_revision": {
						"type": "integer",
						"description": "The revision the client last saw.",
						"minimum": 0
					}
				},
				"required": ["since_revision"],
				"additionalProperties": false
			}`),
			Call: s.toolDiff,
		},
		{
			Name: ToolPatch,
			Description: "Apply a batch of node and document operations atomically as one agent " +
				"transaction: nodes (add_node, move_resize, rename, update_props, reparent, " +
				"delete_node), dynamic states (set_state), annotations, and document lifecycle " +
				"(update_document, add_page, rename_page, delete_page, set_viewport, " +
				"update_layout). The whole batch either lands or rolls back. Call " +
				"wishframe_schema for every field and every op shape; add_node ids may be " +
				"omitted and are generated as n_XXXX. Set dry_run to preview the batch " +
				"without touching the document, and check to attach a geometry report for " +
				"the affected pages.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"summary": {
						"type": "string",
						"description": "One line shown in the GUI undo history."
					},
					"page_id": {
						"type": "string",
						"description": "Default page for ops that omit their own page_id."
					},
					"dry_run": {
						"type": "boolean",
						"description": "Preview only: run the batch on a copy, write nothing and skip autosave. The result reports valid plus the event the batch would produce."
					},
					"check": {
						"type": "boolean",
						"description": "After applying (or previewing) the batch, check the affected pages and return the geometry report."
					},
					"ops": {
						"type": "array",
						"description": "Operations, applied atomically. add_node creates a node (kind: container, split_pane, tabs, modal, card, button, input, textarea, checkbox, toggle, select, segmented, slider, text, toolbar, statusbar, breadcrumb, list, table, tree, placeholder). update_props edits props, layout (mode free/row/column/grid plus gap, padding, align, justify, clip) or placement (position flow/overlay, w_mode/h_mode fixed/fill/percent, w_pct/h_pct, weight, min/max, anchor, x_pct/y_pct, offset_x/offset_y); set clear_placement to true to remove a placement.",
						"items": {
							"type": "object",
							"properties": {
								"type": {
									"type": "string",
									"enum": [
										"add_node", "move_resize", "rename", "update_props", "reparent",
										"delete_node", "set_state", "add_annotation", "resolve_annotation",
										"update_document", "add_page", "rename_page", "delete_page",
										"update_annotation", "delete_annotation",
										"set_viewport", "update_layout"
									]
								},
								"page_id": {"type": "string"},
								"node_id": {"type": "string"},
								"parent_id": {"type": "string"},
								"index": {"type": "integer"},
								"node": {"type": "object", "description": "The node to add (add_node)."},
								"rect": {"type": "object", "description": "Declarative geometry {x,y,w,h} in page-absolute coordinates (move_resize, add_node). Under row/column/grid it is only a layout input; the final rect is abs_rect."},
								"name": {"type": "string", "description": "New semantic name (rename)."},
								"props": {"type": "object", "description": "NodeProps: label, text, placeholder, items, columns, direction, ratio, active_tab, ref, disabled, checked, shape, icon, arrange, active_index, value, min, max, font_size (xs/sm/md/lg/xl), font_weight (normal/medium/bold), column_widths (number[] weights for table columns), column_align (\"left\"/\"center\"/\"right\" per column; empty or missing falls back to left), selected_row (0-based highlighted row; -1 or omitted = none), link_page (id of the page this node jumps to; \"\" clears it). table items use | between cells (\"v2.4.1|已发布|张三\")."},
								"merge": {"type": "boolean", "description": "update_props only: when true, only the props given are overwritten and the rest are kept (default false replaces the whole props object)."},
								"layout": {"type": "object", "description": "Container layout object: mode (free/row/column/grid), gap (float64 px), padding (float64 px, a scalar, not an object), columns (int, grid only), clip (bool), align (start/center/end/stretch), justify (start/center/end/space-between/space-evenly)."},
								"placement": {"type": "object", "description": "Placement: position (flow/overlay), w_mode/h_mode (fixed/fill/percent), w_pct/h_pct, weight, min_w/min_h/max_w/max_h, anchor (top-left ... bottom-right), x_pct/y_pct, offset_x/offset_y."},
								"clear_placement": {"type": "boolean"},
								"state": {"type": "object", "description": "Dynamic state {name, text, visible[], hidden[]} (set_state). visible is a whitelist of visible direct children, hidden a blacklist of hidden ones; the two are mutually exclusive, both must be child ids, and both empty means everything shows."},
								"activate": {"type": "boolean"},
								"remove": {"type": "boolean"},
								"annotation": {"type": "object", "description": "Annotation {target: {node_id} or {page_id,x,y} (an object, not a string), author (recorded as agent when omitted), kind, body, status} (add_annotation)."},
								"annotation_id": {"type": "string", "description": "Target annotation (update_annotation, delete_annotation, resolve_annotation)."},
								"body": {"type": "string", "description": "New annotation body, non-empty (update_annotation)."},
								"kind": {"type": "string", "description": "Annotation kind (update_annotation): intent/behavior/constraint/design_ref/question.", "enum": ["intent", "behavior", "constraint", "design_ref", "question"]},
								"status": {"type": "string", "enum": ["open", "resolved"]},
								"meta": {"type": "object", "description": "Document meta {title (required), description, design_refs[]} (update_document)."},
								"page": {"type": "object", "description": "Page spec {id? (auto), name (required), viewport? {w,h}, root_kind?, root_layout? (a Layout object, e.g. {\"mode\":\"column\",\"gap\":12,\"padding\":16})} (add_page)."},
								"viewport": {"type": "object", "description": "Page viewport {w, h}, both positive (set_viewport)."}
							},
							"required": ["type"]
						}
					}
				},
				"required": ["summary", "ops"],
				"additionalProperties": false
			}`),
			Call: s.toolPatch,
		},
		{
			Name:        ToolSave,
			Description: "Save the document to disk. Omit path to write back to the current file.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"path": {
						"type": "string",
						"description": "Destination path, e.g. docs/prototype.wishframe.json."
					}
				},
				"additionalProperties": false
			}`),
			Call: s.toolSave,
		},
		{
			Name: ToolAnnotations,
			Description: "List annotations, optionally filtered by page (id or name), kind " +
				"(intent/behavior/constraint/design_ref/question) or status (open/resolved). " +
				"Returns id, target, author, kind, body and status for each.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"page": {"type": "string", "description": "Page id or name."},
					"kind": {"type": "string", "enum": ["intent", "behavior", "constraint", "design_ref", "question"]},
					"status": {"type": "string", "enum": ["open", "resolved"]}
				},
				"additionalProperties": false
			}`),
			Call: s.toolAnnotations,
		},
		{
			Name: ToolCheck,
			Description: "Geometric and text health check: sibling overlaps, children outside " +
				"their parent, nodes outside the viewport, text that would clip or not fit, " +
				"captions hidden under children, unknown icons, stale state references and " +
				"broken page links. Always returns the same shape: {revision, pages[], " +
				"errors, warnings}; pass page and pages holds just that one page. " +
				"Pure Go, no GUI needed.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"page": {"type": "string", "description": "Check this page only (pages[] holds one entry)."},
					"pages": {"type": "array", "items": {"type": "string"}, "description": "Check these pages."},
					"all": {"type": "boolean", "description": "Check every page."}
				},
				"additionalProperties": false
			}`),
			Call: s.toolCheck,
		},
		{
			Name: ToolSnapshot,
			Description: "Render a page: format \"svg\" (default) returns a self-contained SVG " +
				"wireframe (pure Go, no GUI needed) with width, height and byte count; " +
				"format \"png\" returns a raster image block, which needs a running Wishframe " +
				"window to rasterize.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"page": {"type": "string", "description": "Page id or name. Defaults to the first page."},
					"annotations": {"type": "boolean", "description": "Draw open-annotation pin badges."},
					"format": {"type": "string", "enum": ["svg", "png"], "description": "svg (default) returns the vector text; png returns a raster image and needs a running Wishframe window (the headless CLI/MCP has no rasterizer and answers with code -32004)."},
					"scale": {"type": "number", "description": "png only: pixel multiplier, 0.5 to 3, default 1."}
				},
				"additionalProperties": false
			}`),
			Call: s.toolSnapshot,
		},
		{
			Name: ToolSchema,
			Description: "Read the writing reference: all 21 node kinds with their prop keys, " +
				"types and enums, the 28 built-in icon names, the layout fields and examples, " +
				"the annotation target rule, the table cell separator, coordinate-space " +
				"conventions, render/check rules, and every transaction op with its field " +
				"shape. Call this before your first patch instead of guessing. The full " +
				"document is 27 KB; if your context is limited, pass section \"overview\" " +
				"first and pull \"kinds\", \"ops\", \"rules\" and \"examples\" only when needed.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"section": {
						"type": "string",
						"enum": ["all", "overview", "kinds", "ops", "rules", "examples"],
						"description": "Slice to return. all (default) is the whole document; overview covers versions, coordinate/id/rect/search rules, layout, placement and icons; kinds covers the 21 node kinds; ops covers the transaction ops; rules covers render_rules, check_rules and annotation kinds; examples covers copy-pasteable snippets."
					}
				},
				"additionalProperties": false
			}`),
			Call: s.toolSchema,
		},
		{
			Name: ToolSearch,
			Description: "Search node text across the document: case-insensitive substring over " +
				"name, label, text, placeholder and items. Returns {query, count, hits[]}; each hit " +
				"carries page_id, node_id, path (root to node), the matched field, the matching text " +
				"and a spatial hint. Omit page to search every page; table items are matched per row. " +
				"Prefer this over wishframe_tree's query parameter.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"query": {"type": "string", "description": "Text to look for (case-insensitive)."},
					"page": {"type": "string", "description": "Limit the search to this page (id or name)."}
				},
				"required": ["query"],
				"additionalProperties": false
			}`),
			Call: s.toolSearch,
		},
		{
			Name: ToolUndo,
			Description: "Step the shared undo stack back once, as the human's Ctrl+Z does. The " +
				"transaction is recorded with author agent so the GUI highlights it. Refused while " +
				"the human has paused agent writes, and unavailable when the stack is empty " +
				"(headless runs keep no history).",
			InputSchema: json.RawMessage(emptySchema),
			Call:        s.toolUndo,
		},
		{
			Name: ToolRedo,
			Description: "Redo the last undone transaction, as the human's Ctrl+Y does (author " +
				"agent). Refused while agent writes are paused; unavailable when the redo stack is " +
				"empty.",
			InputSchema: json.RawMessage(emptySchema),
			Call:        s.toolRedo,
		},
		{
			Name: ToolKitList,
			Description: "List the user's custom control kits (stencils): each kit with its " +
				"stencils' id, name, size and node count. The library lives outside the " +
				"document, so this works offline and for every project. Pass kit_id to " +
				"inspect one kit only.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"kit_id": {"type": "string", "description": "Only this kit. Omit to list every kit."}
				},
				"additionalProperties": false
			}`),
			Call: s.toolKitList,
		},
		{
			Name: ToolKitStamp,
			Description: "Place a custom control (stencil) on the page as one atomic transaction: " +
				"the whole subtree is offset, every node gets a fresh unique id and a page-unique " +
				"name, and one doc.undo reverts the entire group. Omit x/y to let the server pick " +
				"a free spot inside the parent. Works offline (--headless) and against a running GUI.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"stencil_id": {"type": "string", "description": "Stencil id from wishframe_kit_list."},
					"kit_id": {"type": "string", "description": "Kit id; omit to search every kit."},
					"page": {"type": "string", "description": "Target page id or name. Defaults to the only page."},
					"x": {"type": "number", "description": "Left edge in page-absolute coordinates. Omit for a free spot."},
					"y": {"type": "number", "description": "Top edge in page-absolute coordinates."},
					"parent_id": {"type": "string", "description": "Container node to place into. Defaults to the page root."}
				},
				"required": ["stencil_id"],
				"additionalProperties": false
			}`),
			Call: s.toolKitStamp,
		},
		{
			Name: ToolKitSave,
			Description: "Save a group of nodes as a reusable custom control. Either pass page + " +
				"node_ids to extract from the document, or pass nodes to store a subtree you built " +
				"yourself. Coordinates are normalised to the top-left corner and link_page / dynamic " +
				"states are stripped, so the stencil stays valid in other projects.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"name": {"type": "string", "description": "Stencil name (required)."},
					"node_ids": {"type": "array", "items": {"type": "string"}, "description": "Nodes to extract (their subtrees come along)."},
					"nodes": {"type": "array", "items": {"type": "object"}, "description": "Subtrees given directly instead of node_ids."},
					"page": {"type": "string", "description": "Source page for node_ids. Defaults to the only page."},
					"kit_id": {"type": "string", "description": "Target kit id. Defaults to personal."},
					"kit_name": {"type": "string", "description": "Display name when the kit is created."},
					"stencil_id": {"type": "string", "description": "Stencil id; defaults to a slug of the name. Same id overwrites."},
					"description": {"type": "string", "description": "What this control is for."},
					"tags": {"type": "array", "items": {"type": "string"}, "description": "Tags for filtering in the panel."}
				},
				"required": ["name"],
				"additionalProperties": false
			}`),
			Call: s.toolKitSave,
		},
		{
			Name: ToolFlow,
			Description: "Derive the page-flow graph from link_page: pages with in/out degree, " +
				"edges with their trigger text, broken links, entry pages and orphans. Reads no " +
				"extra state (everything comes from props.link_page), so it is cheap and always " +
				"current. format=\"mermaid\" returns a pasteable flowchart LR instead of JSON.",
			InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"page": {"type": "string", "description": "Only edges touching this page. The node list stays complete."},
					"format": {"type": "string", "enum": ["json", "mermaid"], "description": "json (default) or a Mermaid flowchart text."}
				},
				"additionalProperties": false
			}`),
			Call: s.toolFlow,
		},
	}
}

// ── 各工具实现 ──────────────────────────────────────────────────────────────

func (s *Server) toolPing(ctx context.Context, _ json.RawMessage) (any, error) {
	var out bridge.PingResult
	if err := s.caller.Call(ctx, bridge.MethodPing, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolSummary(ctx context.Context, _ json.RawMessage) (any, error) {
	var out document.Summary
	if err := s.caller.Call(ctx, bridge.MethodSummary, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolTree(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Page  string `json:"page"`
		Depth *int   `json:"depth"`
		Kind  string `json:"kind"`
		Query string `json:"query"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	// 搜索模式优先：query 非空时返回命中列表（可跨页），depth/kind 只对树模式有意义。
	if query := strings.TrimSpace(args.Query); query != "" {
		var hits bridge.SearchResult
		if err := s.caller.Call(ctx, bridge.MethodTree,
			bridge.TreeParams{Page: args.Page, Query: query}, &hits); err != nil {
			return nil, err
		}
		return hits, nil
	}
	kind := strings.TrimSpace(args.Kind)
	if kind != "" && !document.NodeKind(kind).Valid() {
		return nil, fmt.Errorf("tree: unknown kind %q", kind)
	}
	if args.Depth != nil && *args.Depth < 0 {
		return nil, fmt.Errorf("tree: depth must be >= 0")
	}
	var out document.TreeNode
	if err := s.caller.Call(ctx, bridge.MethodTree,
		bridge.TreeParams{Page: args.Page}, &out); err != nil {
		return nil, err
	}
	// 过滤与 wf tree 共用 bridge 的实现，语义只有一份。
	if kind != "" {
		out = bridge.FilterTreeKind(out, document.NodeKind(kind))
	}
	if args.Depth != nil {
		out = bridge.TrimTreeDepth(out, *args.Depth)
	}
	return out, nil
}

func (s *Server) toolInspect(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Target string `json:"target"`
		Page   string `json:"page"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Target) == "" {
		return nil, fmt.Errorf("inspect requires \"target\" (a node id or name)")
	}
	var out bridge.InspectResult
	if err := s.caller.Call(ctx, bridge.MethodInspect,
		bridge.InspectParams{Page: args.Page, Target: args.Target}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolDiff(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SinceRevision *int64 `json:"since_revision"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.SinceRevision == nil {
		return nil, fmt.Errorf("diff requires \"since_revision\"")
	}
	var out document.DocumentDiff
	if err := s.caller.Call(ctx, bridge.MethodDiff,
		bridge.DiffParams{SinceRevision: *args.SinceRevision}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolPatch(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Summary   string       `json:"summary"`
		Ops       []command.Op `json:"ops"`
		PageID    string       `json:"page_id"`
		DryRun    bool         `json:"dry_run"`
		WithCheck bool         `json:"check"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Summary) == "" {
		return nil, fmt.Errorf("patch requires \"summary\"")
	}
	if len(args.Ops) == 0 {
		return nil, fmt.Errorf("patch requires at least one op")
	}
	// 顶层 page_id：没有写 page_id 的 op 继承它（与 wf patch 的顶层默认一致）。
	defaultPage := strings.TrimSpace(args.PageID)
	if defaultPage != "" {
		for i := range args.Ops {
			if args.Ops[i].PageID == "" {
				args.Ops[i].PageID = defaultPage
			}
		}
	}
	ids := affectedPages(args.Ops, defaultPage)

	// dry_run：在文档副本上跑一遍，不落盘、不触发自动保存、不进历史栈。
	if args.DryRun {
		var preview bridge.PreviewResult
		if err := s.caller.Call(ctx, bridge.MethodPreview, bridge.PreviewParams{
			Summary: args.Summary, Ops: args.Ops, Check: args.WithCheck,
		}, &preview); err != nil {
			return nil, err
		}
		if !preview.Valid {
			// 预检判定整批会被拒：与真实提交失败**同一个信封**（isError + JSON），
			// 调用方只写一套分支。payload 就是 PreviewResult 本身。
			return nil, &toolError{Payload: preview,
				Err: errors.New(preview.Error)}
		}
		return preview, nil
	}

	var out command.Event
	if err := s.caller.Call(ctx, bridge.MethodApply, bridge.ApplyParams{
		Summary: args.Summary,
		Ops:     args.Ops,
	}, &out); err != nil {
		// 真实提交失败：与 dry_run 的失败同构（dry_run:false + valid:false + error）。
		return nil, &toolError{
			Payload: patchFailure{DryRun: false, Error: err.Error()},
			Err:     err,
		}
	}
	// Headless 模式：事务成功后立刻原子写回磁盘（Live 模式由 GUI 决定何时保存）。
	if s.autosave != nil {
		if err := s.autosave(ctx); err != nil {
			return nil, fmt.Errorf("transaction applied (revision %d) but saving failed: %w", out.Revision, err)
		}
	}
	if !args.WithCheck {
		return out, nil
	}
	check, err := s.checkFor(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("transaction applied (revision %d) but the check failed: %w", out.Revision, err)
	}
	return patchResult{Event: out, Check: check}, nil
}

// patchFailure 是 patch 失败的统一信封。
//
// 两种模式（dry_run 真/假）失败时都回同一组键：dry_run、valid=false、error。
// dry_run 的失败还带 revision 与预检事件（见 PreviewResult），这里只保证
// "同一组键都在"，调用方因此不必写两套错误处理。
type patchFailure struct {
	DryRun bool   `json:"dry_run"`
	Valid  bool   `json:"valid"`
	Error  string `json:"error"`
}

// patchResult 是带体检的 patch 结果：与 CLI 的 `wf patch --check` 同构。
type patchResult struct {
	Event command.Event     `json:"event"`
	Check document.CheckSet `json:"check"`
}

// MarshalJSON 让事件字段与不带体检时保持一致（event 内联，check 附加）。
func (r patchResult) MarshalJSON() ([]byte, error) {
	payload := struct {
		command.Event
		Check document.CheckSet `json:"check"`
	}{Event: r.Event, Check: r.Check}
	return json.Marshal(payload)
}

// checkFor 对若干页面做体检并归一化成集合（单页也包成集合，形状稳定）。
func (s *Server) checkFor(ctx context.Context, ids []string) (document.CheckSet, error) {
	var raw json.RawMessage
	if err := s.caller.Call(ctx, bridge.MethodCheck, bridge.CheckParams{
		Pages: ids, All: len(ids) == 0,
	}, &raw); err != nil {
		return document.CheckSet{}, err
	}
	return bridge.CheckResult(raw)
}

// affectedPages 与 CLI 的 affectedPages 同一语义：op 的 page_id，以及
// add_page 新建页面的名字（后续 op 可能已经用这个名字指代它）。
func affectedPages(ops []command.Op, defaultPage string) []string {
	ids := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	add(defaultPage)
	for _, op := range ops {
		add(op.PageID)
		if op.Type == command.OpAddPage && op.Page != nil {
			add(op.Page.Name)
		}
	}
	return ids
}

// toolSearch 按文字搜索节点（跨页，可限定单页）。
func (s *Server) toolSearch(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Query string `json:"query"`
		Page  string `json:"page"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("search requires \"query\"")
	}
	var out bridge.SearchResult
	if err := s.caller.Call(ctx, bridge.MethodSearch,
		bridge.SearchParams{Page: args.Page, Query: args.Query}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// toolUndo / toolRedo 走共享撤销栈；成功后同样触发 Autosave。
func (s *Server) toolUndo(ctx context.Context, _ json.RawMessage) (any, error) {
	return s.history(ctx, bridge.MethodUndo)
}

func (s *Server) toolRedo(ctx context.Context, _ json.RawMessage) (any, error) {
	return s.history(ctx, bridge.MethodRedo)
}

func (s *Server) history(ctx context.Context, method string) (any, error) {
	var out command.Event
	if err := s.caller.Call(ctx, method, nil, &out); err != nil {
		return nil, err
	}
	if s.autosave != nil {
		if err := s.autosave(ctx); err != nil {
			return nil, fmt.Errorf("%s applied (revision %d) but saving failed: %w",
				method, out.Revision, err)
		}
	}
	return out, nil
}

// toolSchema 返回自描述文档（或其中一个分片）：与 `wf schema` 逐字节同源。
func (s *Server) toolSchema(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Section string `json:"section"`
	}
	if len(raw) > 0 {
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
	}
	out, err := bridge.BuildSchemaSection(args.Section)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolSave(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.SaveResult
	if err := s.caller.Call(ctx, bridge.MethodSave, bridge.SaveParams{Path: args.Path}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolAnnotations(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Page   string `json:"page"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.AnnotationsResult
	if err := s.caller.Call(ctx, bridge.MethodAnnotations, bridge.AnnotationsParams{
		Page: args.Page, Kind: args.Kind, Status: args.Status,
	}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolCheck(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Page  string   `json:"page"`
		Pages []string `json:"pages"`
		All   bool     `json:"all"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	params := bridge.CheckParams{Page: args.Page, Pages: args.Pages, All: args.All}
	// 恒返回按页分组的 CheckSet（page 给定时就是只有一页的集合）。
	// 按原始字节接收，旧版 Bridge 回单页报告也能解。
	var report json.RawMessage
	if err := s.caller.Call(ctx, bridge.MethodCheck, params, &report); err != nil {
		return nil, err
	}
	return bridge.CheckResult(report)
}

func (s *Server) toolSnapshot(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Page        string  `json:"page"`
		Annotations bool    `json:"annotations"`
		Format      string  `json:"format"`
		Scale       float64 `json:"scale"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.SnapshotResult
	if err := s.caller.Call(ctx, bridge.MethodSnapshot, bridge.SnapshotParams{
		Page: args.Page, Annotations: args.Annotations, Inline: true,
		Format: args.Format, Scale: args.Scale,
	}, &out); err != nil {
		return nil, err
	}
	// PNG 走 MCP 的原生 image 内容块：多模态客户端能直接看图，
	// 而不是收到一段塞了 base64 的 JSON 文本。
	if out.Format == bridge.SnapshotFormatPNG && out.PNGBase64 != "" {
		return toolImage{
			MimeType: "image/png",
			Base64:   out.PNGBase64,
			Meta: map[string]any{
				"page_id": out.PageID,
				"format":  out.Format,
				"width":   out.WidthPx,
				"height":  out.HeightPx,
				"scale":   out.Scale,
				"bytes":   out.Bytes,
			},
		}, nil
	}
	return out, nil
}

// decodeArgs 解码工具参数：缺省、null、空对象都表示"没有参数"。
func decodeArgs(raw json.RawMessage, into any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	// 严格解码：写了不存在的字段就报错（否则模型以为改了，画布毫无变化）。
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// ── 自定义控件集（M5.5） ───────────────────────────────────────────────────

func (s *Server) toolKitList(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		KitID string `json:"kit_id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.KitListResult
	if err := s.caller.Call(ctx, bridge.MethodKitList, bridge.KitListParams{KitID: args.KitID}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) toolKitStamp(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		StencilID string  `json:"stencil_id"`
		KitID     string  `json:"kit_id"`
		Page      string  `json:"page"`
		X         float64 `json:"x"`
		Y         float64 `json:"y"`
		ParentID  string  `json:"parent_id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.KitStampResult
	if err := s.caller.Call(ctx, bridge.MethodKitStamp, bridge.KitStampParams{
		Page: args.Page, KitID: args.KitID, StencilID: args.StencilID,
		X: args.X, Y: args.Y, ParentID: args.ParentID,
	}, &out); err != nil {
		return nil, err
	}
	// 无头模式（--file --headless）没有 GUI 代劳保存：落盘否则改动只活在内存里。
	if s.autosave != nil {
		if err := s.autosave(ctx); err != nil {
			return nil, fmt.Errorf("kit.stamp applied (revision %d) but saving failed: %w",
				out.Revision, err)
		}
	}
	return out, nil
}

func (s *Server) toolKitSave(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name        string           `json:"name"`
		NodeIDs     []string         `json:"node_ids"`
		Nodes       []*document.Node `json:"nodes"`
		Page        string           `json:"page"`
		KitID       string           `json:"kit_id"`
		KitName     string           `json:"kit_name"`
		StencilID   string           `json:"stencil_id"`
		Description string           `json:"description"`
		Tags        []string         `json:"tags"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out map[string]any
	if err := s.caller.Call(ctx, bridge.MethodKitSave, bridge.KitSaveParams{
		KitID: args.KitID, KitName: args.KitName, Page: args.Page,
		NodeIDs: args.NodeIDs, Nodes: args.Nodes,
		StencilID: args.StencilID, Name: args.Name,
		Description: args.Description, Tags: args.Tags,
	}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// toolFlow 返回页面流转图（M5.5 Wave 2）。
func (s *Server) toolFlow(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Page   string `json:"page"`
		Format string `json:"format"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	var out bridge.FlowResult
	if err := s.caller.Call(ctx, bridge.MethodFlow, bridge.FlowParams{
		Page: args.Page, Format: args.Format,
	}, &out); err != nil {
		return nil, err
	}
	return out, nil
}
