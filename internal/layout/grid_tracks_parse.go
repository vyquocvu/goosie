package layout

import (
	"strconv"
	"strings"
)

func parseGridTracks(v string, fontSize, inlineSize, viewportW, viewportH float32) []gridTrack {
	tracks, _ := parseGridTracksAndLines(v, fontSize, inlineSize, viewportW, viewportH)
	return tracks
}

func parseGridTracksAndLines(v string, fontSize, inlineSize, viewportW, viewportH float32) ([]gridTrack, map[string][]int) {
	v = strings.TrimSpace(strings.ToLower(v))
	lines := map[string][]int{}
	if v == "" || v == "none" {
		return nil, lines
	}
	var out []gridTrack
	line := 1
	record := func(group string) {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(group, "["), "]"))
		for _, name := range strings.Fields(inner) {
			lines[name] = append(lines[name], line)
		}
	}
	for _, tok := range splitGridTracks(v) {
		if strings.HasPrefix(tok, "[") {
			record(tok)
			continue
		}
		if !strings.HasPrefix(tok, "repeat(") {
			out = append(out, parseGridTrack(tok, fontSize, inlineSize, viewportW, viewportH))
			line++
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "repeat("), ")")
		parts := splitTopLevel(inner)
		if len(parts) < 2 {
			continue
		}
		head, body := parts[0], strings.Join(parts[1:], " ")
		if head == "auto-fill" || head == "auto-fit" {
			for _, t := range parseGridTracks(body, fontSize, inlineSize, viewportW, viewportH) {
				t.autoRepeat = true
				t.fit = head == "auto-fit"
				out = append(out, t)
			}
			line += countTopTracks(body)
			continue
		}
		n, err := strconv.Atoi(head)
		if err != nil || n <= 0 {
			continue
		}
		subTracks, subLines := parseGridTracksAndLines(body, fontSize, inlineSize, viewportW, viewportH)
		for i := 0; i < n; i++ {
			for name, ls := range subLines {
				for _, l := range ls {
					lines[name] = append(lines[name], line+l-1)
				}
			}
			out = append(out, subTracks...)
			line += len(subTracks)
		}
	}
	return out, lines
}

func countTopTracks(body string) int {
	n := 0
	for _, tok := range splitGridTracks(body) {
		if strings.HasPrefix(tok, "[") {
			continue
		}
		if strings.HasPrefix(tok, "repeat(") {
			inner := strings.TrimSuffix(strings.TrimPrefix(tok, "repeat("), ")")
			parts := splitTopLevel(inner)
			if len(parts) >= 2 {
				if k, err := strconv.Atoi(parts[0]); err == nil && k > 0 {
					n += k * countTopTracks(strings.Join(parts[1:], " "))
					continue
				}
			}
		}
		n++
	}
	return n
}

func resolveGridLine(side string, lines map[string][]int, nTracks int, end bool) (int, bool) {
	side = strings.TrimSpace(side)
	if side == "" || side == "auto" {
		return 0, false
	}
	if strings.HasPrefix(side, "span") {
		return 0, false
	}
	if num, err := strconv.Atoi(side); err == nil && num != 0 {
		if num < 0 {
			num = nTracks + 2 + num
		}
		if num >= 1 {
			return num, true
		}
		return 0, false
	}
	if line, ok := namedGridLine(lines, side, end); ok {
		return line, true
	}
	suffix := "-start"
	if end {
		suffix = "-end"
	}
	return namedGridLine(lines, side+suffix, end)
}

func namedGridLine(lines map[string][]int, name string, end bool) (int, bool) {
	ls := lines[name]
	if len(ls) == 0 {
		return 0, false
	}
	if end {
		return ls[len(ls)-1], true
	}
	return ls[0], true
}

func mergeGridAreaLines(lines map[string][]int, areas map[string]gridArea, rows bool) map[string][]int {
	if len(areas) == 0 {
		return lines
	}
	merged := make(map[string][]int, len(lines)+2*len(areas))
	for name, ls := range lines {
		merged[name] = append([]int(nil), ls...)
	}
	for name, area := range areas {
		start, span := area.col, area.colSpan
		if rows {
			start, span = area.row, area.rowSpan
		}
		merged[name+"-start"] = append(merged[name+"-start"], start+1)
		merged[name+"-end"] = append(merged[name+"-end"], start+span+1)
	}
	return merged
}

func parseGridSpanValue(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasPrefix(s, "span") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "span"))
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return 1
}

func resolveGridPlacement(raw string, lines map[string][]int, nTracks int) (start, span int, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "auto" {
		return 0, 0, false
	}
	if strings.HasPrefix(raw, "span") && !strings.Contains(raw, "/") {
		return 0, parseGridSpanValue(raw), false
	}
	if i := strings.Index(raw, "/"); i >= 0 {
		left := strings.TrimSpace(raw[:i])
		right := strings.TrimSpace(raw[i+1:])

		if strings.HasPrefix(left, "span") {
			sp := parseGridSpanValue(left)
			e, eOk := resolveGridLine(right, lines, nTracks, true)
			if !eOk {
				return 0, sp, false
			}
			s := e - sp
			if s < 1 {
				s = 1
			}
			if nTracks > 0 {
				if s > nTracks {
					return 0, 0, false
				}
				if e > nTracks+1 {
					e = nTracks + 1
				}
				sp = e - s
				if sp < 1 {
					sp = 1
				}
			}
			return s - 1, sp, true
		}

		if strings.HasPrefix(right, "span") {
			s, sOk := resolveGridLine(left, lines, nTracks, false)
			if !sOk {
				return 0, 0, false
			}
			sp := parseGridSpanValue(right)
			if nTracks > 0 {
				if s > nTracks {
					return 0, 0, false
				}
				if s+sp > nTracks+1 {
					sp = nTracks + 1 - s
					if sp < 1 {
						sp = 1
					}
				}
			}
			return s - 1, sp, true
		}

		s, sOk := resolveGridLine(left, lines, nTracks, false)
		e, eOk := resolveGridLine(right, lines, nTracks, true)
		if !sOk || !eOk || e <= s {
			return 0, 0, false
		}
		if nTracks > 0 {
			if s > nTracks {
				return 0, 0, false
			}
			if e > nTracks+1 {
				e = nTracks + 1
			}
		}
		return s - 1, e - s, true
	}
	s, sOk := resolveGridLine(raw, lines, nTracks, false)
	if !sOk {
		return 0, 0, false
	}
	if nTracks > 0 && s > nTracks {
		return 0, 0, false
	}
	return s - 1, 1, true
}
