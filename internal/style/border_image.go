package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func (s *ComputedStyle) BorderImageValue() css.BorderImage {
	if s == nil || s.Rare == nil {
		return css.BorderImage{}
	}
	return s.Rare.BorderImage
}

func (s *ComputedStyle) HasBorderImage() bool {
	return s != nil && s.Rare != nil && s.Rare.BorderImage.Source != ""
}

func (s *ComputedStyle) ClearBorderImage() {
	if s == nil || s.Rare == nil {
		return
	}
	s.ensureRare().BorderImage = css.BorderImage{}
}

func (s *ComputedStyle) SetBorderImage(bi css.BorderImage) {
	if s == nil {
		return
	}
	if bi == (css.BorderImage{}) {
		s.ClearBorderImage()
		return
	}
	s.ensureRare().BorderImage = bi
}

func (s *ComputedStyle) applyBorderImageDeclaration(prop, value string) {
	switch prop {
	case "border-image-source":
		bi := &s.ensureRare().BorderImage
		bi.Source = css.ParseBorderImageSource(value)
		bi.SourceRaw = strings.TrimSpace(value)
	case "border-image-slice":
		bi := &s.ensureRare().BorderImage
		if parsed, ok := css.ParseBorderImageSlice(value); ok {
			mergeBorderImage(bi, parsed)
		}
		if strings.Contains(value, "calc(") {
			bi.SliceComputed = resolveComputedCalcTokens(value, s.FontSize, false)
		}
	case "border-image-width":
		bi := &s.ensureRare().BorderImage
		if parsed, ok := css.ParseBorderImageWidthWithFont(value, s.FontSize); ok {
			mergeBorderImage(bi, parsed)
		}
		if strings.Contains(value, "calc(") {
			bi.WidthComputed = resolveComputedCalcTokens(value, s.FontSize, true)
		}
	case "border-image-outset":
		bi := &s.ensureRare().BorderImage
		if parsed, ok := css.ParseBorderImageOutset(value); ok {
			mergeBorderImage(bi, parsed)
		}
		if strings.Contains(value, "calc(") {
			bi.OutsetComputed = resolveComputedCalcTokens(value, s.FontSize, true)
		}
	case "border-image-repeat":
		if parsed, ok := css.ParseBorderImageRepeat(value); ok {
			mergeBorderImage(&s.ensureRare().BorderImage, parsed)
		}
	case "border-image":
		applyBorderImageShorthand(s, value)
	}
}

func mergeBorderImage(dst *css.BorderImage, src css.BorderImage) {
	if src.HasSlice {
		dst.Slice, dst.SlicePct, dst.HasSlice, dst.Fill = src.Slice, src.SlicePct, src.HasSlice, src.Fill
	}
	if src.HasWidth {
		dst.Width, dst.WidthU, dst.WidthPct, dst.HasWidth = src.Width, src.WidthU, src.WidthPct, src.HasWidth
	}
	if src.HasOutset {
		dst.Outset, dst.OutsetN, dst.HasOutset = src.Outset, src.OutsetN, src.HasOutset
	}
	if src.HasRepeat {
		dst.RepeatX, dst.RepeatY, dst.HasRepeat = src.RepeatX, src.RepeatY, src.HasRepeat
	}
}

func applyBorderImageShorthand(cs *ComputedStyle, value string) {
	source, slice, width, outset, repeat, ok := css.ParseBorderImageShorthand(value)
	if !ok {
		return
	}
	var bi css.BorderImage
	bi.Source = css.ParseBorderImageSource(source)
	bi.SourceRaw = strings.TrimSpace(source)
	if slice != "" {
		s, ok := css.ParseBorderImageSlice(slice)
		if !ok {
			return
		}
		mergeBorderImage(&bi, s)
	}
	if width != "" {
		w, ok := css.ParseBorderImageWidthWithFont(width, cs.FontSize)
		if !ok {
			return
		}
		mergeBorderImage(&bi, w)
	}
	if outset != "" {
		o, ok := css.ParseBorderImageOutset(outset)
		if !ok {
			return
		}
		mergeBorderImage(&bi, o)
	}
	if repeat != "" {
		r, ok := css.ParseBorderImageRepeat(repeat)
		if !ok {
			return
		}
		mergeBorderImage(&bi, r)
	}
	cs.SetBorderImage(bi)
}
