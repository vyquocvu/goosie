// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package plural implements the plural rules of the Unicode Common Locale Data Repository.
package plural

import (
	"strconv"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
)

// categoryOrder are the plural categories in the order of ECMA-402.
var categoryOrder = []string{"zero", "one", "two", "few", "many", "other"}

// lookupKey returns the matching locale key and data of m for the CLDR locale l: that of l,
// one of its ancestors other than the root locale, its language, or the root locale.
func lookupKey(m cldr.Map, l locale.CLDR) (locale.CLDR, string, bool) {
	for p, ok := l, true; ok && p != "und"; p, ok = locale.Parent(p) {
		if v, ok := m.Lookup(string(p)); ok {
			return p, v, true
		}
	}
	lang, _, _ := strings.Cut(string(l), "-")
	if v, ok := m.Lookup(lang); ok {
		return locale.CLDR(lang), v, true
	}
	if v, ok := m.Lookup("und"); ok {
		return "und", v, true
	}
	return "", "", false
}

// rule is the condition of a plural category.
type rule struct {
	category string
	cond     orCondition
}

type orCondition []andCondition

type andCondition []relation

type relation struct {
	operand byte
	mod     int64
	negate  bool
	ranges  [][2]int64
}

type ruleKey struct {
	locale  locale.CLDR
	ordinal bool
}

var ruleCache sync.Map

// rules returns the rules of the CLDR locale l.
func rules(l locale.CLDR, ordinal bool) []rule {
	m := cldr.PluralRules
	if ordinal {
		m = cldr.OrdinalRules
	}
	resolved, s, ok := lookupKey(m, l)
	if !ok || s == "" {
		return nil
	}
	k := ruleKey{
		locale:  resolved,
		ordinal: ordinal,
	}
	if v, ok := ruleCache.Load(k); ok {
		return v.([]rule)
	}
	var rs []rule
	for r := range strings.SplitSeq(s, ";") {
		c, cond, _ := strings.Cut(r, ":")
		rs = append(rs, rule{
			category: c,
			cond:     parseCondition(cond),
		})
	}
	k.locale = locale.CLDR(strings.Clone(string(resolved)))
	actual, _ := ruleCache.LoadOrStore(k, rs)
	return actual.([]rule)
}

// parseCondition parses a condition of the plural rule syntax of UTS 35.
func parseCondition(s string) orCondition {
	var or orCondition
	for a := range strings.SplitSeq(s, " or ") {
		var and andCondition
		for r := range strings.SplitSeq(a, " and ") {
			and = append(and, parseRelation(strings.TrimSpace(r)))
		}
		or = append(or, and)
	}
	return or
}

func parseRelation(s string) relation {
	var r relation
	op, list, ok := strings.Cut(s, "!=")
	if ok {
		r.negate = true
	} else {
		op, list, _ = strings.Cut(s, "=")
	}
	op = strings.TrimSpace(op)
	r.operand = op[0]
	if _, m, ok := strings.Cut(op, "%"); ok {
		r.mod, _ = strconv.ParseInt(strings.TrimSpace(m), 10, 64)
	}
	for item := range strings.SplitSeq(strings.TrimSpace(list), ",") {
		lo, hi, ok := strings.Cut(strings.TrimSpace(item), "..")
		if !ok {
			hi = lo
		}
		l, _ := strconv.ParseInt(lo, 10, 64)
		h, _ := strconv.ParseInt(hi, 10, 64)
		r.ranges = append(r.ranges, [2]int64{l, h})
	}
	return r
}

// operands are the operands of a number for plural rules.
type operands struct {
	// i are the integer digits.
	i string
	// f are the visible fraction digits.
	f string
	// e is the exponent of compact decimal notation.
	e int
}

const pollStep = 1 << 16

func indexDot(poller poll.Poller, s string) int {
	if poller == nil || len(s) <= pollStep {
		return strings.IndexByte(s, '.')
	}
	for i, end := range poll.Ranges(poller, len(s), pollStep) {
		if k := strings.IndexByte(s[i:end], '.'); k >= 0 {
			return i + k
		}
	}
	return -1
}

func trimLeftZeros(poller poll.Poller, s string) string {
	if poller == nil || len(s) <= pollStep {
		return strings.TrimLeft(s, "0")
	}
	i := 0
	for {
		end := i + min(pollStep, len(s)-i)
		for i < end && s[i] == '0' {
			i++
		}
		if i < end || i == len(s) {
			return s[i:]
		}
		poller.Poll()
	}
}

func trimRightZeros(poller poll.Poller, s string) string {
	if poller == nil || len(s) <= pollStep {
		return strings.TrimRight(s, "0")
	}
	i := len(s)
	for {
		start := max(0, i-pollStep)
		for i > start && s[i-1] == '0' {
			i--
		}
		if i > start || i == 0 {
			return s[:i]
		}
		poller.Poll()
	}
}

func newOperands(poller poll.Poller, s string, e int) operands {
	var i, f string
	if dot := indexDot(poller, s); dot >= 0 {
		i, f = s[:dot], s[dot+1:]
	} else {
		i = s
	}
	i = trimLeftZeros(poller, i)
	if i == "" {
		i = "0"
	}
	return operands{
		i: i,
		f: f,
		e: e,
	}
}

// value returns the value of the operand op as decimal digits, and reports whether the value
// has a fraction that is not zero.
func (o operands) value(poller poll.Poller, op byte) (string, bool) {
	switch op {
	case 'n':
		return o.i, trimLeftZeros(poller, o.f) != ""
	case 'i':
		return o.i, false
	case 'v':
		return strconv.Itoa(len(o.f)), false
	case 'w':
		return strconv.Itoa(len(trimRightZeros(poller, o.f))), false
	case 'f':
		return o.f, false
	case 't':
		return trimRightZeros(poller, o.f), false
	}
	return "0", false
}

func (r relation) matches(poller poll.Poller, o operands) bool {
	var v int64
	var frac, huge bool
	if r.operand == 'c' || r.operand == 'e' {
		v = int64(o.e)
		if r.mod > 0 {
			v %= r.mod
		}
	} else {
		var digits string
		digits, frac = o.value(poller, r.operand)
		if r.mod > 0 {
			d := digits
			switch r.mod {
			case 10:
				if len(d) > 1 {
					d = d[len(d)-1:]
				}
			case 100:
				if len(d) > 2 {
					d = d[len(d)-2:]
				}
			case 1000:
				if len(d) > 3 {
					d = d[len(d)-3:]
				}
			case 100000:
				if len(d) > 5 {
					d = d[len(d)-5:]
				}
			case 1000000:
				if len(d) > 6 {
					d = d[len(d)-6:]
				}
			}
			for i := range len(d) {
				if poller != nil && i&(pollStep-1) == pollStep-1 {
					poller.Poll()
				}
				v = (v*10 + int64(d[i]-'0')) % r.mod
			}
		} else {
			digits = trimLeftZeros(poller, digits)
			if len(digits) > 18 {
				huge = true
			} else {
				v, _ = strconv.ParseInt("0"+digits, 10, 64)
			}
		}
	}
	in := false
	if !frac && !huge {
		for _, rg := range r.ranges {
			if rg[0] <= v && v <= rg[1] {
				in = true
				break
			}
		}
	}
	return in != r.negate
}

func (c orCondition) matches(poller poll.Poller, o operands) bool {
	for i, and := range c {
		if poller != nil && i&(pollStep-1) == pollStep-1 {
			poller.Poll()
		}
		ok := true
		for _, r := range and {
			if !r.matches(poller, o) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// Select returns the plural category of the number s in the CLDR locale l, calling poller
// periodically for long inputs.
func Select(poller poll.Poller, l locale.CLDR, ordinal bool, s string, e int) string {
	o := newOperands(poller, s, e)
	for _, r := range rules(l, ordinal) {
		if r.cond.matches(poller, o) {
			return r.category
		}
	}
	return "other"
}

// Categories returns the plural categories of the CLDR locale l in the order "zero",
// "one", "two", "few", "many", "other".
func Categories(l locale.CLDR, ordinal bool) []string {
	rs := rules(l, ordinal)
	var out []string
	for _, c := range categoryOrder {
		if c == "other" {
			out = append(out, c)
			continue
		}
		for _, r := range rs {
			if r.category == c {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

var rangeCache sync.Map

func categoryIndex(c string) int {
	switch c {
	case "zero":
		return 0
	case "one":
		return 1
	case "two":
		return 2
	case "few":
		return 3
	case "many":
		return 4
	case "other":
		return 5
	}
	return -1
}

// rangeTable returns the cached plural range lookup table for the CLDR locale l, or nil if
// the locale has no plural range data.
func rangeTable(l locale.CLDR) *[6][6]string {
	resolved, s, ok := lookupKey(cldr.PluralRanges, l)
	if !ok || s == "" {
		return nil
	}
	if v, ok := rangeCache.Load(resolved); ok {
		return v.(*[6][6]string)
	}
	t := new([6][6]string)
	for r := range strings.SplitSeq(s, ";") {
		a, rest, ok1 := strings.Cut(r, " ")
		if !ok1 {
			continue
		}
		b, val, ok2 := strings.Cut(rest, " ")
		if !ok2 {
			continue
		}
		ai, bi := categoryIndex(a), categoryIndex(b)
		if ai >= 0 && bi >= 0 && t[ai][bi] == "" {
			t[ai][bi] = val
		}
	}
	actual, _ := rangeCache.LoadOrStore(locale.CLDR(strings.Clone(string(resolved))), t)
	return actual.(*[6][6]string)
}

// SelectRange returns the cardinal category of a range with categories start and end in l.
func SelectRange(l locale.CLDR, start, end string) string {
	ai, bi := categoryIndex(start), categoryIndex(end)
	if ai < 0 || bi < 0 {
		return "other"
	}
	if tbl := rangeTable(l); tbl != nil && tbl[ai][bi] != "" {
		return tbl[ai][bi]
	}
	return end
}
