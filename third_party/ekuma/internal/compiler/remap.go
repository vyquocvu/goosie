// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"math/bits"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
)

var flowFields = [...]bytecode.Field{
	bytecode.FieldA,
	bytecode.FieldB,
	bytecode.FieldC,
	bytecode.FieldXA,
	bytecode.FieldXB,
}

// remapBytecode installs out as b.Code and remaps all jump targets, exception handlers,
// and source positions through newPCs. Empty handlers (Start >= End) are dropped and
// adjacent positions sharing a remapped PC are coalesced.
func remapBytecode(c *compiler, b *bytecode.Func, out []bytecode.Instr, newPCs []int32) {
	for pc := range out {
		c.step()
		in := &out[pc]
		mask := in.Op.Operands().TargetMask()
		for ; mask != 0; mask &= mask - 1 {
			c.step()
			switch flowFields[bits.TrailingZeros8(mask)] {
			case bytecode.FieldA:
				in.A = newPCs[in.A]
			case bytecode.FieldB:
				in.B = newPCs[in.B]
			case bytecode.FieldC:
				in.C = newPCs[in.C]
			case bytecode.FieldXA:
				x := &out[pc+1]
				x.A = newPCs[x.A]
			case bytecode.FieldXB:
				x := &out[pc+1]
				x.B = newPCs[x.B]
			}
		}
	}
	if len(b.Handlers) > 0 {
		dst := b.Handlers[:0]
		for i := range b.Handlers {
			c.step()
			h := b.Handlers[i]
			h.Start = newPCs[h.Start]
			h.End = newPCs[h.End]
			h.Target = newPCs[h.Target]
			if h.Start >= h.End {
				continue
			}
			dst = append(dst, h)
		}
		b.Handlers = dst
	}
	if len(b.Positions) > 0 {
		dst := b.Positions[:0]
		for _, pos := range b.Positions {
			c.step()
			npc := newPCs[pos.PC]
			if int(npc) >= len(out) {
				continue
			}
			pos.PC = npc
			if len(dst) > 0 && dst[len(dst)-1].PC == npc {
				dst[len(dst)-1] = pos
			} else {
				dst = append(dst, pos)
			}
		}
		b.Positions = dst
	}
	b.Code = out
}

// buildHandlerCovers precomputes for each PC in [0, codeLen) the index of the innermost
// covering handler in handlers (and, when both catch and finally handlers are present, the
// innermost covering finally handler), or -1 if none.
func buildHandlerCovers(c *compiler, inner, innerFin, next []int32, handlers []bytecode.Handler, codeLen int) (outInner, outInnerFin, outNext []int32) {
	if len(handlers) == 0 || codeLen == 0 {
		return nil, nil, next
	}
	hasFin, hasNonFin := false, false
	for _, h := range handlers {
		c.step()
		if h.Finally {
			hasFin = true
		} else {
			hasNonFin = true
		}
	}
	outInner = resize(inner, codeLen)
	outNext = resize(next, codeLen+1)
	paintHandlers(c, outInner, outNext, handlers, codeLen, false)
	if hasFin && hasNonFin {
		outInnerFin = resize(innerFin, codeLen)
		paintHandlers(c, outInnerFin, outNext, handlers, codeLen, true)
	}
	return outInner, outInnerFin, outNext
}

// paintHandlers assigns dst[pc] to the index of the first handler in handlers covering pc,
// or -1 if none, in near-linear time using union-find path compression over next.
func paintHandlers(c *compiler, dst, next []int32, handlers []bytecode.Handler, codeLen int, onlyFinally bool) {
	for i := range dst {
		c.step()
		dst[i] = -1
	}
	for i := range next {
		c.step()
		next[i] = int32(i)
	}
	find := func(x int32) int32 {
		r := x
		for next[r] != r {
			c.step()
			r = next[r]
		}
		for x != r {
			c.step()
			p := next[x]
			next[x] = r
			x = p
		}
		return r
	}
	for i, h := range handlers {
		c.step()
		if onlyFinally && !h.Finally {
			continue
		}
		start, end := h.Start, h.End
		if start < 0 {
			start = 0
		}
		if int(end) > codeLen {
			end = int32(codeLen)
		}
		if start >= end {
			continue
		}
		for pc := find(start); pc < end; pc = find(pc + 1) {
			c.step()
			dst[pc] = int32(i)
			next[pc] = pc + 1
		}
	}
}
