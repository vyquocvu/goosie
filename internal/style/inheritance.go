package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func copyCounterMap(dst *ComputedStyle, src map[string]int, target *map[string]int) {
	if len(src) == 0 {
		*target = nil
		return
	}
	copied := make(map[string]int, len(src))
	for k, v := range src {
		copied[k] = v
	}
	*target = copied
}

func copyProperty(cs, src *ComputedStyle, prop string) {
	var srcRare RareStyle
	if src.Rare != nil {
		srcRare = *src.Rare
	}
	if cs == nil || src == nil {
		return
	}
	switch prop {
	case "display":
		cs.Display, cs.FlowRoot = src.Display, src.FlowRoot
	case "transition", "transition-property", "transition-duration", "transition-timing-function", "transition-delay", "transition-behavior",
		"-webkit-transition", "-webkit-transition-property", "-webkit-transition-duration", "-webkit-transition-timing-function", "-webkit-transition-delay":
		if len(src.Transitions) > 0 {
			cs.Transitions = append([]css.Transition(nil), src.Transitions...)
		} else {
			cs.Transitions = nil
		}
	case "animation", "animation-name", "animation-duration", "animation-timing-function",
		"animation-delay", "animation-iteration-count", "animation-direction",
		"animation-fill-mode", "animation-play-state",
		"-webkit-animation", "-webkit-animation-name", "-webkit-animation-duration", "-webkit-animation-timing-function",
		"-webkit-animation-delay", "-webkit-animation-iteration-count", "-webkit-animation-direction",
		"-webkit-animation-fill-mode", "-webkit-animation-play-state":
		cs.copyAnimationProperty(src, strings.TrimPrefix(prop, "-webkit-"))
	case "isolation":
		if src.Rare != nil {
			cs.ensureRare().Isolation = src.Rare.Isolation
		} else if cs.Rare != nil {
			cs.Rare.Isolation = ""
		}
	case "color":
		cs.Color = src.Color
		cs.ColorRaw = src.ColorRaw
	case "visibility":
		cs.Visibility = src.Visibility
	case "text-shadow":
		cs.TextShadow = src.TextShadow
	case "opacity":
		cs.Opacity = src.Opacity
	case "white-space":
		cs.WhiteSpace = src.WhiteSpace
	case "direction":
		cs.Direction = src.Direction
	case "unicode-bidi":
		cs.UnicodeBidi = src.UnicodeBidi
	case "text-align":
		cs.TextAlign = src.TextAlign
	case "text-transform":
		cs.TextTransform = src.TextTransform
	case "text-indent":
		cs.TextIndent = src.TextIndent
	case "letter-spacing":
		cs.LetterSpacing = src.LetterSpacing
	case "word-spacing":
		cs.WordSpacing = src.WordSpacing
	case "vertical-align":
		cs.VerticalAlign = src.VerticalAlign
	case "overflow":
		cs.Overflow, cs.OverflowX, cs.OverflowY = src.Overflow, src.OverflowX, src.OverflowY
	case "overflow-x":
		cs.OverflowX = src.OverflowX
	case "overflow-y":
		cs.OverflowY = src.OverflowY
	case "scroll-behavior":
		if src.Rare != nil {
			cs.ensureRare().ScrollBehavior = src.Rare.ScrollBehavior
		} else if cs.Rare != nil {
			cs.Rare.ScrollBehavior = ""
		}
	case "text-decoration":
		cs.TextDecoration, cs.TextDecorationStyle = src.TextDecoration, src.TextDecorationStyle
		cs.TextDecorationColor, cs.TextDecorationThickness = src.TextDecorationColor, src.TextDecorationThickness
	case "text-decoration-line":
		cs.TextDecoration = src.TextDecoration
	case "text-decoration-color":
		cs.TextDecorationColor = src.TextDecorationColor
	case "text-decoration-style":
		cs.TextDecorationStyle = src.TextDecorationStyle
	case "text-decoration-thickness":
		cs.TextDecorationThickness = src.TextDecorationThickness
	case "text-underline-offset":
		cs.TextUnderlineOffset = src.TextUnderlineOffset
	case "background", "background-color":
		cs.BackgroundColor = src.BackgroundColor
		cs.BackgroundColorRaw = src.BackgroundColorRaw
		if prop == "background" {
			cs.SetBgGradients(src.BgGradient(), src.BgRadialGradient())
			cs.BackgroundImage = src.BackgroundImage
			cs.BackgroundImageRaw = src.BackgroundImageRaw
			cs.BackgroundRepeat = src.BackgroundRepeat
			cs.BackgroundRepeatY = src.BackgroundRepeatY
			if src.Rare != nil {
				cs.ensureRare().BackgroundRepeatRaw = src.Rare.BackgroundRepeatRaw
			} else if cs.Rare != nil {
				cs.Rare.BackgroundRepeatRaw = ""
			}
			cs.BackgroundAttachment = src.BackgroundAttachment
			cs.BackgroundBlendModes = src.BackgroundBlendModes
			if src.Rare != nil {
				cs.ensureRare().BackgroundSizeRaw = src.Rare.BackgroundSizeRaw
			} else if cs.Rare != nil {
				cs.Rare.BackgroundSizeRaw = ""
			}
			if src.Rare != nil {
				cs.ensureRare().BackgroundPositionRaw = src.Rare.BackgroundPositionRaw
			} else if cs.Rare != nil {
				cs.Rare.BackgroundPositionRaw = ""
			}
			cs.BackgroundOrigin = src.BackgroundOrigin
			cs.BackgroundClip = src.BackgroundClip
			cs.BgSizeW, cs.BgSizeH = src.BgSizeW, src.BgSizeH
			cs.BgSizeWPct, cs.BgSizeHPct = src.BgSizeWPct, src.BgSizeHPct
			cs.BackgroundPosX, cs.BackgroundPosY = src.BackgroundPosX, src.BackgroundPosY
			cs.BgPosXPct, cs.BgPosYPct = src.BgPosXPct, src.BgPosYPct
			cs.BackgroundPosXMode, cs.BackgroundPosYMode = src.BackgroundPosXMode, src.BackgroundPosYMode
			if src.Rare != nil {
				r := cs.ensureRare()
				r.BackgroundPositionXRaw = src.Rare.BackgroundPositionXRaw
				r.BackgroundPositionYRaw = src.Rare.BackgroundPositionYRaw
				r.BackgroundOriginRaw = src.Rare.BackgroundOriginRaw
				r.BackgroundClipRaw = src.Rare.BackgroundClipRaw
			} else if cs.Rare != nil {
				cs.Rare.BackgroundPositionXRaw = ""
				cs.Rare.BackgroundPositionYRaw = ""
				cs.Rare.BackgroundOriginRaw = ""
				cs.Rare.BackgroundClipRaw = ""
			}
		}
	case "background-image":
		cs.SetBgGradients(src.BgGradient(), src.BgRadialGradient())
		cs.BackgroundImage = src.BackgroundImage
		cs.BackgroundImageRaw = src.BackgroundImageRaw
	case "background-repeat":
		cs.BackgroundRepeat = src.BackgroundRepeat
		cs.BackgroundRepeatY = src.BackgroundRepeatY
		if src.Rare != nil {
			cs.ensureRare().BackgroundRepeatRaw = src.Rare.BackgroundRepeatRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundRepeatRaw = ""
		}
	case "background-attachment":
		cs.BackgroundAttachment = src.BackgroundAttachment
	case "background-blend-mode":
		cs.BackgroundBlendModes = src.BackgroundBlendModes
	case "background-size":
		if src.Rare != nil {
			cs.ensureRare().BackgroundSizeRaw = src.Rare.BackgroundSizeRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundSizeRaw = ""
		}
		cs.BgSizeW, cs.BgSizeH = src.BgSizeW, src.BgSizeH
		cs.BgSizeWPct, cs.BgSizeHPct = src.BgSizeWPct, src.BgSizeHPct
	case "background-position", "background-position-x", "background-position-y":
		if src.Rare != nil {
			cs.ensureRare().BackgroundPositionRaw = src.Rare.BackgroundPositionRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundPositionRaw = ""
		}
		if src.Rare != nil {
			cs.ensureRare().BackgroundPositionXRaw = src.Rare.BackgroundPositionXRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundPositionXRaw = ""
		}
		if src.Rare != nil {
			cs.ensureRare().BackgroundPositionYRaw = src.Rare.BackgroundPositionYRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundPositionYRaw = ""
		}
		cs.BackgroundPosX, cs.BackgroundPosY = src.BackgroundPosX, src.BackgroundPosY
		cs.BgPosXPct, cs.BgPosYPct = src.BgPosXPct, src.BgPosYPct
		cs.BackgroundPosXMode, cs.BackgroundPosYMode = src.BackgroundPosXMode, src.BackgroundPosYMode
	case "background-origin":
		cs.BackgroundOrigin = src.BackgroundOrigin
		if src.Rare != nil {
			cs.ensureRare().BackgroundOriginRaw = src.Rare.BackgroundOriginRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundOriginRaw = ""
		}
	case "background-clip":
		cs.BackgroundClip = src.BackgroundClip
		if src.Rare != nil {
			cs.ensureRare().BackgroundClipRaw = src.Rare.BackgroundClipRaw
		} else if cs.Rare != nil {
			cs.Rare.BackgroundClipRaw = ""
		}
	case "align-content":
		cs.AlignContent = src.AlignContent
	case "align-items":
		cs.AlignItems = src.AlignItems
	case "align-self":
		cs.AlignSelf = src.AlignSelf
	case "justify-content":
		cs.JustifyContent = src.JustifyContent
	case "justify-items":
		cs.JustifyItems = src.JustifyItems
	case "justify-self":
		cs.JustifySelf = src.JustifySelf
	case "place-content":
		cs.AlignContent, cs.JustifyContent = src.AlignContent, src.JustifyContent
	case "place-items":
		cs.AlignItems, cs.JustifyItems = src.AlignItems, src.JustifyItems
	case "place-self":
		cs.AlignSelf, cs.JustifySelf = src.AlignSelf, src.JustifySelf
	case "overflow-wrap", "word-wrap":
		cs.OverflowWrap = src.OverflowWrap
	case "flex-direction":
		cs.FlexDirection = src.FlexDirection
	case "flex-wrap":
		cs.FlexWrap = src.FlexWrap
	case "flex-flow":
		cs.FlexDirection, cs.FlexWrap = src.FlexDirection, src.FlexWrap
	case "flex-grow":
		cs.FlexGrow = src.FlexGrow
	case "flex-shrink":
		cs.FlexShrink = src.FlexShrink
	case "flex-basis":
		cs.FlexBasis, cs.FlexBasisIntrinsic, cs.FlexBasisRaw = src.FlexBasis, src.FlexBasisIntrinsic, src.FlexBasisRaw
	case "flex-line-count":
		cs.FlexLineCount = src.FlexLineCount
	case "flex":
		cs.FlexGrow, cs.FlexShrink, cs.FlexBasis, cs.FlexBasisIntrinsic, cs.FlexBasisRaw = src.FlexGrow, src.FlexShrink, src.FlexBasis, src.FlexBasisIntrinsic, src.FlexBasisRaw
	case "order":
		cs.Order = src.Order
	case "row-gap", "grid-row-gap", "gap", "grid-gap":
		cs.RowGap = src.RowGap
		if prop == "gap" || prop == "grid-gap" {
			cs.ColumnGap, cs.ColumnGapNormal = src.ColumnGap, src.ColumnGapNormal
		}
	case "column-gap", "grid-column-gap":
		cs.ColumnGap, cs.ColumnGapNormal = src.ColumnGap, src.ColumnGapNormal
	case "grid-column":
		cs.GridColumn, cs.GridColumnSpan = src.GridColumn, src.GridColumnSpan
	case "grid-row":
		cs.GridRow, cs.GridRowSpan = src.GridRow, src.GridRowSpan
	case "grid-area":
		cs.GridRow, cs.GridRowSpan = src.GridRow, src.GridRowSpan
		cs.GridColumn, cs.GridColumnSpan = src.GridColumn, src.GridColumnSpan
	case "mask", "-webkit-mask":
		cs.MaskImage = src.MaskImage
		cs.MaskPosition = src.MaskPosition
		cs.ensureRare().MaskGradient = srcRare.MaskGradient
		cs.ensureRare().MaskRadialGradient = srcRare.MaskRadialGradient
	case "column-count", "columns":
		cs.ColumnCount = src.ColumnCount
	case "column-span":
		cs.ColumnSpanAll = src.ColumnSpanAll
	case "break-inside":
		cs.BreakInsideAvoid = src.BreakInsideAvoid
	case "position":
		cs.Position = src.Position
	case "top":
		cs.HasTop, cs.Top = src.HasTop, src.Top
	case "right":
		cs.HasRight, cs.Right = src.HasRight, src.Right
	case "bottom":
		cs.HasBottom, cs.Bottom = src.HasBottom, src.Bottom
	case "left":
		cs.HasLeft, cs.Left = src.HasLeft, src.Left
	case "inset":
		cs.HasTop, cs.Top = src.HasTop, src.Top
		cs.HasRight, cs.Right = src.HasRight, src.Right
		cs.HasBottom, cs.Bottom = src.HasBottom, src.Bottom
		cs.HasLeft, cs.Left = src.HasLeft, src.Left
		cs.TopPct, cs.RightPct, cs.BottomPct, cs.LeftPct = src.TopPct, src.RightPct, src.BottomPct, src.LeftPct
		cs.ensureRare().TopCalc, cs.ensureRare().RightCalc, cs.ensureRare().BottomCalc, cs.ensureRare().LeftCalc = srcRare.TopCalc, srcRare.RightCalc, srcRare.BottomCalc, srcRare.LeftCalc
	case "z-index":
		cs.ZIndex, cs.HasZIndex = src.ZIndex, src.HasZIndex
	case "border":
		cs.BorderTopWidth, cs.BorderRightWidth = src.BorderTopWidth, src.BorderRightWidth
		cs.BorderBottomWidth, cs.BorderLeftWidth = src.BorderBottomWidth, src.BorderLeftWidth
		cs.BorderTopStyle, cs.BorderRightStyle = src.BorderTopStyle, src.BorderRightStyle
		cs.BorderBottomStyle, cs.BorderLeftStyle = src.BorderBottomStyle, src.BorderLeftStyle
		cs.BorderTopColor, cs.BorderRightColor = src.BorderTopColor, src.BorderRightColor
		cs.BorderBottomColor, cs.BorderLeftColor = src.BorderBottomColor, src.BorderLeftColor
	case "border-top":
		cs.BorderTopWidth, cs.BorderTopStyle, cs.BorderTopColor = src.BorderTopWidth, src.BorderTopStyle, src.BorderTopColor
	case "border-right":
		cs.BorderRightWidth, cs.BorderRightStyle, cs.BorderRightColor = src.BorderRightWidth, src.BorderRightStyle, src.BorderRightColor
	case "border-bottom":
		cs.BorderBottomWidth, cs.BorderBottomStyle, cs.BorderBottomColor = src.BorderBottomWidth, src.BorderBottomStyle, src.BorderBottomColor
	case "border-left":
		cs.BorderLeftWidth, cs.BorderLeftStyle, cs.BorderLeftColor = src.BorderLeftWidth, src.BorderLeftStyle, src.BorderLeftColor
	case "border-block":
		cs.BorderTopWidth, cs.BorderBottomWidth = src.BorderTopWidth, src.BorderBottomWidth
		cs.BorderTopStyle, cs.BorderBottomStyle = src.BorderTopStyle, src.BorderBottomStyle
		cs.BorderTopColor, cs.BorderBottomColor = src.BorderTopColor, src.BorderBottomColor
	case "border-inline":
		cs.BorderLeftWidth, cs.BorderRightWidth = src.BorderLeftWidth, src.BorderRightWidth
		cs.BorderLeftStyle, cs.BorderRightStyle = src.BorderLeftStyle, src.BorderRightStyle
		cs.BorderLeftColor, cs.BorderRightColor = src.BorderLeftColor, src.BorderRightColor
	case "outline":
		cs.OutlineWidth, cs.OutlineStyle, cs.OutlineColor = src.OutlineWidth, src.OutlineStyle, src.OutlineColor
	case "outline-width":
		cs.OutlineWidth = src.OutlineWidth
	case "outline-style":
		cs.OutlineStyle = src.OutlineStyle
	case "outline-color":
		cs.OutlineColor = src.OutlineColor
	case "outline-offset":
		cs.OutlineOffset = src.OutlineOffset
	case "border-width":
		cs.BorderTopWidth = src.BorderTopWidth
		cs.BorderRightWidth = src.BorderRightWidth
		cs.BorderBottomWidth = src.BorderBottomWidth
		cs.BorderLeftWidth = src.BorderLeftWidth
	case "border-top-width":
		cs.BorderTopWidth = src.BorderTopWidth
	case "border-right-width":
		cs.BorderRightWidth = src.BorderRightWidth
	case "border-bottom-width":
		cs.BorderBottomWidth = src.BorderBottomWidth
	case "border-left-width":
		cs.BorderLeftWidth = src.BorderLeftWidth
	case "border-style":
		cs.BorderTopStyle, cs.BorderRightStyle = src.BorderTopStyle, src.BorderRightStyle
		cs.BorderBottomStyle, cs.BorderLeftStyle = src.BorderBottomStyle, src.BorderLeftStyle
	case "border-top-style":
		cs.BorderTopStyle = src.BorderTopStyle
	case "border-right-style":
		cs.BorderRightStyle = src.BorderRightStyle
	case "border-bottom-style":
		cs.BorderBottomStyle = src.BorderBottomStyle
	case "border-left-style":
		cs.BorderLeftStyle = src.BorderLeftStyle
	case "border-color":
		cs.BorderTopColor, cs.BorderRightColor = src.BorderTopColor, src.BorderRightColor
		cs.BorderBottomColor, cs.BorderLeftColor = src.BorderBottomColor, src.BorderLeftColor
	case "border-top-color":
		cs.BorderTopColor = src.BorderTopColor
	case "border-right-color":
		cs.BorderRightColor = src.BorderRightColor
	case "border-bottom-color":
		cs.BorderBottomColor = src.BorderBottomColor
	case "border-left-color":
		cs.BorderLeftColor = src.BorderLeftColor
	case "border-radius":
		cs.BorderRadius = src.BorderRadius
		cs.BorderRadiusPct = src.BorderRadiusPct
	case "border-top-left-radius":
		cs.BorderRadius[0] = src.BorderRadius[0]
		cs.BorderRadiusPct[0] = src.BorderRadiusPct[0]
	case "border-top-right-radius":
		cs.BorderRadius[1] = src.BorderRadius[1]
		cs.BorderRadiusPct[1] = src.BorderRadiusPct[1]
	case "border-bottom-right-radius":
		cs.BorderRadius[2] = src.BorderRadius[2]
		cs.BorderRadiusPct[2] = src.BorderRadiusPct[2]
	case "border-bottom-left-radius":
		cs.BorderRadius[3] = src.BorderRadius[3]
		cs.BorderRadiusPct[3] = src.BorderRadiusPct[3]
	case "box-shadow":
		cs.BoxShadow = src.BoxShadow
	case "caret-color":
		cs.CaretColor = src.CaretColor
	case "column-rule-color":
		cs.ColumnRuleColor = src.ColumnRuleColor
	case "fill":
		cs.FillColor = src.FillColor
	case "stroke":
		cs.StrokeColor = src.StrokeColor
	case "border-image", "border-image-source", "border-image-slice", "border-image-width",
		"border-image-outset", "border-image-repeat":
		cs.SetBorderImage(src.BorderImageValue())
	case "border-collapse":
		cs.BorderCollapse = src.BorderCollapse
	case "border-spacing":
		cs.BorderSpacingH, cs.BorderSpacingV = src.BorderSpacingH, src.BorderSpacingV
	case "caption-side":
		cs.CaptionSide = src.CaptionSide
	case "empty-cells":
		cs.EmptyCells = src.EmptyCells
	case "table-layout":
		cs.TableLayout = src.TableLayout
	case "counter-reset":
		copyCounterMap(cs, src.CounterReset, &cs.CounterReset)
		if src.Rare != nil {
			cs.ensureRare().CounterResetRaw = src.Rare.CounterResetRaw
		} else if cs.Rare != nil {
			cs.Rare.CounterResetRaw = ""
		}
	case "counter-set":
		copyCounterMap(cs, src.CounterSet, &cs.CounterSet)
		if src.Rare != nil {
			cs.ensureRare().CounterSetRaw = src.Rare.CounterSetRaw
		} else if cs.Rare != nil {
			cs.Rare.CounterSetRaw = ""
		}
	case "counter-increment":
		copyCounterMap(cs, src.CounterIncrement, &cs.CounterIncrement)
		if src.Rare != nil {
			cs.ensureRare().CounterIncrementRaw = src.Rare.CounterIncrementRaw
		} else if cs.Rare != nil {
			cs.Rare.CounterIncrementRaw = ""
		}
	case "list-style-type":
		cs.ListStyleType, cs.ListStyleTypeRaw = src.ListStyleType, src.ListStyleTypeRaw
	case "list-style-position":
		if src.Rare != nil {
			cs.ensureRare().ListStylePosition = src.Rare.ListStylePosition
		} else if cs.Rare != nil {
			cs.Rare.ListStylePosition = ""
		}
	case "list-style-image":
		cs.ListStyleImage = src.ListStyleImage
	case "list-style":
		cs.ListStyleType, cs.ListStyleTypeRaw = src.ListStyleType, src.ListStyleTypeRaw
		cs.ensureRare().ListStylePosition, cs.ListStyleImage = srcRare.ListStylePosition, src.ListStyleImage
	case "font-family":
		cs.FontFamily, cs.CustomFamily = src.FontFamily, src.CustomFamily
		cs.FontFamilyRaw = src.FontFamilyRaw
		cs.fontFallbacks = src.fontFallbacks
		cs.fontFallbacksReady = src.fontFallbacksReady
		cs.Lang = src.Lang
	case "font-size":
		cs.FontSize = src.FontSize
	case "font-weight":
		cs.FontWeight = src.FontWeight
	case "font-style":
		cs.FontStyle = src.FontStyle
		cs.FontStyleRaw = src.FontStyleRaw
	case "line-height":
		cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = src.LineHeight, src.LineHeightRatio, src.LineHeightEm
	case "font-variant":
		if src.Rare != nil {
			cs.ensureRare().FontVariant = src.Rare.FontVariant
		} else if cs.Rare != nil {
			cs.Rare.FontVariant = ""
		}
		cs.ensureRare().FontVariantCaps, cs.ensureRare().FontVariantLigatures = srcRare.FontVariantCaps, srcRare.FontVariantLigatures
		cs.ensureRare().FontVariantEastAsian, cs.ensureRare().FontVariantAlternates = srcRare.FontVariantEastAsian, srcRare.FontVariantAlternates
		cs.ensureRare().FontVariantPosition, cs.ensureRare().FontVariantEmoji = srcRare.FontVariantPosition, srcRare.FontVariantEmoji
		cs.FontVariantNumeric = src.FontVariantNumeric
	case "font-variant-caps":
		if src.Rare != nil {
			cs.ensureRare().FontVariantCaps = src.Rare.FontVariantCaps
		} else if cs.Rare != nil {
			cs.Rare.FontVariantCaps = ""
		}
	case "font-variant-ligatures":
		if src.Rare != nil {
			cs.ensureRare().FontVariantLigatures = src.Rare.FontVariantLigatures
		} else if cs.Rare != nil {
			cs.Rare.FontVariantLigatures = ""
		}
	case "font-variant-east-asian":
		if src.Rare != nil {
			cs.ensureRare().FontVariantEastAsian = src.Rare.FontVariantEastAsian
		} else if cs.Rare != nil {
			cs.Rare.FontVariantEastAsian = ""
		}
	case "font-variant-alternates":
		if src.Rare != nil {
			cs.ensureRare().FontVariantAlternates = src.Rare.FontVariantAlternates
		} else if cs.Rare != nil {
			cs.Rare.FontVariantAlternates = ""
		}
	case "font-variant-position":
		if src.Rare != nil {
			cs.ensureRare().FontVariantPosition = src.Rare.FontVariantPosition
		} else if cs.Rare != nil {
			cs.Rare.FontVariantPosition = ""
		}
	case "font-variant-emoji":
		if src.Rare != nil {
			cs.ensureRare().FontVariantEmoji = src.Rare.FontVariantEmoji
		} else if cs.Rare != nil {
			cs.Rare.FontVariantEmoji = ""
		}
	case "font-variant-numeric":
		cs.FontVariantNumeric = src.FontVariantNumeric
	case "font-feature-settings":
		if src.Rare != nil {
			cs.ensureRare().FontFeatureSettings = src.Rare.FontFeatureSettings
		} else if cs.Rare != nil {
			cs.Rare.FontFeatureSettings = ""
		}
	case "font-variation-settings":
		if src.Rare != nil {
			cs.ensureRare().FontVariationSettings = src.Rare.FontVariationSettings
		} else if cs.Rare != nil {
			cs.Rare.FontVariationSettings = ""
		}
	case "font-kerning":
		if src.Rare != nil {
			cs.ensureRare().FontKerning = src.Rare.FontKerning
		} else if cs.Rare != nil {
			cs.Rare.FontKerning = ""
		}
	case "font-optical-sizing":
		if src.Rare != nil {
			cs.ensureRare().FontOpticalSizing = src.Rare.FontOpticalSizing
		} else if cs.Rare != nil {
			cs.Rare.FontOpticalSizing = ""
		}
	case "font-size-adjust":
		if src.Rare != nil {
			cs.ensureRare().FontSizeAdjust = src.Rare.FontSizeAdjust
		} else if cs.Rare != nil {
			cs.Rare.FontSizeAdjust = ""
		}
	case "font-synthesis":
		if src.Rare != nil {
			cs.ensureRare().FontSynthesis = src.Rare.FontSynthesis
		} else if cs.Rare != nil {
			cs.Rare.FontSynthesis = ""
		}
	case "font-synthesis-weight":
		if src.Rare != nil {
			cs.ensureRare().FontSynthesisWeight = src.Rare.FontSynthesisWeight
		} else if cs.Rare != nil {
			cs.Rare.FontSynthesisWeight = ""
		}
	case "font-synthesis-style":
		if src.Rare != nil {
			cs.ensureRare().FontSynthesisStyle = src.Rare.FontSynthesisStyle
		} else if cs.Rare != nil {
			cs.Rare.FontSynthesisStyle = ""
		}
	case "font-synthesis-small-caps":
		if src.Rare != nil {
			cs.ensureRare().FontSynthesisSmallCaps = src.Rare.FontSynthesisSmallCaps
		} else if cs.Rare != nil {
			cs.Rare.FontSynthesisSmallCaps = ""
		}
	case "font-synthesis-position":
		if src.Rare != nil {
			cs.ensureRare().FontSynthesisPosition = src.Rare.FontSynthesisPosition
		} else if cs.Rare != nil {
			cs.Rare.FontSynthesisPosition = ""
		}
	case "font-stretch", "font-width":
		cs.ensureRare().FontStretch, cs.ensureRare().FontWidth = srcRare.FontStretch, srcRare.FontWidth
		cs.FontStretchSpecified = src.FontStretchSpecified
	case "font-language-override":
		if src.Rare != nil {
			cs.ensureRare().FontLanguageOverride = src.Rare.FontLanguageOverride
		} else if cs.Rare != nil {
			cs.Rare.FontLanguageOverride = ""
		}
	case "math-style":
		if src.Rare != nil {
			cs.ensureRare().MathStyle = src.Rare.MathStyle
		} else if cs.Rare != nil {
			cs.Rare.MathStyle = ""
		}
	case "math-depth":
		if src.Rare != nil {
			cs.ensureRare().MathDepth = src.Rare.MathDepth
		} else if cs.Rare != nil {
			cs.Rare.MathDepth = 0
		}
	case "width", "height", "inline-size", "block-size",
		"min-width", "min-height", "min-inline-size", "min-block-size",
		"max-width", "max-height", "max-inline-size", "max-block-size":
		copySizeProperty(cs, src, prop)
	case "transform", "-webkit-transform":
		if len(src.Transform) == 0 {
			cs.Transform = nil
		} else {
			cp := make([]css.TransformFunc, len(src.Transform))
			copy(cp, src.Transform)
			cs.Transform = cp
		}
	case "transform-origin", "-webkit-transform-origin":
		cs.TransformOrigin = src.TransformOrigin
	case "transform-style", "-webkit-transform-style":
		if src.Rare != nil {
			cs.ensureRare().TransformStyle = src.Rare.TransformStyle
		} else if cs.Rare != nil {
			cs.Rare.TransformStyle = ""
		}
	case "backface-visibility", "-webkit-backface-visibility":
		if src.Rare != nil {
			cs.ensureRare().BackfaceVisibility = src.Rare.BackfaceVisibility
		} else if cs.Rare != nil {
			cs.Rare.BackfaceVisibility = ""
		}
	case "perspective", "-webkit-perspective":
		if src.Rare != nil {
			cs.ensureRare().Perspective = src.Rare.Perspective
		} else if cs.Rare != nil {
			cs.Rare.Perspective = ""
		}
	case "perspective-origin", "-webkit-perspective-origin":
		if src.Rare != nil && src.Rare.PerspectiveOrigin != nil {
			o := *src.Rare.PerspectiveOrigin
			cs.ensureRare().PerspectiveOrigin = &o
		} else if cs.Rare != nil {
			cs.Rare.PerspectiveOrigin = nil
		}
	case "scale":
		if src.Rare != nil {
			cs.ensureRare().Scale = src.Rare.Scale
		} else if cs.Rare != nil {
			cs.Rare.Scale = ""
		}
	case "rotate":
		if src.Rare != nil {
			cs.ensureRare().Rotate = src.Rare.Rotate
		} else if cs.Rare != nil {
			cs.Rare.Rotate = ""
		}
	case "translate":
		if src.Rare != nil {
			cs.ensureRare().Translate = src.Rare.Translate
		} else if cs.Rare != nil {
			cs.Rare.Translate = ""
		}
	}
}

func propertyInherits(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	switch prop {
	case "color", "direction", "visibility", "white-space", "font", "font-family", "font-size",
		"font-weight", "font-style", "line-height", "font-variant", "font-variant-caps",
		"font-variant-ligatures", "font-variant-east-asian", "font-variant-alternates",
		"font-variant-position", "font-variant-emoji", "font-variant-numeric",
		"font-feature-settings", "font-variation-settings", "font-kerning", "font-optical-sizing",
		"font-size-adjust", "font-synthesis", "font-synthesis-weight", "font-synthesis-style",
		"font-synthesis-small-caps", "font-synthesis-position", "font-stretch", "font-width",
		"font-language-override", "list-style", "list-style-type", "list-style-position",
		"list-style-image", "border-collapse", "border-spacing", "caption-side", "empty-cells",
		"word-spacing", "letter-spacing", "text-align", "text-indent", "text-transform",
		"cursor", "quotes", "tab-size", "hyphens", "word-break", "overflow-wrap", "word-wrap", "writing-mode",
		"text-orientation", "pointer-events", "user-select", "accent-color", "image-rendering", "math-depth":
		return true
	}
	return false
}

func inheritFromParent(cs *ComputedStyle, parent *ComputedStyle) {
	cs.inheritedMargin = readMarginGroup(parent)
	cs.inheritedPadding = readPaddingGroup(parent)
	cs.inheritedInset = readInsetGroup(parent)
	cs.Color = parent.Color
	cs.ColorRaw = parent.ColorRaw
	cs.FontSize = parent.FontSize
	cs.rootFontSize = parent.rootFontSize
	cs.FontFamily = parent.FontFamily
	cs.FontFamilyRaw = parent.FontFamilyRaw
	cs.fontFallbacks = parent.fontFallbacks
	cs.fontFallbacksReady = parent.fontFallbacksReady
	cs.Lang = parent.Lang
	cs.CustomFamily = parent.CustomFamily
	cs.FontWeight = parent.FontWeight
	cs.FontStyle = parent.FontStyle
	cs.FontStyleRaw = parent.FontStyleRaw
	cs.LineHeight = parent.LineHeight
	cs.LineHeightRatio = parent.LineHeightRatio
	cs.TextAlign = parent.TextAlign
	if parent.Direction != "" {
		cs.Direction = parent.Direction
	} else {
		cs.Direction = "ltr"
	}
	cs.Visibility = parent.Visibility
	cs.ImageRendering = parent.ImageRendering
	cs.WhiteSpace = parent.WhiteSpace
	cs.WordSpacing = parent.WordSpacing
	cs.LetterSpacing = parent.LetterSpacing
	cs.TextIndent = parent.TextIndent
	cs.TextTransform = parent.TextTransform
	cs.TextDecoration = parent.TextDecoration
	cs.TextDecorationStyle = parent.TextDecorationStyle
	cs.TextShadow = parent.TextShadow
	switch parent.Display {
	case DisplayInline, DisplayTable, DisplayTableRow, DisplayTableRowGroup, DisplayTableHeaderGroup, DisplayTableFooterGroup:
		cs.VerticalAlign = parent.VerticalAlign
	default:
		cs.VerticalAlign = "baseline"
	}
	cs.CaptionSide = parent.CaptionSide
	cs.BorderCollapse = parent.BorderCollapse
	cs.BorderSpacingH = parent.BorderSpacingH
	cs.BorderSpacingV = parent.BorderSpacingV
	cs.ListStyleType = parent.ListStyleType
	cs.ListStyleTypeRaw = parent.ListStyleTypeRaw
	cs.ListStyleImage = parent.ListStyleImage
	if pr := parent.Rare; pr != nil && pr.hasInherited() {
		if pr.inheritedOnly {
			cs.Rare = pr
			cs.rareShared = true
		} else {
			cr := cs.ensureRare()
			cr.CounterResetRaw = pr.CounterResetRaw
			cr.CounterSetRaw = pr.CounterSetRaw
			cr.CounterIncrementRaw = pr.CounterIncrementRaw
			cr.ListStylePosition = pr.ListStylePosition
			cr.FontVariant = pr.FontVariant
			cr.FontVariantCaps = pr.FontVariantCaps
			cr.FontVariantLigatures = pr.FontVariantLigatures
			cr.FontVariantEastAsian = pr.FontVariantEastAsian
			cr.FontVariantAlternates = pr.FontVariantAlternates
			cr.FontVariantPosition = pr.FontVariantPosition
			cr.FontVariantEmoji = pr.FontVariantEmoji
			cr.FontFeatureSettings = pr.FontFeatureSettings
			cr.FontVariationSettings = pr.FontVariationSettings
			cr.FontKerning = pr.FontKerning
			cr.FontOpticalSizing = pr.FontOpticalSizing
			cr.FontSizeAdjust = pr.FontSizeAdjust
			cr.FontSynthesis = pr.FontSynthesis
			cr.FontSynthesisWeight = pr.FontSynthesisWeight
			cr.FontSynthesisStyle = pr.FontSynthesisStyle
			cr.FontSynthesisSmallCaps = pr.FontSynthesisSmallCaps
			cr.FontSynthesisPosition = pr.FontSynthesisPosition
			cr.FontStretch = pr.FontStretch
			cr.FontWidth = pr.FontWidth
			cr.FontLanguageOverride = pr.FontLanguageOverride
			cr.MathStyle = pr.MathStyle
			cr.MathDepth = pr.MathDepth
			cr.inheritedOnly = true
		}
	}
	cs.ColorScheme = parent.ColorScheme
	if len(parent.Quotes) > 0 {
		cs.Quotes = parent.Quotes
	}
	cs.AccentColor = parent.AccentColor
	cs.TextUnderlineOffset = parent.TextUnderlineOffset
	cs.TextDecorationThickness = parent.TextDecorationThickness
	cs.TextDecorationColor = parent.TextDecorationColor
	if parent.PointerEvents != "" {
		cs.PointerEvents = parent.PointerEvents
	}
	if parent.UserSelect == "none" || parent.UserSelect == "all" || parent.UserSelect == "contain" {
		cs.UserSelect = parent.UserSelect
	}
	if parent.CaretColor.A > 0 {
		cs.CaretColor = parent.CaretColor
	}
	cs.FillColor = parent.FillColor
	cs.StrokeColor = parent.StrokeColor
	if parent.WordBreak != "" {
		cs.WordBreak = parent.WordBreak
	}
	if parent.OverflowWrap != "" {
		cs.OverflowWrap = parent.OverflowWrap
	}
	if parent.Hyphens != "" {
		cs.Hyphens = parent.Hyphens
	}
	if parent.TabSize > 0 {
		cs.TabSize = parent.TabSize
	}
	if parent.WritingMode != "" {
		cs.WritingMode = parent.WritingMode
	}
	if parent.TextOrientation != "" {
		cs.TextOrientation = parent.TextOrientation
	}
	if parent.FontVariantNumeric != "" {
		cs.FontVariantNumeric = parent.FontVariantNumeric
	}
}
