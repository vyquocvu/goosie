package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func sizeGridTracks(tracks []gridTrack, sizes []float32, avail, gap float32, stretch bool, content []float32) {
	n := len(tracks)
	if n == 0 || len(sizes) < n {
		return
	}
	used := float32(0)
	sumFr := float32(0)
	limit := make([]float32, n)
	bounded := make([]bool, n)
	for i, t := range tracks {
		sizes[i] = 0
		if t.fr > 0 {
			if t.min > 0 {
				sizes[i] = t.min
				used += t.min
			}
			sumFr += t.fr
			continue
		}
		lo, hi := float32(0), float32(0)
		switch {
		case t.content && t.max >= 0:
			hi = t.max
			switch {
			case t.min >= 0:
				lo = t.min
			case i < len(content) && content[i] > 0:
				lo = content[i]
				if lo > hi {
					lo = hi
				}
			}
		case t.content:
			if i < len(content) && content[i] > 0 {
				lo = content[i]
			}
			hi = lo
			if t.max >= 0 && hi > t.max {
				hi = t.max
				if lo > hi {
					lo = hi
				}
			}
		case t.min >= 0:
			lo, hi = t.min, t.min
		default:
			if i < len(content) && content[i] > 0 {
				lo = content[i]
			}
			hi = lo
		}
		sizes[i] = lo
		limit[i] = hi
		bounded[i] = true
		used += lo
	}
	room := avail - gapsOf(gap, n)
	if room < 0 {
		room = 0
	}
	if used > room {
		excess := used - room
		frozen := make([]bool, n)
		for excess > 0.01 {
			slack := float32(0)
			for i, t := range tracks {
				if frozen[i] || t.fr > 0 {
					continue
				}
				floor := t.min
				if floor < 0 {
					floor = 0
				}
				if sizes[i] > floor {
					slack += sizes[i] - floor
				}
			}
			if slack <= 0.01 {
				break
			}
			want := excess
			if want > slack {
				want = slack
			}
			removed := float32(0)
			for i, t := range tracks {
				if frozen[i] || t.fr > 0 {
					continue
				}
				floor := t.min
				if floor < 0 {
					floor = 0
				}
				avail := sizes[i] - floor
				if avail <= 0 {
					continue
				}
				share := want * avail / slack
				if share > avail {
					share = avail
				}
				sizes[i] -= share
				removed += share
				if sizes[i] <= floor+0.01 {
					frozen[i] = true
				}
			}
			if removed <= 0.01 {
				break
			}
			excess -= removed
		}
		used = 0
		for _, s := range sizes {
			used += s
		}
	}
	leftover := room - used
	if leftover < 0 {
		leftover = 0
	}
	if leftover > 0 {
		for leftover > 0.01 {
			count := 0
			for i := range tracks {
				if bounded[i] && limit[i] > sizes[i]+0.01 {
					count++
				}
			}
			if count == 0 {
				break
			}
			share := leftover / float32(count)
			var moved float32
			for i := range tracks {
				if !bounded[i] || limit[i] <= sizes[i] {
					continue
				}
				add := limit[i] - sizes[i]
				if add > share {
					add = share
				}
				sizes[i] += add
				moved += add
			}
			if moved <= 0.01 {
				break
			}
			leftover -= moved
		}
	}
	if sumFr > 0 {
		nonFr := float32(0)
		for i, t := range tracks {
			if t.fr <= 0 {
				nonFr += sizes[i]
			}
		}
		free := room - nonFr
		if free < 0 {
			free = 0
		}
		freeze := make([]bool, n)
		for {
			weight := float32(0)
			for i, t := range tracks {
				if t.fr > 0 && !freeze[i] {
					weight += t.fr
				}
			}
			if weight <= 0 {
				break
			}
			hyp := free / weight
			frozen := false
			for i, t := range tracks {
				if t.fr > 0 && !freeze[i] && t.min > hyp*t.fr {
					freeze[i] = true
					sizes[i] = t.min
					free -= t.min
					frozen = true
				}
			}
			if !frozen {
				for i, t := range tracks {
					if t.fr > 0 && !freeze[i] {
						sizes[i] = hyp * t.fr
					}
				}
				break
			}
			if free < 0 {
				free = 0
			}
		}
		return
	}
	if stretch && leftover > 0 {
		auto := 0
		for _, t := range tracks {
			if stretchesAuto(t) {
				auto++
			}
		}
		if auto > 0 {
			for i, t := range tracks {
				if stretchesAuto(t) {
					sizes[i] += leftover / float32(auto)
				}
			}
		}
	}
}

func stretchesAuto(t gridTrack) bool {
	return t.fr <= 0 && (t.stretchAuto || (!t.content && t.min < 0))
}

func axisPacking(mode string, avail, gap float32, n int, sizes []float32) (lead, trackGap float32) {
	trackGap = gap
	if n == 0 || n > len(sizes) {
		return
	}
	remaining := avail - trackSize(sizes, 0, n, gap)
	if remaining <= 0 {
		return
	}
	return distributeFlex(normalizeAxis(mode), false, remaining, gap, n)
}

func normalizeAxis(v string) string {
	switch s := strings.TrimSpace(strings.ToLower(v)); s {
	case "start", "self-start", "left":
		return "flex-start"
	case "end", "self-end", "right":
		return "flex-end"
	case "center", "flex-start", "flex-end", "space-between", "space-around", "space-evenly":
		return s
	default:
		return ""
	}
}

func trackSize(sizes []float32, start, span int, gap float32) float32 {
	if start >= len(sizes) || span <= 0 {
		return 0
	}
	if start+span > len(sizes) {
		span = len(sizes) - start
	}
	total := gapsOf(gap, span)
	for i := start; i < start+span; i++ {
		total += sizes[i]
	}
	return total
}

func gapsOf(gap float32, n int) float32 {
	if n < 2 {
		return 0
	}
	return gap * float32(n-1)
}

func minIdx(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parseGridAreas(v string) (rows, cols int, areas map[string]gridArea) {
	areas = map[string]gridArea{}
	if strings.TrimSpace(v) == "" {
		return 0, 0, areas
	}
	var lines [][]string
	for _, tok := range quotedStrings(v) {
		fields := strings.Fields(tok)
		if len(fields) == 0 {
			continue
		}
		lines = append(lines, fields)
		if len(fields) > cols {
			cols = len(fields)
		}
	}
	rows = len(lines)
	for r, fields := range lines {
		for c, name := range fields {
			if name == "." {
				continue
			}
			ar, ok := areas[name]
			if !ok {
				areas[name] = gridArea{col: c, row: r, colSpan: 1, rowSpan: 1}
				continue
			}
			if c < ar.col {
				ar.colSpan += ar.col - c
				ar.col = c
			} else if end := c + 1; end > ar.col+ar.colSpan {
				ar.colSpan = end - ar.col
			}
			if r < ar.row {
				ar.rowSpan += ar.row - r
				ar.row = r
			} else if end := r + 1; end > ar.row+ar.rowSpan {
				ar.rowSpan = end - ar.row
			}
			areas[name] = ar
		}
	}
	return
}

func quotedStrings(v string) []string {
	var out []string
	for i := 0; i < len(v); i++ {
		if v[i] != '"' && v[i] != '\'' {
			continue
		}
		q := v[i]
		j := i + 1
		for j < len(v) && v[j] != q {
			j++
		}
		if j >= len(v) {
			break
		}
		out = append(out, v[i+1:j])
		i = j
	}
	return out
}

func isSubgrid(v string) bool {
	v = strings.TrimSpace(strings.ToLower(v))
	return v == "subgrid" || strings.HasPrefix(v, "subgrid ") || strings.HasPrefix(v, "subgrid[")
}

func findParentGrid(a *Arena, id ObjectID) ObjectID {
	for pID := a.Get(id).Parent; pID != 0; pID = a.Get(pID).Parent {
		st := a.Get(pID).Style
		if st != nil && (st.Display == style.DisplayGrid || st.Display == style.DisplayInlineGrid) {
			return pID
		}
	}
	return 0
}

func parseSubgridLines(v string) map[string][]int {
	lines := map[string][]int{}
	v = strings.TrimSpace(strings.ToLower(v))
	if !strings.HasPrefix(v, "subgrid") {
		return lines
	}
	rem := strings.TrimSpace(strings.TrimPrefix(v, "subgrid"))
	line := 1
	for _, tok := range splitGridTracks(rem) {
		if strings.HasPrefix(tok, "[") {
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tok, "["), "]"))
			for _, name := range strings.Fields(inner) {
				lines[name] = append(lines[name], line)
			}
			line++
		}
	}
	return lines
}
