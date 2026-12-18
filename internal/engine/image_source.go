package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

type imageCandidate struct {
	src     string
	width   float32
	density float32
}

func isHTMLSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	}
	return false
}

func parseImageSrcset(srcset string) []imageCandidate {
	var out []imageCandidate
	i, n := 0, len(srcset)
	for i < n {
		for i < n && (isHTMLSpaceByte(srcset[i]) || srcset[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && !isHTMLSpaceByte(srcset[i]) {
			i++
		}
		raw := srcset[start:i]
		trailingComma := false
		for strings.HasSuffix(raw, ",") {
			raw = strings.TrimSuffix(raw, ",")
			trailingComma = true
		}
		cand := imageCandidate{src: raw, density: 1}
		valid := raw != ""
		hasW, hasX := false, false
		if !trailingComma {
			for i < n && srcset[i] != ',' {
				for i < n && isHTMLSpaceByte(srcset[i]) {
					i++
				}
				if i >= n || srcset[i] == ',' {
					break
				}
				tokStart := i
				for i < n && !isHTMLSpaceByte(srcset[i]) {
					i++
				}
				tok := srcset[tokStart:i]
				endsCandidate := strings.HasSuffix(tok, ",")
				if endsCandidate {
					tok = strings.TrimSuffix(tok, ",")
				}
				switch {
				case strings.HasSuffix(tok, "w"):
					w, err := strconv.ParseFloat(tok[:len(tok)-1], 32)
					if err != nil || w <= 0 || hasW || hasX {
						valid = false
					} else {
						hasW = true
						cand.width = float32(w)
					}
				case strings.HasSuffix(tok, "x"):
					d, err := strconv.ParseFloat(tok[:len(tok)-1], 32)
					if err != nil || d <= 0 || hasW || hasX {
						valid = false
					} else {
						hasX = true
						cand.density = float32(d)
					}
				case strings.HasSuffix(tok, "h"):
				default:
					valid = false
				}
				if endsCandidate {
					break
				}
			}
		}
		if i < n && srcset[i] == ',' {
			i++
		}
		if valid {
			out = append(out, cand)
		}
	}
	return out
}

func parseImageSizes(sizes string, viewportW float32) float32 {
	if viewportW <= 0 {
		return 0
	}
	sizes = strings.TrimSpace(sizes)
	if sizes == "" {
		return viewportW
	}
	for _, entry := range css.SplitOutsideParens(sizes, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		fields := strings.Fields(entry)
		length := fields[len(fields)-1]
		media := strings.TrimSpace(strings.TrimSuffix(entry, length))
		if media != "" && !css.MatchMedia(media, viewportW) {
			continue
		}
		if px, ok := imageSizeLengthPx(length, viewportW); ok {
			return px
		}
	}
	return viewportW
}

func imageSizeLengthPx(v string, viewportW float32) (float32, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case strings.HasSuffix(v, "vw"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "vw"), 32)
		if err == nil && f > 0 {
			return float32(f) * viewportW / 100, true
		}
	case strings.HasSuffix(v, "vmin"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "vmin"), 32)
		if err == nil && f > 0 {
			return float32(f) * viewportW / 100, true
		}
	case strings.HasSuffix(v, "px"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 32)
		if err == nil && f > 0 {
			return float32(f), true
		}
	}
	return 0, false
}

func selectImageSrcset(srcset, sizes string, viewportW, dpr float32) (string, bool) {
	candidates := parseImageSrcset(srcset)
	if len(candidates) == 0 {
		return "", false
	}
	if dpr <= 0 {
		dpr = 1
	}
	sourceSize := float32(0)
	for _, c := range candidates {
		if c.width > 0 {
			sourceSize = parseImageSizes(sizes, viewportW)
			break
		}
	}
	density := func(c imageCandidate) float32 {
		if c.width > 0 {
			if sourceSize <= 0 {
				return 0
			}
			return c.width / sourceSize
		}
		return c.density
	}
	best := -1
	var bestDensity float32
	for i, c := range candidates {
		d := density(c)
		if d <= 0 {
			continue
		}
		if best < 0 {
			best, bestDensity = i, d
			continue
		}
		if d >= dpr && (bestDensity < dpr || d < bestDensity) {
			best, bestDensity = i, d
		} else if bestDensity < dpr && d > bestDensity {
			best, bestDensity = i, d
		}
	}
	if best < 0 {
		return "", false
	}
	return candidates[best].src, true
}

func imageSourceAttrPx(n *dom.Node, name string) float32 {
	v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(n.GetAttribute(name), "px")), 32)
	if err != nil || v <= 0 {
		return 0
	}
	return float32(v)
}

func supportedImageMIME(typ string) bool {
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/svg+xml", "image/bmp":
		return true
	}
	return false
}

func selectedImageSource(n *dom.Node, viewportW, dpr float32) style.ImageSource {
	if n == nil {
		return style.ImageSource{}
	}
	if n.Parent != nil && n.Parent.Data == "picture" {
		for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
			if c == n {
				break
			}
			if !c.Element() || c.Data != "source" {
				continue
			}
			if typ := c.GetAttribute("type"); typ != "" && !supportedImageMIME(typ) {
				continue
			}
			if media := c.GetAttribute("media"); media != "" && !css.MatchMedia(media, viewportW) {
				continue
			}
			if src, ok := selectImageSrcset(c.GetAttribute("srcset"), c.GetAttribute("sizes"), viewportW, dpr); ok {
				return style.ImageSource{Src: src, W: imageSourceAttrPx(c, "width"), H: imageSourceAttrPx(c, "height")}
			}
		}
	}
	if src, ok := selectImageSrcset(n.GetAttribute("srcset"), n.GetAttribute("sizes"), viewportW, dpr); ok {
		return style.ImageSource{Src: src}
	}
	return style.ImageSource{Src: n.GetAttribute("src")}
}
