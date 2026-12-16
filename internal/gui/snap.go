package gui

import (
	"math"

	"github.com/eachgo/wishframe/internal/document"
)

// GuideOrientation 是吸附参考线的方向。
type GuideOrientation string

const (
	// GuideVertical 是一条竖线：Position 为画布 X，Start/End 为 Y 范围。
	GuideVertical GuideOrientation = "vertical"
	// GuideHorizontal 是一条横线：Position 为画布 Y，Start/End 为 X 范围。
	GuideHorizontal GuideOrientation = "horizontal"
)

// Guide 是一条对齐参考线，供画布在拖拽过程中实时绘制。
// 起止范围取被移动矩形与吸附对象的并集，因此参考线总是"够长"且能看出跟谁对齐。
type Guide struct {
	Orientation GuideOrientation `json:"orientation"`
	Position    float64          `json:"position"`
	Start       float64          `json:"start"`
	End         float64          `json:"end"`
}

// snapTarget 是一个吸附靶点：一条边、一条中线，以及它与对象重叠的跨度。
type snapTarget struct {
	pos  float64
	from float64
	to   float64
}

// collectAxisTargets 收集某个轴上的全部吸附靶点：
// 兄弟节点的左/中/右（或上/中/下）与视口边缘及中线。
// movingID 对应的节点被排除，避免自己吸附自己。根节点没有兄弟，只有视口靶点。
func collectAxisTargets(movingID string, siblings []*document.Node, orient GuideOrientation, vp document.Viewport) []snapTarget {
	targets := make([]snapTarget, 0, len(siblings)*3+3)
	for _, n := range siblings {
		if n == nil || n.ID == movingID {
			continue
		}
		if orient == GuideVertical {
			targets = append(targets,
				snapTarget{pos: n.Rect.X, from: n.Rect.Y, to: n.Rect.Y + n.Rect.H},
				snapTarget{pos: n.Rect.X + n.Rect.W/2, from: n.Rect.Y, to: n.Rect.Y + n.Rect.H},
				snapTarget{pos: n.Rect.X + n.Rect.W, from: n.Rect.Y, to: n.Rect.Y + n.Rect.H},
			)
			continue
		}
		targets = append(targets,
			snapTarget{pos: n.Rect.Y, from: n.Rect.X, to: n.Rect.X + n.Rect.W},
			snapTarget{pos: n.Rect.Y + n.Rect.H/2, from: n.Rect.X, to: n.Rect.X + n.Rect.W},
			snapTarget{pos: n.Rect.Y + n.Rect.H, from: n.Rect.X, to: n.Rect.X + n.Rect.W},
		)
	}
	if vp.W > 0 && vp.H > 0 {
		if orient == GuideVertical {
			targets = append(targets,
				snapTarget{pos: 0, from: 0, to: vp.H},
				snapTarget{pos: vp.W / 2, from: 0, to: vp.H},
				snapTarget{pos: vp.W, from: 0, to: vp.H},
			)
		} else {
			targets = append(targets,
				snapTarget{pos: 0, from: 0, to: vp.W},
				snapTarget{pos: vp.H / 2, from: 0, to: vp.W},
				snapTarget{pos: vp.H, from: 0, to: vp.W},
			)
		}
	}
	return targets
}

// snapAxis 在单个轴上寻找最近的可吸附位置。
//
// positions 是被移动方的候选位置（移动时是左/中/右三条，缩放时只有被拖的那条边）。
// 兄弟节点与视口的靶点优先于网格；找不到靶点时才退回网格吸附。
// 返回需要施加到该轴的位移，以及一条可绘制的参考线（网格吸附不产生参考线）。
func snapAxis(positions []float64, targets []snapTarget, movingFrom, movingTo, gridSize, threshold float64, orient GuideOrientation) (float64, *Guide, bool) {
	best := math.Inf(1)
	bestDelta := 0.0
	var bestTarget *snapTarget

	for _, p := range positions {
		for i := range targets {
			delta := targets[i].pos - p
			dist := math.Abs(delta)
			// 严格小于：等距时先到者胜，靶点顺序（兄弟 → 视口）因此是稳定的优先级。
			if dist <= threshold && dist < best {
				best = dist
				bestDelta = delta
				bestTarget = &targets[i]
			}
		}
	}
	if bestTarget != nil {
		guide := &Guide{
			Orientation: orient,
			Position:    bestTarget.pos,
			Start:       math.Min(movingFrom, bestTarget.from),
			End:         math.Max(movingTo, bestTarget.to),
		}
		return bestDelta, guide, true
	}
	if gridSize > 0 && len(positions) > 0 {
		p := positions[0]
		grid := math.Round(p/gridSize) * gridSize
		if delta := grid - p; math.Abs(delta) <= threshold {
			return delta, nil, true
		}
	}
	return 0, nil, false
}

// ComputeSnap 把拖拽中的草稿矩形吸附到兄弟节点边缘/中线、视口边缘/中线，
// 以及可选的网格上。返回吸附后的矩形与需要绘制的参考线。
//
// threshold 是吸附阈值（画布坐标）；为 0 或负数时完全关闭吸附。
// gridSize 为 0 表示不启用网格吸附。
func ComputeSnap(movingID string, draft document.Rect, siblings []*document.Node, vp document.Viewport, gridSize, threshold float64) (document.Rect, []Guide) {
	out := draft
	if threshold <= 0 || math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		return out, nil
	}
	var guides []Guide

	vTargets := collectAxisTargets(movingID, siblings, GuideVertical, vp)
	if delta, guide, ok := snapAxis(
		[]float64{out.X, out.X + out.W/2, out.X + out.W},
		vTargets, out.Y, out.Y+out.H, gridSize, threshold, GuideVertical,
	); ok {
		out.X += delta
		if guide != nil {
			guides = append(guides, *guide)
		}
	}

	hTargets := collectAxisTargets(movingID, siblings, GuideHorizontal, vp)
	if delta, guide, ok := snapAxis(
		[]float64{out.Y, out.Y + out.H/2, out.Y + out.H},
		hTargets, out.X, out.X+out.W, gridSize, threshold, GuideHorizontal,
	); ok {
		out.Y += delta
		if guide != nil {
			guides = append(guides, *guide)
		}
	}
	return out, guides
}

// ComputeResizeSnap 在缩放时只吸附被拖拽的那条或那两条边，
// 因此拖动右边缘不会让左边缘跟着跳。夹紧到最小尺寸后若位置已偏离靶点，
// 则不绘制参考线（避免"参考线在但没对齐"的误导）。
func ComputeResizeSnap(movingID string, draft document.Rect, h Handle, siblings []*document.Node, vp document.Viewport, gridSize, threshold float64) (document.Rect, []Guide) {
	out := draft
	if h == HandleNone || threshold <= 0 || math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		return out, nil
	}
	var guides []Guide

	if h.MovesLeft() || h.MovesRight() {
		edge := out.X
		if h.MovesRight() {
			edge = out.X + out.W
		}
		targets := collectAxisTargets(movingID, siblings, GuideVertical, vp)
		if delta, guide, ok := snapAxis([]float64{edge}, targets, out.Y, out.Y+out.H, gridSize, threshold, GuideVertical); ok {
			applied := delta
			if h.MovesLeft() {
				if out.W-delta < MinNodeWidth {
					applied = out.W - MinNodeWidth
				}
				out.X += applied
				out.W -= applied
			} else {
				if out.W+delta < MinNodeWidth {
					applied = MinNodeWidth - out.W
				}
				out.W += applied
			}
			if guide != nil && math.Abs(applied-delta) < 1e-9 {
				guides = append(guides, *guide)
			}
		}
	}

	if h.MovesTop() || h.MovesBottom() {
		edge := out.Y
		if h.MovesBottom() {
			edge = out.Y + out.H
		}
		targets := collectAxisTargets(movingID, siblings, GuideHorizontal, vp)
		if delta, guide, ok := snapAxis([]float64{edge}, targets, out.X, out.X+out.W, gridSize, threshold, GuideHorizontal); ok {
			applied := delta
			if h.MovesTop() {
				if out.H-delta < MinNodeHeight {
					applied = out.H - MinNodeHeight
				}
				out.Y += applied
				out.H -= applied
			} else {
				if out.H+delta < MinNodeHeight {
					applied = MinNodeHeight - out.H
				}
				out.H += applied
			}
			if guide != nil && math.Abs(applied-delta) < 1e-9 {
				guides = append(guides, *guide)
			}
		}
	}
	return out, guides
}
