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
	slab := make([]ax.Node, countAXNodes(nodes))
	out, _ := shiftAXInto(nodes, slab, 0, dx, dy)
	return out
}
