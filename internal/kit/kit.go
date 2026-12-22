// Package kit 实现"自定义控件"（stencil）与控件集（kit）：把画布上的一组
// 部件沉淀成可复用模板，跨文档、跨项目、跨人生复用。
//
// 设计参考 Photoshop 的画笔面板：**全局库**（每个用户的配置目录下若干
// `.wfkit.json`）+ 单文件分享（导出/导入）。这里只依赖标准库与
// `internal/document`，不碰 mygo，因此 CLI / Bridge / MCP 都能直接用。
package kit

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/eachgo/wishframe/internal/document"
)

// 控件集文件格式与命名。
const (
	// Format 写在每个 `.wfkit.json` 的 format 字段里，便于将来识别与迁移。
	Format = "wishframe.kit/v1"
	// Ext 是控件集文件的扩展名（与 `.wishframe.json` 一样是"可读的纯文本"）。
	Ext = ".wfkit.json"
	// DefaultKitID / DefaultKitName 是首次保存时按需创建的那个控件集。
	DefaultKitID   = "personal"
	DefaultKitName = "我的控件"
)

// 错误：给 GUI / CLI 判断用，文案由调用方翻译。
var (
	// ErrKitNotFound 表示控件集不存在。
	ErrKitNotFound = errors.New("kit: no such kit")
	// ErrStencilNotFound 表示控件集里没有这个控件。
	ErrStencilNotFound = errors.New("kit: no such stencil")
	// ErrKitExists 表示导入时同 ID 的控件集已经存在（需要覆盖确认）。
	ErrKitExists = errors.New("kit: a kit with this id already exists")
	// ErrTargetExists 表示导出目标已存在。
	ErrTargetExists = errors.New("kit: the target file already exists")
	// ErrKitTooLarge 表示控件集文件超过读取上限。
	ErrKitTooLarge = errors.New("kit: file is too large")
)

// Kit 是一个控件集：一组可以分享的自定义控件。
type Kit struct {
	Format      string    `json:"format"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Author      string    `json:"author,omitempty"`
	UpdatedAt   string    `json:"updated_at,omitempty"`
	Items       []Stencil `json:"items"`
}

// Stencil 是一个自定义控件：一棵以页面绝对坐标表达、但**已归零**的子树。
//
// 坐标口径与文档一致（Wishframe 里子节点也是页面绝对坐标），因此模板里的
// 节点直接相减同一个 (minX, minY) 就回到了"以左上角为原点"的局部坐标；
// 实例化时再加回去，滚轮缩放/自动布局都不受影响。
type Stencil struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	Width       float64          `json:"width"`
	Height      float64          `json:"height"`
	Nodes       []*document.Node `json:"nodes"`
}

// KitSummary 是控件集列表里的一行（不含完整子树）。
type KitSummary struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	UpdatedAt   string           `json:"updated_at,omitempty"`
	Count       int              `json:"count"`
	Items       []StencilSummary `json:"items,omitempty"`
}

// StencilSummary 是自定义控件列表里的一行。
type StencilSummary struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	KitID     string   `json:"kit_id,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Width     float64  `json:"width"`
	Height    float64  `json:"height"`
	NodeCount int      `json:"node_count"`
}

// StencilMeta 是从画布提取控件时由调用方给出的元信息。
type StencilMeta struct {
	ID          string
	Name        string
	Description string
	Tags        []string
}

// Summary 返回控件集的列表行。
func (k Kit) Summary() KitSummary {
	out := KitSummary{ID: k.ID, Name: k.Name, Description: k.Description,
		UpdatedAt: k.UpdatedAt, Count: len(k.Items)}
	for _, it := range k.Items {
		out.Items = append(out.Items, it.Summary(k.ID))
	}
	return out
}

// Summary 返回控件的一行摘要（含整棵子树的节点数）。
func (s Stencil) Summary(kitID string) StencilSummary {
	count := 0
	for _, root := range s.Nodes {
		document.WalkNodes(root, func(*document.Node) bool {
			count++
			return true
		})
	}
	return StencilSummary{ID: s.ID, Name: s.Name, KitID: kitID, Tags: s.Tags,
		Width: s.Width, Height: s.Height, NodeCount: count}
}

// New 返回一个空的控件集（ID 与名字已填好）。
func New(id, name string) Kit {
	return Kit{Format: Format, ID: id, Name: name, Items: []Stencil{}}
}

// Validate 校验控件集的结构。规则写在一处：Store 读盘、Bridge 保存与
// `wf kit import` 都调它，因此坏文件不会被"读进来一半"。
func (k Kit) Validate() error {
	if k.Format != Format {
		return fmt.Errorf("kit: format = %q, want %q", k.Format, Format)
	}
	if err := document.ValidatePageID(k.ID); err != nil {
		return fmt.Errorf("kit: invalid kit id: %w", err)
	}
	if strings.TrimSpace(k.Name) == "" {
		return errors.New("kit: kit name is required")
	}
	seen := make(map[string]struct{}, len(k.Items))
	for i := range k.Items {
		it := k.Items[i]
		if err := document.ValidatePageID(it.ID); err != nil {
			return fmt.Errorf("kit: item #%d: %w", i+1, err)
		}
		if _, dup := seen[it.ID]; dup {
			return fmt.Errorf("kit: duplicate stencil id %q", it.ID)
		}
		seen[it.ID] = struct{}{}
		if strings.TrimSpace(it.Name) == "" {
			return fmt.Errorf("kit: stencil %q needs a name", it.ID)
		}
		if len(it.Nodes) == 0 {
			return fmt.Errorf("kit: stencil %q has no nodes", it.ID)
		}
		if !finite(it.Width) || !finite(it.Height) || it.Width < 0 || it.Height < 0 {
			return fmt.Errorf("kit: stencil %q has invalid size %g×%g", it.ID, it.Width, it.Height)
		}
		for _, root := range it.Nodes {
			if err := validateSubtree(root, it.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateSubtree 校验一棵子树的 kind / 矩形 / 环 / 深度 / 重名节点 ID。
func validateSubtree(root *document.Node, stencilID string) error {
	if root == nil {
		return fmt.Errorf("kit: stencil %q contains a nil node", stencilID)
	}
	seen := make(map[string]struct{})
	var walk func(n *document.Node, depth int) error
	walk = func(n *document.Node, depth int) error {
		if n == nil {
			return fmt.Errorf("kit: stencil %q contains a nil child", stencilID)
		}
		if depth > document.MaxNodeDepth {
			return fmt.Errorf("kit: stencil %q nests deeper than %d", stencilID, document.MaxNodeDepth)
		}
		if !n.Kind.Valid() {
			return fmt.Errorf("kit: stencil %q has an invalid kind %q", stencilID, n.Kind)
		}
		if n.ID == "" {
			return fmt.Errorf("kit: stencil %q has a node without an id", stencilID)
		}
		if _, dup := seen[n.ID]; dup {
			// 子树内部的 ID 重复说明归档坏了（或提取逻辑坏了）：不允许出现，
			// 否则实例化后"哪个是新节点"无从判断。
			return fmt.Errorf("kit: stencil %q has duplicate node id %q", stencilID, n.ID)
		}
		seen[n.ID] = struct{}{}
		if !finite(n.Rect.X) || !finite(n.Rect.Y) || !finite(n.Rect.W) || !finite(n.Rect.H) {
			return fmt.Errorf("kit: stencil %q has a non-finite rect at node %q", stencilID, n.Name)
		}
		if n.Rect.W < 0 || n.Rect.H < 0 {
			return fmt.Errorf("kit: stencil %q has a negative rect at node %q", stencilID, n.Name)
		}
		for _, c := range n.Children {
			if err := walk(c, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, 1)
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// nowStamp 返回 RFC3339 时间戳（可被测试替换以便断言）。
var nowStamp = func() string { return time.Now().UTC().Format(time.RFC3339) }
