// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package plural

// MatchRelation reports whether a single UTS 35 plural relation matches (s, e).
func MatchRelation(rel, s string, e int) bool {
	return parseRelation(rel).matches(nil, newOperands(nil, s, e))
}
