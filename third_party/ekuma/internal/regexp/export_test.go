// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package regexp

import "github.com/hajimehoshi/ekuma/internal/poll"

var ErrSyntax = errSyntax

type Error = syntaxError

const PollSteps = pollSteps

func SortStringsNodeForTest(poller poll.Poller, strs [][]rune) {
	p := parser{
		poller: poller,
	}
	p.stringsNode(strs, nil)
}

func MatcherCapacitiesForTest(m *Matcher) (stack, caps, out, order, capsLow, regs, looks int) {
	return cap(m.stack), cap(m.caps), cap(m.out), cap(m.order), cap(m.capsLow), cap(m.regs), cap(m.looks)
}

const (
	MaxIdleStackForTest    = maxIdleStack
	MaxIdleCapturesForTest = maxIdleCaptures
	MaxIdleRegsForTest     = maxIdleRegs
	MaxIdleLooksForTest    = maxIdleLooks
)

type CharSet = charSet

var (
	DigitSet           = digitSet
	SpaceSet           = spaceSet
	WordSet            = wordSet
	WordSetUnicodeFold = wordSetUnicodeFold
	FoldClosure        = foldClosure
)
