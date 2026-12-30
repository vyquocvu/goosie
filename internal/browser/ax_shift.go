package browser

import "github.com/vyquocvu/goosie/internal/ax"

func ShiftAXTree(nodes []ax.Node, dx, dy float32) []ax.Node {
	out := make([]ax.Node, len(nodes))
	for i, n := range nodes {
		n.X0 -= dx
		n.Y0 -= dy
		n.X1 -= dx
		n.Y1 -= dy
		n.Children = ShiftAXTree(n.Children, dx, dy)
		out[i] = n
	}
	return out
}
