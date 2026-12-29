package frame

import "image"

type Glyph struct {
	Mask    *image.Alpha
	Bounds  Rect
	Advance int32
	Ok      bool
	Missing bool
	Layers  []ColorLayer
}

type ColorLayer struct {
	Mask       *image.Alpha
	Bounds     Rect
	Color      Color
	Foreground bool
}

func (g Glyph) Bytes() int64 {
	var total int64
	if g.Mask != nil {
		total += int64(len(g.Mask.Pix))
	}
	for _, layer := range g.Layers {
		if layer.Mask != nil {
			total += int64(len(layer.Mask.Pix))
		}
	}
	return total
}

type FontSource interface {
	Available() bool
	Glyph(size int32, r rune, slot FontSlot) Glyph
	GlyphAdvanceFixed(size int32, r rune, slot FontSlot) int32
	LineMetrics(size int32, slot FontSlot) (int32, int32, int32)
}

type FontFamily uint8

const (
	FontGo FontFamily = iota
	FontTimes
	FontArial
	FontCourier
	FontGeorgia
	FontVerdana
	FontHelvetica
)

func (f FontFamily) String() string {
	switch f {
	case FontTimes:
		return "Times New Roman"
	case FontArial:
		return "Arial"
	case FontCourier:
		return "Courier New"
	case FontGeorgia:
		return "Georgia"
	case FontVerdana:
		return "Verdana"
	case FontHelvetica:
		return "Helvetica Neue"
	}
	return "Go"
}

type FontSlot struct {
	Family              FontFamily
	Bold                bool
	Italic              bool
	Light               bool
	CustomIdx           uint16
	Lang                string
	Fallbacks           string
	Palette             string
	Kerning             string
	Features            string
	VariantPosition     string
	VariantEmoji        string
	SynthPosition       string
	NoPositionSynthesis bool
	SizeAdjust          float32
	SizeAdjustSet       bool
}

func IsEmojiCodepoint(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0x2194 && r <= 0x21AA:
		return true
	case r >= 0x231A && r <= 0x23FA:
		return true
	case r >= 0x25AA && r <= 0x25FE:
		return true
	case r >= 0x2B05 && r <= 0x2B55:
		return true
	case r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139 || r == 0x24C2 ||
		r == 0x2934 || r == 0x2935 || r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	}
	return false
}

func DefaultEmojiPresentation(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF:
		return true
	case r >= 0x1F000 && r <= 0x1F02F:
		return true
	case r >= 0x1F0A0 && r <= 0x1F0FF:
		return true
	case r >= 0x1F100 && r <= 0x1F1FF:
		return true
	case r >= 0x1F200 && r <= 0x1F2FF:
		return true
	case r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139 || r == 0x231A || r == 0x231B ||
		r == 0x2328 || r == 0x23CF || r == 0x23E9 || r == 0x23EA || r == 0x23EB || r == 0x23EC ||
		r == 0x23ED || r == 0x23EE || r == 0x23EF || r == 0x23F0 || r == 0x23F1 || r == 0x23F2 ||
		r == 0x23F3 || r == 0x23F8 || r == 0x23F9 || r == 0x23FA || r == 0x24C2 ||
		r == 0x25AA || r == 0x25AB || r == 0x25B6 || r == 0x25C0 ||
		r == 0x25FB || r == 0x25FC || r == 0x25FD || r == 0x25FE ||
		r == 0x2600 || r == 0x2601 || r == 0x2602 || r == 0x2603 || r == 0x2604 || r == 0x260E ||
		r == 0x2614 || r == 0x2615 || r == 0x2693 || r == 0x26A1 || r == 0x26AA || r == 0x26AB ||
		r == 0x26BD || r == 0x26BE || r == 0x26C4 || r == 0x26C5 || r == 0x26CE || r == 0x26D1 ||
		r == 0x26EA || r == 0x26F2 || r == 0x26F3 || r == 0x26F5 || r == 0x26FA || r == 0x26FD ||
		r == 0x2705 || r == 0x270A || r == 0x270B || r == 0x2728 || r == 0x274C || r == 0x274E ||
		r == 0x2753 || r == 0x2754 || r == 0x2755 || r == 0x2757 ||
		r == 0x2795 || r == 0x2796 || r == 0x2797 || r == 0x27B0 || r == 0x27BF ||
		r == 0x2934 || r == 0x2935 || r == 0x2B05 || r == 0x2B06 || r == 0x2B07 ||
		r == 0x2B1B || r == 0x2B1C || r == 0x2B50 || r == 0x2B55 ||
		r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	case r >= 0x2194 && r <= 0x2199:
		return true
	case r == 0x21A9 || r == 0x21AA:
		return true
	}
	return false
}

func (s FontSlot) WithEmojiPresentation(r rune, next rune) FontSlot {
	if !IsEmojiCodepoint(r) {
		return s
	}
	switch next {
	case 0xFE0E:
		s.VariantEmoji = "text"
		return s
	case 0xFE0F:
		s.VariantEmoji = "emoji"
		return s
	}
	switch s.VariantEmoji {
	case "text", "emoji":
		return s
	}
	if DefaultEmojiPresentation(r) {
		s.VariantEmoji = "emoji"
	} else {
		s.VariantEmoji = "text"
	}
	return s
}

type LocalFontFace struct {
	Family string
	Weight int
	Italic bool
	Idx    uint16
}
