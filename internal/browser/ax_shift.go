package browser

import "github.com/vyquocvu/goosie/internal/ax"

func countAXNodes(nodes []ax.Node) int {
	n := len(nodes)
	for i := range nodes {
		if len(nodes[i].Children) > 0 {
			n += countAXNodes(nodes[i].Children)
		}
	}
	return n
}

func shiftAXInto(nodes, slab []ax.Node, pos int, dx, dy float32) ([]ax.Node, int) {
	if len(nodes) == 0 {
		return nil, pos
	}
	start := pos
	end := pos + len(nodes)
	pos = end
	out := slab[start:end:end]
	copy(out, nodes)
	for i := range out {
		n := &out[i]
		n.X0 -= dx
		n.Y0 -= dy
		n.X1 -= dx
		n.Y1 -= dy
		if len(n.Children) > 0 {
			n.Children, pos = shiftAXInto(n.Children, slab, pos, dx, dy)
		} else {
			n.Children = nil
		}
	}
	return out, pos
}

func ShiftAXTree(nodes []ax.Node, dx, dy float32) []ax.Node {
	if len(nodes) == 0 || (dx == 0 && dy == 0) {
		return nodes
	}
	return shiftedAXCopy(nodes, dx, dy)
}

func shiftedAXCopy(nodes []ax.Node, dx, dy float32) []ax.Node {
	slab := make([]ax.Node, countAXNodes(nodes))
	out, _ := shiftAXInto(nodes, slab, 0, dx, dy)
	return out
}

func shiftAXInPlace(nodes []ax.Node, dx, dy float32) {
	for i := range nodes {
		n := &nodes[i]
		n.X0 -= dx
		n.Y0 -= dy
		n.X1 -= dx
		n.Y1 -= dy
		shiftAXInPlace(n.Children, dx, dy)
	}
}

type AXShifter struct {
	src     []ax.Node
	shifted []ax.Node
	gen     uint64
	dx, dy  float32
	has     bool
}

func (s *AXShifter) Shift(nodes []ax.Node, gen uint64, dx, dy float32) []ax.Node {
	if len(nodes) == 0 {
		*s = AXShifter{}
		return nodes
	}
	if dx == 0 && dy == 0 {
		s.src, s.gen, s.has = nodes, gen, true
		s.shifted = nodes
		s.dx, s.dy = 0, 0
		return nodes
	}
	same := s.has && s.gen == gen && len(s.src) == len(nodes) && &s.src[0] == &nodes[0]
	if !same {
		s.src, s.gen, s.has = nodes, gen, true
		s.shifted = shiftedAXCopy(nodes, dx, dy)
		s.dx, s.dy = dx, dy
		return s.shifted
	}
	if s.dx == dx && s.dy == dy {
		return s.shifted
	}
	if len(s.shifted) > 0 && &s.shifted[0] == &s.src[0] {
		s.shifted = shiftedAXCopy(s.src, s.dx, s.dy)
	}
	shiftAXInPlace(s.shifted, dx-s.dx, dy-s.dy)
	s.dx, s.dy = dx, dy
	return s.shifted
}
