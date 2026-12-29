package layout

import "github.com/vyquocvu/goosie/internal/style"

func layoutTableColumns(a *Arena, tableID ObjectID, colX, colW []float32, spacingH float32, collapse bool, collapsedCols []bool, mergedCols []bool, rowsTop, rowsH float32) {
	colCount := len(colW)
	index := 0
	var walk func(pid ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				span := tableSpan(a, kid, "span")
				if span < 1 {
					span = 1
				}
				start := index
				end := index + span
				if end > colCount {
					end = colCount
				}
				if start < colCount {
					x := colX[start]
					w := float32(0)
					for i := start; i < end; i++ {
						w += colW[i]
						if i > start {
							if collapse {
								// no spacing
							} else if i-1 >= len(collapsedCols) || !collapsedCols[i-1] {
								w += spacingH
							}
						}
					}
					// include spacing between columns within span
					// recompute properly
					w = 0
					for i := start; i < end; i++ {
						w += colW[i]
					}
					if !collapse {
						// add spacing between visible columns inside the span
						visible := 0
						for i := start; i < end; i++ {
							if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
								visible++
							}
						}
						if visible > 1 {
							w += spacingH * float32(visible-1)
						}
					}
					k.X = x
					k.Y = rowsTop
					k.W = w
					k.H = rowsH
				}
				index += span
			case style.DisplayTableColumnGroup:
				groupStart := index
				walk(kid)
				if index == groupStart {
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				}
				groupEnd := index
				if groupEnd > colCount {
					groupEnd = colCount
				}
				if groupStart < colCount {
					x := colX[groupStart]
					w := float32(0)
					for i := groupStart; i < groupEnd; i++ {
						w += colW[i]
					}
					if !collapse {
						visible := 0
						for i := groupStart; i < groupEnd; i++ {
							if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
								visible++
							}
						}
						if visible > 1 {
							w += spacingH * float32(visible-1)
						}
					}
					k.X = x
					k.Y = rowsTop
					k.W = w
					k.H = rowsH
				}
			}
		}
	}
	walk(tableID)
	_ = colCount
}

func mergedEmptyCols(a *Arena, id ObjectID, cells []tableCell, colCount int, containingW float32, enabled bool) []bool {
	merged := make([]bool, colCount)
	if !enabled || colCount == 0 {
		return merged
	}
	hasOrigin := make([]bool, colCount)
	for i := range cells {
		if cells[i].col >= 0 && cells[i].col < colCount {
			hasOrigin[cells[i].col] = true
		}
	}
	var colSpec, colPct []float32
	if id != 0 {
		colSpec, colPct = tableColumnElementSpecs(a, id, containingW)
	}
	explicitStart := make([]bool, colCount)
	if id != 0 {
		index := 0
		var walk func(pid ObjectID)
		walk = func(pid ObjectID) {
			for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
				k := a.Get(kid)
				if k.Style == nil {
					continue
				}
				switch k.Style.Display {
				case style.DisplayTableColumn:
					if index < colCount {
						explicitStart[index] = true
					}
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				case style.DisplayTableColumnGroup:
					hasColumns := false
					for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
						if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
							hasColumns = true
							break
						}
					}
					if hasColumns {
						walk(kid)
						continue
					}
					if index < colCount {
						explicitStart[index] = true
					}
					span := tableSpan(a, kid, "span")
					if span < 1 {
						span = 1
					}
					index += span
				}
			}
		}
		walk(id)
	}
	for i := 0; i < colCount; i++ {
		if hasOrigin[i] || explicitStart[i] {
			continue
		}
		if i < len(colSpec) && colSpec[i] > 0 {
			continue
		}
		if i < len(colPct) && colPct[i] > 0 {
			continue
		}
		merged[i] = true
	}
	return merged
}

func floorColWidths(a *Arena, id ObjectID, colMin, colMax []float32, fixed []bool, colCount int, containingW float32) ([]float32, []float32, []bool, int) {
	var defs []float32
	var walk func(pid ObjectID, fallback float32)
	walk = func(pid ObjectID, fallback float32) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				w := cellSpecifiedWidth(a, k.Style, containingW)
				if k.Style.WidthCalc.FuncHasPercent() {
					w = -1
				}
				if w < 0 {
					w = fallback
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span; i++ {
					defs = append(defs, w)
				}
			case style.DisplayTableColumnGroup:
				hasColumns := false
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
						hasColumns = true
						break
					}
				}
				if hasColumns {
					groupW := cellSpecifiedWidth(a, k.Style, containingW)
					if groupW < 0 {
						groupW = fallback
					}
					walk(kid, groupW)
					continue
				}
				w := cellSpecifiedWidth(a, k.Style, containingW)
				if w < 0 {
					w = fallback
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span; i++ {
					defs = append(defs, w)
				}
			}
		}
	}
	walk(id, -1)
	for len(colMin) < len(defs) {
		colMin = append(colMin, 0)
		colMax = append(colMax, 0)
		fixed = append(fixed, false)
		colCount = len(colMin)
	}
	for i := range defs {
		if i >= len(colMin) || defs[i] < 0 {
			continue
		}
		fixed[i] = true
		if defs[i] > colMax[i] {
			colMax[i] = defs[i]
		}
	}
	return colMin, colMax, fixed, colCount
}

func tableColumnPercents(a *Arena, id ObjectID, cells []tableCell, colCount int) []float32 {
	percent := make([]float32, colCount)
	index := 0
	var walk func(pid ObjectID)
	walk = func(pid ObjectID) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			switch k.Style.Display {
			case style.DisplayTableColumn:
				p := float32(0)
				if isPctLength(k.Style.Width) {
					p = float32(-10000-k.Style.Width) / 100
				}
				span := tableSpan(a, kid, "span")
				for i := 0; i < span && index < colCount; i++ {
					if p > percent[index] {
						percent[index] = p
					}
					index++
				}
			case style.DisplayTableColumnGroup:
				walk(kid)
			}
		}
	}
	walk(id)
	for i := range cells {
		c := &cells[i]
		if c.colSpan != 1 || c.col < 0 || c.col >= colCount {
			continue
		}
		s := a.Get(c.id).Style
		if s == nil || !isPctLength(s.Width) {
			continue
		}
		p := float32(-10000-s.Width) / 100
		if p > percent[c.col] {
			percent[c.col] = p
		}
	}
	for i := range cells {
		c := &cells[i]
		if c.colSpan <= 1 || c.col < 0 || c.col >= colCount {
			continue
		}
		s := a.Get(c.id).Style
		if s == nil || !isPctLength(s.Width) {
			continue
		}
		p := float32(-10000-s.Width) / 100
		var eligible []int
		end := c.col + c.colSpan
		if end > colCount {
			end = colCount
		}
		sumPct := float32(0)
		for col := c.col; col < end; col++ {
			sumPct += percent[col]
			if percent[col] <= 0 {
				eligible = append(eligible, col)
			}
		}
		if len(eligible) == 0 || p <= sumPct {
			continue
		}
		share := (p - sumPct) / float32(len(eligible))
		for _, col := range eligible {
			if share > percent[col] {
				percent[col] = share
			}
		}
	}
	rtl := false
	if ts := a.Get(id).Style; ts != nil && ts.Direction == "rtl" {
		rtl = true
	}
	running := float32(0)
	for k := 0; k < colCount; k++ {
		i := k
		if rtl {
			i = colCount - 1 - k
		}
		if percent[i] > 1-running {
			percent[i] = 1 - running
			if percent[i] < 0 {
				percent[i] = 0
			}
		}
		running += percent[i]
	}
	return percent
}

func tierShares(idxs []int, amount float32, colMax, percent []float32, fixed, hasOrigin []bool, allowFixed bool) map[int]float32 {
	shares := make(map[int]float32)
	if amount <= 0 || len(idxs) == 0 {
		return shares
	}
	applyProp := func(cands []int, weight func(int) float32) bool {
		if len(cands) == 0 {
			return false
		}
		total := float32(0)
		for _, i := range cands {
			total += weight(i)
		}
		if total <= 0 {
			return false
		}
		for _, i := range cands {
			shares[i] = amount * weight(i) / total
		}
		return true
	}
	applyEven := func(cands []int) bool {
		if len(cands) == 0 {
			return false
		}
		for _, i := range cands {
			shares[i] = amount / float32(len(cands))
		}
		return true
	}
	var tier1, tier2, tier3, tier4, tier5 []int
	for _, i := range idxs {
		if hasOrigin[i] && percent[i] <= 0 && i < len(colMax) && colMax[i] > 0 && !fixed[i] {
			tier1 = append(tier1, i)
		}
		if hasOrigin[i] && percent[i] <= 0 && !fixed[i] {
			tier2 = append(tier2, i)
		}
		if hasOrigin[i] && percent[i] <= 0 && fixed[i] && i < len(colMax) && colMax[i] > 0 {
			tier3 = append(tier3, i)
		}
		if hasOrigin[i] && percent[i] > 0 {
			tier4 = append(tier4, i)
		}
		if hasOrigin[i] && (allowFixed || !fixed[i]) {
			tier5 = append(tier5, i)
		}
	}
	if applyProp(tier1, func(i int) float32 { return colMax[i] }) {
		return shares
	}
	if applyEven(tier2) {
		return shares
	}
	if allowFixed && applyProp(tier3, func(i int) float32 { return colMax[i] }) {
		return shares
	}
	if applyProp(tier4, func(i int) float32 { return percent[i] }) {
		return shares
	}
	if applyEven(tier5) {
		return shares
	}
	var rest []int
	for _, i := range idxs {
		if allowFixed || !fixed[i] {
			rest = append(rest, i)
		}
	}
	applyEven(rest)
	return shares
}

func columnExtents(a *Arena, id ObjectID, cells []tableCell, colCount int, spacingH float32, collapse bool, containingW float32, firstFixedRow int) ([]float32, []float32, []bool) {
	colMin := make([]float32, colCount)
	colMax := make([]float32, colCount)
	fixed := make([]bool, colCount)
	var colSpec, colPctElems []float32
	if id != 0 {
		colSpec, colPctElems = tableColumnElementSpecs(a, id, containingW)
	}
	percent := make([]float32, colCount)
	if id != 0 {
		percent = tableColumnPercents(a, id, cells, colCount)
	}
	hasOrigin := make([]bool, colCount)
	for i := range cells {
		if cells[i].col >= 0 && cells[i].col < colCount {
			hasOrigin[cells[i].col] = true
		}
	}
	for i := range colSpec {
		if i < colCount {
			hasOrigin[i] = true
		}
	}
	for i := range colPctElems {
		if i < colCount {
			hasOrigin[i] = true
		}
	}
	mergedCols := mergedEmptyCols(a, id, cells, colCount, containingW, !collapse && firstFixedRow < 0)
	for i := range cells {
		c := &cells[i]
		c.minW, c.maxW, c.maxWCons, c.fixedW, c.pctW = cellMeasures(a, c.id, collapse, containingW, firstFixedRow >= 0)
	}
	if firstFixedRow >= 0 {
		for i := range cells {
			c := &cells[i]
			if c.row != firstFixedRow || c.colSpan != 1 || c.col < 0 || c.col >= colCount {
				continue
			}
			if specW, _, hasSpec, _ := cellFixedSpec(a, c.id, collapse, containingW); hasSpec {
				if specW > colMin[c.col] {
					colMin[c.col] = specW
				}
				if specW > colMax[c.col] {
					colMax[c.col] = specW
				}
				fixed[c.col] = true
			}
			if c.maxW > colMax[c.col] {
				colMax[c.col] = c.maxW
			}
		}
	} else {
		constrained := make([]bool, colCount)
		for i := range colSpec {
			if i < colCount && colSpec[i] >= 0 {
				constrained[i] = true
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.colSpan == 1 && c.col >= 0 && c.col < colCount && c.fixedW >= 0 {
				constrained[c.col] = true
			}
		}
		for i := range cells {
			c := &cells[i]
			if c.colSpan != 1 || c.col < 0 || c.col >= colCount {
				continue
			}
			if c.minW > colMin[c.col] {
				colMin[c.col] = c.minW
			}
			cand := c.maxW
			if constrained[c.col] {
				cand = c.maxWCons
			}
			if cand > colMax[c.col] {
				colMax[c.col] = cand
			}
		}
		for i := range colSpec {
			if i < colCount && colSpec[i] >= 0 {
				if colSpec[i] > colMax[i] {
					colMax[i] = colSpec[i]
				}
			}
		}
		copy(fixed, constrained)
	}
	for span := 2; span <= colCount; span++ {
		for i := range cells {
			c := &cells[i]
			if c.colSpan != span {
				continue
			}
			if firstFixedRow >= 0 && c.row != firstFixedRow {
				continue
			}
			end := minF(float32(c.col+c.colSpan), float32(colCount))
			covered := int(end) - c.col
			if covered < 1 {
				continue
			}
			if firstFixedRow >= 0 {
				spread := func(need float32, widths []float32) {
					need -= spacingH * float32(covered-1)
					if need < 0 {
						need = 0
					}
					sum := float32(0)
					zeros := 0
					for col := c.col; col < int(end); col++ {
						sum += widths[col]
						if widths[col] == 0 {
							zeros++
						}
					}
					if need <= sum {
						return
					}
					deficit := need - sum
					if zeros > 0 {
						share := deficit / float32(zeros)
						for col := c.col; col < int(end); col++ {
							if widths[col] == 0 {
								widths[col] = share
							}
						}
						return
					}
					for col := c.col; col < int(end); col++ {
						widths[col] += deficit * widths[col] / sum
					}
				}
				spread(c.maxW, colMax)
				continue
			}
			idxs := make([]int, 0, covered)
			for col := c.col; col < int(end); col++ {
				if col < len(mergedCols) && mergedCols[col] {
					continue
				}
				idxs = append(idxs, col)
			}
			distribute := func(needRaw float32, isMin bool, widths []float32) {
				if len(idxs) == 0 {
					return
				}
				need := needRaw - spacingH*float32(len(idxs)-1)
				if need < 0 {
					need = 0
				}
				allowFixed := isMin || c.fixedW >= 0 || c.pctW > 0
				spanOrigin := make([]bool, colCount)
				copy(spanOrigin, hasOrigin)
				for _, col := range idxs {
					spanOrigin[col] = true
				}
				var pctIdx, nonPctIdx []int
				for _, col := range idxs {
					if percent[col] > 0 {
						pctIdx = append(pctIdx, col)
					} else {
						nonPctIdx = append(nonPctIdx, col)
					}
				}
				if isMin && len(pctIdx) == 0 {
					sumMin, sumMax := float32(0), float32(0)
					for _, col := range idxs {
						sumMin += colMin[col]
						sumMax += colMax[col]
					}
					if need > sumMin && need < sumMax {
						for _, col := range idxs {
							share := colMin[col] + (need-sumMin)*(colMax[col]-colMin[col])/(sumMax-sumMin)
							if share > widths[col] {
								widths[col] = share
							}
						}
						return
					}
				}
				shares := make(map[int]float32)
				if len(pctIdx) > 0 {
					used := float32(0)
					for _, col := range pctIdx {
						shares[col] = need * percent[col]
						if isMin && widths[col] > shares[col] {
							shares[col] = widths[col]
						}
						used += shares[col]
					}
					rest := need - used
					if rest > 0 {
						if len(nonPctIdx) > 0 {
							probe := tierShares(nonPctIdx, rest, colMax, percent, fixed, spanOrigin, allowFixed)
							if len(probe) == 0 {
								kept := float32(0)
								for _, col := range nonPctIdx {
									if isMin {
										kept += colMax[col]
									} else {
										kept += widths[col]
									}
								}
								leftover := rest - kept
								if leftover > 0 {
									pctSum := float32(0)
									for _, col := range pctIdx {
										pctSum += percent[col]
									}
									for _, col := range pctIdx {
										if pctSum > 0 {
											shares[col] += leftover * percent[col] / pctSum
										} else {
											shares[col] += leftover / float32(len(pctIdx))
										}
									}
								}
							} else {
								kept := float32(0)
								for _, col := range nonPctIdx {
									if _, ok := probe[col]; !ok {
										if isMin {
											kept += colMax[col]
										} else {
											kept += widths[col]
										}
									}
								}
								amount := rest - kept
								if amount < 0 {
									amount = 0
								}
								if amount == rest {
									for col, v := range probe {
										shares[col] = v
									}
								} else {
									for col, v := range tierShares(nonPctIdx, amount, colMax, percent, fixed, spanOrigin, allowFixed) {
										shares[col] = v
									}
								}
							}
						} else {
							pctSum := float32(0)
							for _, col := range pctIdx {
								pctSum += percent[col]
							}
							for _, col := range pctIdx {
								if pctSum > 0 {
									shares[col] += rest * percent[col] / pctSum
								} else {
									shares[col] += rest / float32(len(pctIdx))
								}
							}
						}
					}
				} else {
					probe := tierShares(idxs, need, colMax, percent, fixed, spanOrigin, allowFixed)
					kept := float32(0)
					for _, col := range idxs {
						if _, ok := probe[col]; !ok {
							if isMin {
								kept += colMax[col]
							} else {
								kept += widths[col]
							}
						}
					}
					amount := need - kept
					if amount < 0 {
						amount = 0
					}
					if amount == need {
						for col, v := range probe {
							shares[col] = v
						}
					} else {
						for col, v := range tierShares(idxs, amount, colMax, percent, fixed, spanOrigin, allowFixed) {
							shares[col] = v
						}
					}
				}
				for col, v := range shares {
					if v > widths[col] {
						widths[col] = v
					}
				}
			}
			distribute(c.minW, true, colMin)
			distribute(c.maxW, false, colMax)
		}
	}
	for i := range colMax {
		if colMax[i] < colMin[i] {
			colMax[i] = colMin[i]
		}
	}
	return colMin, colMax, fixed
}

func tableColumnElementSpecs(a *Arena, id ObjectID, containingW float32) (spec []float32, pct []float32) {
	var walk func(pid ObjectID, fallbackSpec float32, fallbackPct float32)
	ensure := func(n int) {
		for len(spec) < n {
			spec = append(spec, -1)
			pct = append(pct, 0)
		}
	}
	emit := func(span int, w float32, p float32) {
		start := len(spec)
		ensure(start + span)
		for i := start; i < start+span; i++ {
			spec[i] = w
			pct[i] = p
		}
	}
	walk = func(pid ObjectID, fallbackSpec float32, fallbackPct float32) {
		for kid := a.Get(pid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil {
				continue
			}
			ownSpec, ownPct := elementFixedSpec(a, k.Style, containingW)
			switch k.Style.Display {
			case style.DisplayTableColumn:
				w, p := ownSpec, ownPct
				if w < 0 && p <= 0 {
					w, p = fallbackSpec, fallbackPct
				}
				emit(tableSpan(a, kid, "span"), w, p)
			case style.DisplayTableColumnGroup:
				hasColumns := false
				for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
					if cs := a.Get(c).Style; cs != nil && (cs.Display == style.DisplayTableColumn || cs.Display == style.DisplayTableColumnGroup) {
						hasColumns = true
						break
					}
				}
				if hasColumns {
					w, p := fallbackSpec, fallbackPct
					if ownSpec >= 0 || ownPct > 0 {
						w, p = ownSpec, ownPct
					}
					walk(kid, w, p)
					continue
				}
				w, p := ownSpec, ownPct
				if w < 0 && p <= 0 {
					w, p = fallbackSpec, fallbackPct
				}
				emit(tableSpan(a, kid, "span"), w, p)
			}
		}
	}
	walk(id, -1, 0)
	return spec, pct
}

func elementFixedSpec(a *Arena, s *style.ComputedStyle, containingW float32) (float32, float32) {
	if s == nil {
		return -1, 0
	}
	if s.WidthCalc.Set {
		if s.WidthCalc.FuncHasPercent() {
			return -1, 0
		}
		w := cellSpecifiedWidth(a, s, containingW)
		if w < 0 {
			return -1, 0
		}
		return w, 0
	}
	if isPctLength(s.Width) {
		return -1, float32(-10000-s.Width) / 100
	}
	if s.Width < 0 {
		return -1, 0
	}
	return s.Width, 0
}

func fixedColumnSpecs(a *Arena, id ObjectID, cells []tableCell, colCount int, firstFixedRow int, spacingH float32, collapse bool, containingW float32) ([]float32, []float32, []float32, []bool) {
	spec := make([]float32, colCount)
	pct := make([]float32, colCount)
	pctChrome := make([]float32, colCount)
	spanSpec := make([]bool, colCount)
	for i := range spec {
		spec[i] = -1
	}
	colSpec, colPct := tableColumnElementSpecs(a, id, containingW)
	spec1 := make([]float32, colCount)
	pct1 := make([]float32, colCount)
	chrome1 := make([]float32, colCount)
	specSpan := make([]float32, colCount)
	pctSpan := make([]float32, colCount)
	chromeSpan := make([]float32, colCount)
	for i := range spec1 {
		spec1[i] = -1
		specSpan[i] = -1
	}
	for i := range cells {
		c := &cells[i]
		if c.row != firstFixedRow || c.col < 0 || c.col >= colCount {
			continue
		}
		specW, pctVal, hasSpec, hasPct := cellFixedSpec(a, c.id, collapse, containingW)
		cellPctChrome := float32(0)
		if cs := a.Get(c.id).Style; cs != nil && cs.BoxSizing != style.BoxSizingBorderBox {
			cellPctChrome = cellChrome(a, c.id, collapse)
		}
		if c.colSpan == 1 {
			if hasSpec && spec1[c.col] < 0 {
				floor := cellChrome(a, c.id, collapse)
				if obj := a.Get(c.id); obj != nil {
					if v := resolveMinWidthFor(a, obj, containingW); v > floor {
						if obj.Style != nil && obj.Style.BoxSizing != style.BoxSizingBorderBox {
							v += floor
						}
						if v > floor {
							floor = v
						}
					}
				}
				if specW < floor {
					specW = floor
				}
				spec1[c.col] = specW
			}
			if hasPct && pctVal > pct1[c.col] {
				pct1[c.col] = pctVal
				chrome1[c.col] = cellPctChrome
			}
			continue
		}
		end := c.col + c.colSpan
		if end > colCount {
			end = colCount
		}
		covered := end - c.col
		if covered < 1 {
			continue
		}
		if hasSpec {
			per := (specW - spacingH*float32(covered-1)) / float32(covered)
			if per < 0 {
				per = 0
			}
			for col := c.col; col < end; col++ {
				if specSpan[col] < 0 {
					specSpan[col] = per
				}
			}
		}
		if hasPct {
			per := pctVal / float32(covered)
			for col := c.col; col < end; col++ {
				if pctSpan[col] == 0 {
					pctSpan[col] = per
					chromeSpan[col] = 0
				}
			}
		}
	}
	for i := 0; i < colCount; i++ {
		switch {
		case i < len(colSpec) && colSpec[i] >= 0:
			spec[i] = colSpec[i]
		case i < len(colPct) && colPct[i] > 0:
			pct[i] = colPct[i]
		case spec1[i] >= 0:
			spec[i] = spec1[i]
		case pct1[i] > 0:
			pct[i] = pct1[i]
			pctChrome[i] = chrome1[i]
		case specSpan[i] >= 0:
			spec[i] = specSpan[i]
			spanSpec[i] = true
		case pctSpan[i] > 0:
			pct[i] = pctSpan[i]
			pctChrome[i] = chromeSpan[i]
		}
	}
	return spec, pct, pctChrome, spanSpec
}

func assignFixedColumns(spec []float32, percent []float32, pctChrome []float32, available float32) []float32 {
	widths := make([]float32, len(spec))
	fixedSum := float32(0)
	for i := range spec {
		if spec[i] >= 0 {
			fixedSum += spec[i]
		}
	}
	if available < fixedSum {
		for i := range spec {
			if spec[i] >= 0 {
				widths[i] = spec[i]
			}
		}
		return widths
	}
	pctTentative := make([]float32, len(spec))
	pctSum := float32(0)
	for i := range spec {
		if spec[i] < 0 && percent[i] > 0 {
			pctTentative[i] = percent[i] * available
			if i < len(pctChrome) {
				pctTentative[i] += pctChrome[i]
			}
			pctSum += pctTentative[i]
		}
	}
	remaining := available - fixedSum
	usedPct := pctSum
	if pctSum > remaining {
		usedPct = remaining
		if pctSum > 0 {
			for i := range spec {
				if pctTentative[i] > 0 {
					pctTentative[i] *= remaining / pctSum
				}
			}
		}
	}
	for i := range spec {
		if spec[i] >= 0 {
			widths[i] = spec[i]
		} else if percent[i] > 0 {
			widths[i] = pctTentative[i]
		}
	}
	excess := available - fixedSum - usedPct
	if excess <= 0 {
		return widths
	}
	autoCount := 0
	for i := range spec {
		if spec[i] < 0 && percent[i] <= 0 {
			autoCount++
		}
	}
	if autoCount > 0 {
		share := excess / float32(autoCount)
		for i := range spec {
			if spec[i] < 0 && percent[i] <= 0 {
				widths[i] = share
			}
		}
		return widths
	}
	nonZeroSpecSum := float32(0)
	zeroSpecCount := 0
	pctTotal := float32(0)
	for i := range spec {
		if spec[i] > 0 {
			nonZeroSpecSum += spec[i]
		} else if spec[i] == 0 {
			zeroSpecCount++
		}
		if spec[i] < 0 && percent[i] > 0 {
			pctTotal += percent[i]
		}
	}
	switch {
	case nonZeroSpecSum > 0:
		for i := range spec {
			if spec[i] > 0 {
				widths[i] += excess * spec[i] / nonZeroSpecSum
			}
		}
	case pctTotal > 0:
		weightSum := float32(0)
		for i := range spec {
			if spec[i] < 0 && percent[i] > 0 {
				weightSum += widths[i]
			}
		}
		if weightSum > 0 {
			for i := range spec {
				if spec[i] < 0 && percent[i] > 0 {
					widths[i] += excess * widths[i] / weightSum
				}
			}
		} else {
			for i := range spec {
				if spec[i] < 0 && percent[i] > 0 {
					widths[i] += excess * percent[i] / pctTotal
				}
			}
		}
	case zeroSpecCount > 0:
		share := excess / float32(zeroSpecCount)
		for i := range spec {
			if spec[i] == 0 {
				widths[i] += share
			}
		}
	}
	return widths
}

func assignAutoColumns(colMin, colMax []float32, fixed []bool, percent []float32, available float32, hasOrigin []bool) []float32 {
	n := len(colMin)
	widths := make([]float32, n)
	if n == 0 {
		return widths
	}
	pctSize := make([]float32, n)
	for i := range pctSize {
		pctSize[i] = colMin[i]
		if percent[i] > 0 {
			if v := percent[i] * available; v > pctSize[i] {
				pctSize[i] = v
			}
		}
	}
	guesses := make([][]float32, 4)
	sums := make([]float32, 4)
	for g := range guesses {
		guesses[g] = make([]float32, n)
	}
	for i := 0; i < n; i++ {
		maxV := colMax[i]
		if maxV < colMin[i] {
			maxV = colMin[i]
		}
		if percent[i] > 0 {
			guesses[0][i] = colMin[i]
			guesses[1][i] = pctSize[i]
			guesses[2][i] = pctSize[i]
			guesses[3][i] = pctSize[i]
		} else if fixed[i] {
			guesses[0][i] = colMin[i]
			guesses[1][i] = colMin[i]
			guesses[2][i] = maxV
			guesses[3][i] = maxV
		} else {
			guesses[0][i] = colMin[i]
			guesses[1][i] = colMin[i]
			guesses[2][i] = colMin[i]
			guesses[3][i] = maxV
		}
		for g := range guesses {
			sums[g] += guesses[g][i]
		}
	}
	if available <= sums[0] {
		copy(widths, guesses[0])
		return widths
	}
	for g := 0; g < 3; g++ {
		if available <= sums[g+1] {
			denom := sums[g+1] - sums[g]
			t := float32(0)
			if denom > 0 {
				t = (available - sums[g]) / denom
			}
			for i := range widths {
				widths[i] = guesses[g][i] + t*(guesses[g+1][i]-guesses[g][i])
			}
			return widths
		}
	}
	copy(widths, guesses[3])
	excess := available - sums[3]
	if excess > 0 {
		idxs := make([]int, n)
		for i := range idxs {
			idxs[i] = i
		}
		for col, v := range tierShares(idxs, excess, colMax, percent, fixed, hasOrigin, true) {
			widths[col] += v
		}
	}
	return widths
}

func distributeColumns(colMin, colMax []float32, available float32, fixed []bool) []float32 {
	widths := make([]float32, len(colMin))
	totalMax, totalMin := sumOf(colMax), sumOf(colMin)
	flexCount := 0
	flexMax := float32(0)
	for i := range fixed {
		if !fixed[i] {
			flexCount++
			flexMax += colMax[i]
		}
	}
	switch {
	case len(colMin) == 0:
	case totalMax <= available:
		excess := available - totalMax
		for i := range widths {
			widths[i] = colMax[i]
			if flexCount > 0 {
				if !fixed[i] {
					if flexMax > 0 {
						widths[i] += excess * colMax[i] / flexMax
					} else {
						widths[i] += excess / float32(flexCount)
					}
				}
			} else if totalMax > 0 {
				widths[i] += excess * colMax[i] / totalMax
			} else {
				widths[i] += excess / float32(len(colMin))
			}
		}
	case totalMin >= available:
		for i := range widths {
			if totalMin > 0 {
				widths[i] = available * colMin[i] / totalMin
			}
		}
	default:
		room, wanted := available-totalMin, totalMax-totalMin
		for i := range widths {
			widths[i] = colMin[i]
			if wanted > 0 {
				widths[i] += room * (colMax[i] - colMin[i]) / wanted
			}
		}
	}
	for i := range widths {
		if widths[i] < 0 {
			widths[i] = 0
		}
	}
	return widths
}

func sumOf(v []float32) float32 {
	total := float32(0)
	for _, x := range v {
		total += x
	}
	return total
}

func resolveTableAvailableWidth(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, cells []tableCell, colCount int, colMin, colMax []float32, colFixed, mergedCols []bool, fixedLayout bool, firstFixedRow int, spacingH, intrinsicContainingW, available, gaps, contentW, containingW, captionContent, contentExtra float32, autoWidth, verticalTable bool) ([]float32, []float32, []float32, []float32, []bool, float32) {
	percent := tableColumnPercents(a, id, cells, colCount)
	for i := range percent {
		if i < len(mergedCols) && mergedCols[i] {
			percent[i] = 0
		}
	}
	var fixedSpec, fixedPct, fixedPctChrome []float32
	var fixedSpan []bool
	if fixedLayout {
		fixedSpec, fixedPct, fixedPctChrome, fixedSpan = fixedColumnSpecs(a, id, cells, colCount, firstFixedRow, spacingH, s.BorderCollapse, intrinsicContainingW)
		if autoWidth {
			if s.WidthIntrinsic == style.IntrinsicSizeMinContent {
				available = 0
				for i := range fixedSpec {
					if fixedSpec[i] >= 0 && !fixedSpan[i] {
						available += fixedSpec[i]
					}
				}
			} else {
				available = 0
				pctSum := float32(0)
				nonPctSum := float32(0)
				for i := range fixedSpec {
					v := float32(0)
					if fixedSpec[i] >= 0 {
						v = fixedSpec[i]
					} else if i < len(colMax) {
						v = colMax[i]
					}
					available += v
					if fixedSpec[i] < 0 && fixedPct[i] > 0 {
						pctSum += fixedPct[i]
					} else {
						nonPctSum += v
					}
				}
				if pctSum > 0 && pctSum < 1 && nonPctSum > 0 {
					if guess := nonPctSum / (1 - pctSum); guess > available {
						available = guess
					}
				}
				for i := range fixedSpec {
					if fixedSpec[i] < 0 && fixedPct[i] > 0 && i < len(colMax) && colMax[i] > 0 {
						if guess := colMax[i] / fixedPct[i]; guess > available {
							available = guess
						}
					}
				}
				if capW := contentW - gaps; !s.BorderCollapse && capW >= 0 && available > capW {
					available = capW
				}
				if s.BorderCollapse && available > contentW {
					available = contentW
				}
			}
			for i := range fixedPctChrome {
				fixedPctChrome[i] = 0
			}
		}
	} else if autoWidth || verticalTable {
		percentSum := float32(0)
		for _, p := range percent {
			percentSum += p
		}
		natural := sumOf(colMax)
		intrinsic := s.WidthIntrinsic
		if verticalTable {
			intrinsic = style.IntrinsicSizeNone
		}
		switch intrinsic {
		case style.IntrinsicSizeMinContent:
			natural = sumOf(colMin)
		case style.IntrinsicSizeMaxContent:
			if floor := captionContent - contentExtra; floor > natural {
				natural = floor
			}
		default:
			if percentSum >= 1 && intrinsic == style.IntrinsicSizeNone && !s.WidthStretch && !verticalTable {
				natural = available
				available = natural
				if min := sumOf(colMin); min > available {
					available = min
				}
				break
			}
			if s.WidthStretch && !verticalTable {
				capW := containingW - gaps - obj.MarginLeft - obj.MarginRight -
					obj.BorderLeft - obj.BorderRight - obj.PaddingLeft - obj.PaddingRight
				if capW > available {
					natural = capW
				} else {
					natural = available
				}
				available = natural
				if min := sumOf(colMin); min > available {
					available = min
				}
				break
			}
			if percentSum > 0 {
				if percentSum < 1 {
					fixed := float32(0)
					for i := range colMax {
						if percent[i] <= 0 {
							fixed += colMax[i]
						}
					}
					if guess := fixed / (1 - percentSum); guess > natural {
						natural = guess
					}
				}
				for i, p := range percent {
					if p > 0 {
						if guess := colMax[i] / p; guess > natural {
							natural = guess
						}
					}
				}
			}
			capW := available
			if intrinsic == style.IntrinsicSizeFitContent && !verticalTable {
				capW = containingW - gaps - obj.MarginLeft - obj.MarginRight -
					obj.BorderLeft - obj.BorderRight - obj.PaddingLeft - obj.PaddingRight
				if capW < 0 {
					capW = available
				}
			}
			if natural > capW {
				natural = capW
			}
			if floor := captionContent - contentExtra; floor > natural {
				natural = floor
				if natural > capW {
					natural = capW
				}
			}
		}
		available = natural
		if verticalTable && !autoWidth {
			if specified := pctLen(a, s.Width, containingW); specified > available {
				available = specified
			}
		}
		if min := sumOf(colMin); min > available {
			available = min
		}
	} else if s.TableLayout == "fixed" {
		fixedSum := float32(0)
		for i := range colFixed {
			if colFixed[i] {
				fixedSum += colMax[i]
			}
		}
		if fixedSum > available {
			available = fixedSum
		}
	} else if min := sumOf(colMin); min > available {
		available = min
	}
	return percent, fixedSpec, fixedPct, fixedPctChrome, fixedSpan, available
}

func assignTableColumns(a *Arena, id ObjectID, cells []tableCell, colCount int, colMin, colMax []float32, colFixed []bool, mergedCols []bool, percent, fixedSpec, fixedPct, fixedPctChrome []float32, available float32, intrinsicContainingW float32, fixedLayout bool) ([]float32, float32) {
	var colW []float32
	if fixedLayout {
		colW = assignFixedColumns(fixedSpec, fixedPct, fixedPctChrome, available)
		available = sumOf(colW)
	} else {
		hasOrigin := make([]bool, colCount)
		for i := range cells {
			if cells[i].col >= 0 && cells[i].col < colCount {
				hasOrigin[cells[i].col] = true
			}
		}
		elemSpec, elemPct := tableColumnElementSpecs(a, id, intrinsicContainingW)
		for i := range elemSpec {
			if i < colCount {
				hasOrigin[i] = true
			}
		}
		for i := range elemPct {
			if i < colCount {
				hasOrigin[i] = true
			}
		}
		for i := range hasOrigin {
			if i < len(mergedCols) && mergedCols[i] {
				hasOrigin[i] = false
				colMin[i] = 0
				colMax[i] = 0
			}
		}
		colW = assignAutoColumns(colMin, colMax, colFixed, percent, available, hasOrigin)
	}
	return colW, available
}

func zeroCollapsedTableColumns(a *Arena, id ObjectID, colW []float32, colCount int, autoWidth bool, available float32) ([]bool, float32) {
	collapsedCols := collapsedTableColumns(a, id, colCount)
	if len(collapsedCols) > 0 {
		changed := false
		for i := range colW {
			if i < len(collapsedCols) && collapsedCols[i] {
				colW[i] = 0
				changed = true
			}
		}
		if changed && autoWidth {
			available = sumOf(colW)
		}
	}
	return collapsedCols, available
}

func applyTableAutoMargins(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, available, gaps, containingW, contentX float32) float32 {
	if s != nil {
		leftAuto := s.MarginLeftAuto
		rightAuto := s.MarginRightAuto
		if leftAuto || rightAuto {
			boxW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			remaining := containingW - boxW
			if remaining < 0 {
				remaining = 0
			}
			if leftAuto && rightAuto {
				obj.MarginLeft, obj.MarginRight = remaining/2, remaining/2
			} else if leftAuto {
				obj.MarginLeft = remaining
			} else {
				obj.MarginRight = remaining
			}
			obj = a.Get(id)
			obj.X += obj.MarginLeft
			contentX = obj.X + obj.BorderLeft + obj.PaddingLeft
		}
	}
	return contentX
}

func applyTableCenterCentering(a *Arena, obj *Object, s *style.ComputedStyle, available, gaps, containingW, contentX float32, autoWidth bool) float32 {
	if autoWidth {
		centered := false
		for pid := obj.Parent; pid != 0; pid = a.Get(pid).Parent {
			if p := a.Get(pid); p.Node != nil && p.Node.Data == "center" {
				centered = true
				break
			}
		}
		if centered && !s.MarginLeftAuto && !s.MarginRightAuto && obj.MarginLeft == 0 && obj.MarginRight == 0 {
			boxW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
			if lead := (containingW - boxW) / 2; lead > 0 {
				obj.X += lead
				contentX += lead
			}
		}
	}
	return contentX
}

func tableColumnXPositions(contentX, spacingH float32, colW []float32, colCount int, collapsedCols, mergedCols []bool, borderCollapse bool) []float32 {
	colX := make([]float32, colCount)
	x := contentX
	if !borderCollapse {
		x += spacingH
	}
	for i := range colX {
		colX[i] = x
		x += colW[i]
		if (i >= len(collapsedCols) || !collapsedCols[i]) && (i >= len(mergedCols) || !mergedCols[i]) {
			x += spacingH
		}
	}

	return colX
}

func tableCaptionWidth(a *Arena, id ObjectID, obj *Object, s *style.ComputedStyle, available, gaps float32, verticalTable, autoWidth bool) (float32, float32) {
	if verticalTable && autoWidth {
		for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display != style.DisplayTableCaption {
				continue
			}
			available += k.MarginLeft + k.MarginRight
		}
	}
	captionW := available + gaps + obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft
	if !s.BorderCollapse {
		captionW += obj.BorderRight
	}
	return available, captionW
}
