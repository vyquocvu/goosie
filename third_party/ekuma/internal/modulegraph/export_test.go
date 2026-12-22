// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package modulegraph

func (n *Node[M]) AppendRequested(dep *Node[M]) { n.requested = append(n.requested, dep) }
