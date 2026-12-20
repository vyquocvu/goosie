package engine

import (
	"math"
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

func parseImageWidthDescriptor(s string) (float32, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseFloat(s, 32)
	if err != nil || v <= 0 {
		return 0, false
	}
	return float32(v), true
}

func parseImageDensityDescriptor(s string) (float32, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 32)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return float32(v), true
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
		hasW, hasX, hasH := false, false, false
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
					w, ok := parseImageWidthDescriptor(tok[:len(tok)-1])
					if !ok || hasW || hasX {
						valid = false
					} else {
						hasW = true
						cand.width = w
					}
				case strings.HasSuffix(tok, "x"):
					d, ok := parseImageDensityDescriptor(tok[:len(tok)-1])
					if !ok || hasW || hasX || hasH {
						valid = false
					} else {
						hasX = true
						cand.density = d
					}
				case strings.HasSuffix(tok, "h"):
					_, ok := parseImageWidthDescriptor(tok[:len(tok)-1])
					if !ok || hasH || hasX {
						valid = false
					} else {
						hasH = true
					}
				default:
					valid = false
				}
				if endsCandidate {
					break
				}
			}
		}
		if hasH && !hasW {
			valid = false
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

func imageCandidateDensity(c imageCandidate, sourceSize float32) float32 {
	if c.width > 0 {
		if sourceSize <= 0 {
			return 0
		}
		return c.width / sourceSize
	}
	return c.density
}

func pickImageCandidate(candidates []imageCandidate, sizes string, viewportW, dpr float32) (string, bool) {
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
	best := -1
	var bestDensity float32
	for i, c := range candidates {
		d := imageCandidateDensity(c, sourceSize)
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

func imageCandidatesHaveWidth(candidates []imageCandidate) bool {
	for _, c := range candidates {
		if c.width > 0 {
			return true
		}
	}
	return false
}

func imageCandidatesHaveUnitDensity(candidates []imageCandidate) bool {
	for _, c := range candidates {
		if c.width == 0 && c.density == 1 {
			return true
		}
	}
	return false
}

func selectImageSrcset(srcset, sizes string, viewportW, dpr float32) (string, bool) {
	return pickImageCandidate(parseImageSrcset(srcset), sizes, viewportW, dpr)
}

func selectImageSrcsetWithDefault(srcset, sizes, defaultSrc string, viewportW, dpr float32) (string, bool) {
	candidates := parseImageSrcset(srcset)
	if defaultSrc != "" && !imageCandidatesHaveWidth(candidates) && !imageCandidatesHaveUnitDensity(candidates) {
		candidates = append(candidates, imageCandidate{src: defaultSrc, density: 1})
	}
	return pickImageCandidate(candidates, sizes, viewportW, dpr)
}

func imageSourceAttrPx(n *dom.Node, name string) float32 {
	v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(n.GetAttribute(name), "px")), 32)
	if err != nil || v <= 0 {
		return 0
	}
	return float32(v)
}

func supportedImageMIME(typ string) bool {
	typ = strings.ToLower(strings.TrimSpace(typ))
	if i := strings.IndexByte(typ, ';'); i >= 0 {
		typ = strings.TrimSpace(typ[:i])
	}
	switch typ {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/svg+xml", "image/bmp":
		return true
	}
	return false
}

func inlineImageDataURL(src string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:")
}

func cssURLRefs(raw string) []string {
	var out []string
	seen := make(map[string]bool)
	for i := 0; i < len(raw); {
		j := css.IndexURL(raw[i:])
		if j < 0 {
			break
		}
		tok, ok := css.ScanURLAt(raw, i+j)
		if !ok {
			i += j + len("url(")
			continue
		}
		payload := strings.TrimSpace(css.URLPayload(tok))
		if payload != "" && payload != "none" && !seen[payload] {
			seen[payload] = true
			out = append(out, payload)
		}
		i = tok.End
	}
	return out
}

func backgroundImageURLs(raw, first string) []string {
	if urls := cssURLRefs(raw); len(urls) > 0 {
		return urls
	}
	if first = strings.TrimSpace(first); first != "" {
		return []string{first}
	}
	return nil
}

func (s *Session) appendImageRef(refs *[]imgRef, uniq *[]string, seen map[string]bool, ref imgRef, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if !strings.HasPrefix(raw, "data:") {
		abs, ok := s.resolveImageURL(s.imgBase, raw)
		if !ok {
			return
		}
		raw = abs
	}
	ref.abs = raw
	*refs = append(*refs, ref)
	if !seen[raw] {
		seen[raw] = true
		*uniq = append(*uniq, raw)
	}
}

func sourceElementSizes(c *dom.Node, imgSizes string) string {
	if c.HasAttribute("sizes") {
		return c.GetAttribute("sizes")
	}
	return imgSizes
}

func selectedImageSource(n *dom.Node, viewportW, dpr float32) style.ImageSource {
	if n == nil {
		return style.ImageSource{}
	}
	var placeholder style.ImageSource
	if n.Parent != nil && n.Parent.Data == "picture" {
		imgSizes := n.GetAttribute("sizes")
		for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
			if c == n {
				break
			}
			if !c.Element() || c.Data != "source" {
				continue
			}
			if !c.HasAttribute("srcset") {
				continue
			}
			if typ := c.GetAttribute("type"); typ != "" && !supportedImageMIME(typ) {
				continue
			}
			if media := c.GetAttribute("media"); media != "" && !css.MatchMedia(media, viewportW) {
				continue
			}
			src, ok := selectImageSrcset(c.GetAttribute("srcset"), sourceElementSizes(c, imgSizes), viewportW, dpr)
			if !ok {
				continue
			}
			selected := style.ImageSource{Src: src, W: imageSourceAttrPx(c, "width"), H: imageSourceAttrPx(c, "height")}
			if !inlineImageDataURL(src) {
				return selected
			}
			if placeholder.Src == "" {
				placeholder = selected
			}
		}
	}
	if src, ok := selectImageSrcsetWithDefault(n.GetAttribute("srcset"), n.GetAttribute("sizes"), n.GetAttribute("src"), viewportW, dpr); ok {
		if !inlineImageDataURL(src) {
			return style.ImageSource{Src: src}
		}
		if placeholder.Src == "" {
			placeholder = style.ImageSource{Src: src}
		}
	}
	return placeholder
}
