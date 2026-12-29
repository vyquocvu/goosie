package engine

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type fontJob struct {
	family, srcURL, weightStr, styleStr string
	stretchStr                          string
	sizeAdjustStr                       string
	localName                           string
	ranges                              []style.RuneRange
	base                                string
}

func parseSizeAdjustDescriptor(s string) (float32, bool) {
	v := strings.TrimSpace(s)
	if v == "" {
		return 0, false
	}
	percent := strings.HasSuffix(v, "%")
	v = strings.TrimSuffix(v, "%")
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 32)
	if err != nil || n < 0 {
		return 0, false
	}
	if percent {
		return float32(n) / 100, true
	}
	return float32(n), true
}

func parseFontStyleDescriptor(s string) (style.FontStyle, float32, float32) {
	v := strings.ToLower(strings.TrimSpace(s))
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return style.FontStyleNormal, 0, 0
	}
	switch fields[0] {
	case "italic":
		return style.FontStyleItalic, 0, 0
	case "oblique":
		if len(fields) == 1 {
			return style.FontStyleOblique, 14, 14
		}
		parseAngle := func(f string) (float32, bool) {
			f = strings.TrimSuffix(f, "deg")
			n, err := strconv.ParseFloat(f, 32)
			return float32(n), err == nil
		}
		lo, ok1 := parseAngle(fields[1])
		hi := lo
		if len(fields) >= 3 {
			if h, ok2 := parseAngle(fields[2]); ok2 {
				hi = h
			}
		}
		if !ok1 {
			return style.FontStyleOblique, 14, 14
		}
		if hi < lo {
			lo, hi = hi, lo
		}
		return style.FontStyleOblique, lo, hi
	default:
		return style.FontStyleNormal, 0, 0
	}
}

type localFontResolver interface {
	LocalFont(name string) (uint16, bool)
}

type localFontFacesProvider interface {
	LocalFontFaces() []frame.LocalFontFace
}

func parseFontWeightRange(s string) (float32, float32) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "normal":
		return 400, 400
	case "bold":
		return 700, 700
	}
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return 400, 400
	}
	nums := make([]float32, 0, len(fields))
	for _, f := range fields {
		if f == "normal" {
			nums = append(nums, 400)
			continue
		}
		if f == "bold" {
			nums = append(nums, 700)
			continue
		}
		n, err := strconv.ParseFloat(f, 32)
		if err != nil {
			return 400, 400
		}
		nums = append(nums, float32(n))
	}
	if len(nums) >= 2 {
		lo, hi := nums[0], nums[1]
		if hi < lo {
			lo, hi = hi, lo
		}
		return lo, hi
	}
	return nums[0], nums[0]
}

func fontStyleIsItalic(s string) bool {
	v := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(v, "italic") || strings.Contains(v, "oblique")
}

func (s *Session) ensureLocalFonts() {
	if s == nil || s.fontReg == nil || s.localFontsReady {
		return
	}
	provider, ok := s.fontReg.(localFontFacesProvider)
	if !ok {
		s.localFontsReady = true
		return
	}
	faces := provider.LocalFontFaces()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.localFontsReady {
		return
	}
	s.localFontsReady = true
	for _, face := range faces {
		if face.Idx == 0 || face.Family == "" {
			continue
		}
		w := float32(face.Weight)
		if w <= 0 {
			w = 400
		}
		kind := style.FontStyleNormal
		if face.Italic {
			kind = style.FontStyleItalic
		}
		reg := fontFaceReg{family: face.Family, idx: face.Idx, italic: face.Italic, weightLo: w, weightHi: w, styleKind: kind, stretchLo: 100, stretchHi: 100, mathScales: s.mathScriptScalesFor(face.Idx)}
		s.localFontFaces = append(s.localFontFaces, reg)
		if s.customFonts == nil {
			s.customFonts = &style.CustomFonts{}
		}
		s.customFonts.RegisterStyled(reg.family, reg.idx, reg.weightLo, reg.weightHi, reg.styleKind, reg.angleLo, reg.angleHi, reg.stretchLo, reg.stretchHi)
		s.customFonts.SetMathScriptScales(reg.idx, reg.mathScales)
	}
}

func (s *Session) localFontIndex(name string) (uint16, bool) {
	resolver, ok := s.fontReg.(localFontResolver)
	if !ok || name == "" {
		return 0, false
	}
	return resolver.LocalFont(name)
}
