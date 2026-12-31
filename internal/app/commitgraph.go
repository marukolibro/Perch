package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/review"
)

const (
	commitGraphRowHeight float32 = 32
	graphLaneStep        float32 = 14
	graphLeftPad         float32 = 12
	maxVisualGraphLanes  int     = 8
	graphStrokeWidth     float32 = 1.8
)

type graphEdgeKind uint8

const (
	edgePassThrough graphEdgeKind = iota
	edgeToNode
	edgeFromNode
)

type graphEdge struct {
	fromCol  int
	toCol    int
	colorIdx int
	kind     graphEdgeKind
}

type graphRow struct {
	col      int
	colorIdx int
	isMerge  bool
	isHead   bool
	edges    []graphEdge
}

type commitGraphLayout struct {
	rows     []graphRow
	maxLanes int
}

type laneSlot struct {
	hash     string
	colorIdx int
}

// buildCommitGraph computes swimlane positions and Bezier edge descriptors for
// a topologically ordered slice of commits.
func buildCommitGraph(commits []review.Commit) commitGraphLayout {
	if len(commits) == 0 {
		return commitGraphLayout{maxLanes: 1}
	}
	var active []laneSlot
	nextColor := 0
	maxLanes := 1
	rows := make([]graphRow, len(commits))

	allocSlot := func(hash string, colorIdx int) int {
		for i := range active {
			if active[i].hash == "" {
				active[i] = laneSlot{hash: hash, colorIdx: colorIdx}
				return i
			}
		}
		active = append(active, laneSlot{hash: hash, colorIdx: colorIdx})
		return len(active) - 1
	}

	findSlot := func(hash string) int {
		for i := range active {
			if active[i].hash == hash {
				return i
			}
		}
		return -1
	}

	for rowIdx, commit := range commits {
		col := findSlot(commit.Hash)
		var colorIdx int
		if col < 0 {
			colorIdx = nextColor
			nextColor++
			col = allocSlot(commit.Hash, colorIdx)
		} else {
			colorIdx = active[col].colorIdx
		}

		var edges []graphEdge
		// Incoming edges: matching slot goes straight to the node; duplicate
		// slots waiting on the same commit converge into it; others pass through.
		for k := range active {
			if active[k].hash == "" {
				continue
			}
			switch {
			case k == col:
				// Only draw an incoming line if this slot already existed before
				// this commit (i.e. a newer commit pointed at it). If it was just
				// allocated as a branch tip, leave its top clean.
				if rowIdx > 0 && hasParentReference(commits[:rowIdx], commit.Hash) {
					edges = append(edges, graphEdge{fromCol: k, toCol: col, colorIdx: active[k].colorIdx, kind: edgeToNode})
				}
			case active[k].hash == commit.Hash:
				edges = append(edges, graphEdge{fromCol: k, toCol: col, colorIdx: active[k].colorIdx, kind: edgeToNode})
				active[k] = laneSlot{}
			default:
				edges = append(edges, graphEdge{fromCol: k, toCol: k, colorIdx: active[k].colorIdx, kind: edgePassThrough})
			}
		}

		// Outgoing edges to parents.
		switch len(commit.Parents) {
		case 0:
			active[col] = laneSlot{}
		default:
			p0 := commit.Parents[0]
			existing := findSlot(p0)
			if existing >= 0 && existing != col {
				edges = append(edges, graphEdge{fromCol: col, toCol: existing, colorIdx: colorIdx, kind: edgeFromNode})
				active[col] = laneSlot{}
			} else {
				active[col] = laneSlot{hash: p0, colorIdx: colorIdx}
				edges = append(edges, graphEdge{fromCol: col, toCol: col, colorIdx: colorIdx, kind: edgeFromNode})
			}
			for _, parent := range commit.Parents[1:] {
				target := findSlot(parent)
				if target >= 0 {
					edges = append(edges, graphEdge{fromCol: col, toCol: target, colorIdx: active[target].colorIdx, kind: edgeFromNode})
					continue
				}
				mc := nextColor
				nextColor++
				m := allocSlot(parent, mc)
				edges = append(edges, graphEdge{fromCol: col, toCol: m, colorIdx: mc, kind: edgeFromNode})
			}
		}

		for len(active) > 0 && active[len(active)-1].hash == "" {
			active = active[:len(active)-1]
		}
		if len(active) > maxLanes {
			maxLanes = len(active)
		}
		if col+1 > maxLanes {
			maxLanes = col + 1
		}

		rows[rowIdx] = graphRow{
			col:      col,
			colorIdx: colorIdx,
			isMerge:  len(commit.Parents) > 1,
			isHead:   slices.Contains(commit.Refs, "HEAD"),
			edges:    edges,
		}
	}

	return commitGraphLayout{rows: rows, maxLanes: maxLanes}
}

func hasParentReference(earlier []review.Commit, hash string) bool {
	for i := len(earlier) - 1; i >= 0; i-- {
		if slices.Contains(earlier[i].Parents, hash) {
			return true
		}
	}
	return false
}

// graphColumnWidth returns the DIP width reserved for the commit graph column.
func graphColumnWidth(maxLanes int) float32 {
	lanes := min(max(maxLanes, 1), maxVisualGraphLanes)
	return graphLeftPad + float32(lanes)*graphLaneStep + 6
}

func graphLaneColors(p palette) [6]s.Color {
	return [6]s.Color{p.accent, p.added, p.markup, p.warning, p.typeName, p.danger}
}

func laneX(baseX float32, col int) float32 {
	clamped := min(max(col, 0), maxVisualGraphLanes-1)
	return baseX + graphLeftPad + float32(clamped)*graphLaneStep + graphLaneStep/2
}

// blendOver composites over (possibly translucent) onto an opaque base color.
func blendOver(base s.Color, over s.Color) s.Color {
	a := float32(over.A) / 255
	inv := 1 - a
	return s.RGBA(
		uint8(float32(base.R)*inv+float32(over.R)*a+0.5),
		uint8(float32(base.G)*inv+float32(over.G)*a+0.5),
		uint8(float32(base.B)*inv+float32(over.B)*a+0.5),
		255,
	)
}

func paintGraphSegment(p *ui.Painter, x0, y0, x1, y1 float32, color s.Color) {
	var path ui.Path
	path.Cap(ui.ButtCap)
	if x0 == x1 {
		path.MoveTo(x0, y0).LineTo(x1, y1)
		p.StrokePath(&path, graphStrokeWidth, color)
		return
	}
	midY := (y0 + y1) / 2
	path.MoveTo(x0, y0).CubeTo(x0, midY, x1, midY, x1, y1)
	p.StrokePath(&path, graphStrokeWidth, color)
}

func paintDashedVertical(p *ui.Painter, x, y0, y1 float32, color s.Color) {
	const dash float32 = 3.0
	const gap float32 = 2.5
	var path ui.Path
	path.Cap(ui.ButtCap)
	for y := y0; y < y1; y += dash + gap {
		path.MoveTo(x, y).LineTo(x, min(y+dash, y1))
	}
	p.StrokePath(&path, 1.5, color)
}

// paintCommitGraphCell draws one commit's swimlanes, Bezier connectors, and node.
func paintCommitGraphCell(p *ui.Painter, r ui.Rect, row graphRow, rowBg s.Color, colors palette, connectTopDashed bool) {
	paletteColors := graphLaneColors(colors)
	midY := r.Y + r.H/2
	topY := r.Y
	bottomY := r.Y + r.H

	// 1. Pass-through lines first so curves and nodes layer crisply above them.
	for _, edge := range row.edges {
		if edge.kind != edgePassThrough {
			continue
		}
		x := laneX(r.X, edge.fromCol)
		paintGraphSegment(p, x, topY, x, bottomY, paletteColors[edge.colorIdx%len(paletteColors)])
	}

	// 2. Incoming and outgoing edges.
	for _, edge := range row.edges {
		c := paletteColors[edge.colorIdx%len(paletteColors)]
		switch edge.kind {
		case edgeToNode:
			paintGraphSegment(p, laneX(r.X, edge.fromCol), topY, laneX(r.X, edge.toCol), midY, c)
		case edgeFromNode:
			paintGraphSegment(p, laneX(r.X, edge.fromCol), midY, laneX(r.X, edge.toCol), bottomY, c)
		}
	}

	nodeX := laneX(r.X, row.col)
	if connectTopDashed && row.isHead {
		paintDashedVertical(p, nodeX, topY, midY-4, colors.warning.Alpha(0.75))
	}

	// 3. Background halo so nodes cleanly separate from intersecting edges.
	nodeColor := paletteColors[row.colorIdx%len(paletteColors)]
	var halo ui.Path
	halo.Circle(nodeX, midY, 5.2)
	p.FillPath(&halo, rowBg)

	switch {
	case row.isHead:
		var outer ui.Path
		outer.Circle(nodeX, midY, 6.4)
		p.FillPath(&outer, colors.accent.Alpha(0.24))
		var dot ui.Path
		dot.Circle(nodeX, midY, 3.9)
		p.FillPath(&dot, colors.accent)
	case row.isMerge:
		var inner ui.Path
		inner.Circle(nodeX, midY, 3.8)
		p.FillPath(&inner, rowBg)
		p.StrokePath(&inner, 1.8, nodeColor)
	default:
		var dot ui.Path
		dot.Circle(nodeX, midY, 3.5)
		p.FillPath(&dot, nodeColor)
	}
}

// paintWorkTreeGraphCell draws the virtual working-tree node above HEAD.
func paintWorkTreeGraphCell(p *ui.Painter, r ui.Rect, headCol int, rowBg s.Color, colors palette) {
	midY := r.Y + r.H/2
	x := laneX(r.X, headCol)
	paintDashedVertical(p, x, midY+4, r.Y+r.H, colors.warning.Alpha(0.75))
	var ring ui.Path
	ring.Circle(x, midY, 4.0)
	p.FillPath(&ring, rowBg)
	p.StrokePath(&ring, 1.7, colors.warning)
}
