package style

import (
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
)

type Display uint8

const (
	DisplayNone Display = iota
	DisplayBlock
	DisplayInline
	DisplayInlineBlock
	DisplayFlex
	DisplayInlineFlex
	DisplayListItem
	DisplayTable
	DisplayTableRow
	DisplayTableCell
	DisplayTableRowGroup
	DisplayTableHeaderGroup
	DisplayTableFooterGroup
	DisplayTableColumn
	DisplayTableColumnGroup
	DisplayTableCaption
	DisplayGrid
	DisplayInlineGrid
	DisplayContents
	DisplayInlineTable
	DisplayInlineListItem
)

func (d Display) IsInlineContainer() bool {
	return d == DisplayInline || d == DisplayInlineListItem
}

type Position uint8

const (
	PositionStatic Position = iota
	PositionRelative
	PositionAbsolute
	PositionFixed
	PositionSticky
)

type Overflow uint8

const (
	OverflowVisible Overflow = iota
	OverflowHidden
	OverflowScroll
	OverflowAuto
	OverflowClip
)

type IntrinsicSize uint8

const (
	IntrinsicSizeNone IntrinsicSize = iota
	IntrinsicSizeMinContent
	IntrinsicSizeMaxContent
	IntrinsicSizeFitContent
)

func (k IntrinsicSize) Keyword() string {
	switch k {
	case IntrinsicSizeMinContent:
		return "min-content"
	case IntrinsicSizeMaxContent:
		return "max-content"
	case IntrinsicSizeFitContent:
		return "fit-content"
	}
	return ""
}

func parseIntrinsicSizeKeyword(value string) IntrinsicSize {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "min-content":
		return IntrinsicSizeMinContent
	case "max-content":
		return IntrinsicSizeMaxContent
	case "fit-content", "-moz-fit-content":
		return IntrinsicSizeFitContent
	}
	return IntrinsicSizeNone
}

func scrollContainerOverflow(o Overflow) bool {
	return o == OverflowHidden || o == OverflowScroll || o == OverflowAuto
}

func (s *ComputedStyle) ScrollsX() bool {
	return s != nil && (scrollContainerOverflow(s.OverflowX) || scrollContainerOverflow(s.Overflow))
}

func (s *ComputedStyle) ScrollsY() bool {
	return s != nil && (scrollContainerOverflow(s.OverflowY) || scrollContainerOverflow(s.Overflow))
}

func (s *ComputedStyle) ScrollContainer() bool {
	return s.ScrollsX() || s.ScrollsY()
}

type Float uint8

const (
	FloatNone Float = iota
	FloatLeft
	FloatRight
)

type Clear uint8

const (
	ClearNone Clear = iota
	ClearLeft
	ClearRight
	ClearBoth
)

type TextAlign uint8

const (
	TextAlignStart TextAlign = iota
	TextAlignLeft
	TextAlignRight
	TextAlignCenter
	TextAlignJustify
)

type WhiteSpace uint8

const (
	WhiteSpaceNormal WhiteSpace = iota
	WhiteSpaceNowrap
	WhiteSpacePre
	WhiteSpacePrewrite
	WhiteSpacePreline
)

type FontWeight float32

const (
	WeightNormal FontWeight = 400
	WeightBold   FontWeight = 700
)

type FontStyle uint8

const (
	FontStyleNormal FontStyle = iota
	FontStyleItalic
	FontStyleOblique
)

type TextDecoration uint8

const (
	TextDecorationNone      TextDecoration = 0
	TextDecorationUnderline TextDecoration = 1 << iota
	TextDecorationOverline
	TextDecorationLineThrough
)

type TextDecorationStyle uint8

const (
	TextDecorationStyleSolid TextDecorationStyle = iota
	TextDecorationStyleDouble
	TextDecorationStyleDotted
	TextDecorationStyleDashed
	TextDecorationStyleWavy
)

type BgRepeat uint8

const (
	BgRepeatRepeat BgRepeat = iota
	BgRepeatRepeatX
	BgRepeatRepeatY
	BgRepeatNoRepeat
	BgRepeatRound
	BgRepeatSpace
)

type BgBox uint8

const (
	BgBoxBorder BgBox = iota
	BgBoxPadding
	BgBoxContent
	BgBoxText
	BgBoxBorderArea
)

type BgSize uint8

const (
	BgSizeAuto BgSize = iota
	BgSizeContain
	BgSizeCover
	BgSizeLength
)

type BgPosMode uint8

const (
	BgPosStart BgPosMode = iota
	BgPosCenter
	BgPosEnd
	BgPosLength
	BgPosStartOffset
	BgPosEndOffset
)

type BoxSizing uint8

const (
	BoxSizingContentBox BoxSizing = iota
	BoxSizingBorderBox
)

type ListStyleType uint8

const (
	ListStyleNone ListStyleType = iota
	ListStyleDisc
	ListStyleCircle
	ListStyleSquare
	ListStyleDecimal
	ListStyleDecimalLeadingZero
	ListStyleUpperRoman
	ListStyleLowerRoman
	ListStyleUpperAlpha
	ListStyleLowerAlpha
	ListStyleGeorgian
	ListStyleArmenian
)

type FlexDirection uint8

const (
	FlexRow FlexDirection = iota
	FlexRowReverse
	FlexColumn
	FlexColumnReverse
)

type FlexWrap uint8

const (
	FlexNowrap FlexWrap = iota
	FlexWrapValue
	FlexWrapReverse
	FlexWrapBalance
	FlexWrapReverseBalance
)

type StartingStyle struct {
	Opacity    float32
	HasOpacity bool
	Display    Display
	Values     map[string]string
}

type RareStyle struct {
	MaskRadialGradient       RadialGradient
	MaskGradient             Gradient
	ClipPath                 string
	Isolation                string
	BreakBefore              string
	BreakAfter               string
	BreakInside              string
	TopCalc                  string
	RightCalc                string
	BottomCalc               string
	LeftCalc                 string
	BackgroundOriginRaw      string
	BackgroundClipRaw        string
	BackgroundSizeRaw        string
	BackgroundPositionRaw    string
	BackgroundPositionXRaw   string
	BackgroundPositionYRaw   string
	BackgroundRepeatRaw      string
	ListStylePosition        string
	FlexBasisRaw             string
	CounterResetRaw          string
	CounterSetRaw            string
	CounterIncrementRaw      string
	ScrollBehavior           string
	TouchAction              string
	FontVariant              string
	FontVariantCaps          string
	FontVariantLigatures     string
	FontVariantEastAsian     string
	FontVariantAlternates    string
	FontVariantPosition      string
	FontVariantEmoji         string
	FontFeatureSettings      string
	FontVariationSettings    string
	FontKerning              string
	FontOpticalSizing        string
	FontSizeAdjust           string
	FontSynthesis            string
	FontSynthesisWeight      string
	FontSynthesisStyle       string
	FontSynthesisSmallCaps   string
	FontSynthesisPosition    string
	FontStretch              string
	FontWidth                string
	FontLanguageOverride     string
	MathStyle                string
	MathDepth                int
	BackfaceVisibility       string
	TransformStyle           string
	Perspective              string
	PerspectiveOrigin        *css.TransformOrigin
	Scale                    string
	Rotate                   string
	Translate                string
	AnchorName               string
	PositionAnchor           string
	PositionArea             string
	TopAnchor                string
	RightAnchor              string
	BottomAnchor             string
	LeftAnchor               string
	WidthAnchor              string
	HeightAnchor             string
	ViewTransitionName       string
	ScrollTimelineName       string
	ScrollTimelineAxis       string
	ViewTimelineName         string
	BorderImage              css.BorderImage
	BackgroundRadialGradient RadialGradient
	BackgroundGradient       Gradient
	Animations               css.AnimationList
	AnimationTiming          css.TimingFunc
	inheritedOnly            bool
}

func (r *RareStyle) hasInherited() bool {
	return r.CounterResetRaw != "" ||
		r.CounterSetRaw != "" ||
		r.CounterIncrementRaw != "" ||
		r.ListStylePosition != "" ||
		r.FontVariant != "" ||
		r.FontVariantCaps != "" ||
		r.FontVariantLigatures != "" ||
		r.FontVariantEastAsian != "" ||
		r.FontVariantAlternates != "" ||
		r.FontVariantPosition != "" ||
		r.FontVariantEmoji != "" ||
		r.FontFeatureSettings != "" ||
		r.FontVariationSettings != "" ||
		r.FontKerning != "" ||
		r.FontOpticalSizing != "" ||
		r.FontSizeAdjust != "" ||
		r.FontSynthesis != "" ||
		r.FontSynthesisWeight != "" ||
		r.FontSynthesisStyle != "" ||
		r.FontSynthesisSmallCaps != "" ||
		r.FontSynthesisPosition != "" ||
		r.FontStretch != "" ||
		r.FontWidth != "" ||
		r.FontLanguageOverride != "" ||
		r.MathStyle != "" ||
		r.MathDepth != 0
}

func (s *ComputedStyle) EnsureRare() *RareStyle {
	return s.ensureRare()
}

func (s *ComputedStyle) ensureRare() *RareStyle {
	if s.Rare == nil {
		s.Rare = &RareStyle{}
	} else if s.rareShared {
		r := *s.Rare
		r.inheritedOnly = false
		s.Rare = &r
		s.rareShared = false
	} else if s.Rare.inheritedOnly {
		s.Rare.inheritedOnly = false
	}
	return s.Rare
}

func (s *ComputedStyle) cloneRare() {
	if s.Rare != nil {
		r := *s.Rare
		r.inheritedOnly = false
		s.Rare = &r
		s.rareShared = false
	}
}

type ComputedStyle struct {
	Rare                    *RareStyle
	rareShared              bool
	FlexBasisRaw            string
	inheritedFont           fontGroup
	ContentParts            []ContentPart
	BoxShadow               []css.BoxShadow
	TextShadow              []css.TextShadow
	Transitions             []css.Transition
	Transform               []css.TransformFunc
	Filter                  []css.FilterFunc
	BackdropFilter          []css.FilterFunc
	Quotes                  []string
	Visibility              string
	ColorScheme             string
	ContentVisibility       string
	Contain                 string
	TextWrap                string
	ViewTimelineAxis        string
	ViewTimelineInset       string
	AnimationTimeline       string
	FontPalette             string
	FontPaletteUsed         string
	OffsetPath              string
	OffsetPosition          string
	OffsetRotate            string
	ShapeOutside            string
	WidthCalc               DeferredLength
	HeightCalc              DeferredLength
	MinWidthCalc            DeferredLength
	MinHeightCalc           DeferredLength
	MaxWidthCalc            DeferredLength
	MaxHeightCalc           DeferredLength
	BorderTopStyle          string
	BorderRightStyle        string
	BorderBottomStyle       string
	BorderLeftStyle         string
	OutlineStyle            string
	ColorRaw                string
	BackgroundColorRaw      string
	BackgroundImage         string
	MaskImage               string
	MaskRepeat              string
	MaskSize                string
	MaskPosition            string
	WillChange              string
	FontFamilyRaw           string
	fontFallbacks           string
	fontFallbacksReady      bool
	Lang                    string
	CustomFamily            string
	FontStyleRaw            string
	Direction               string
	UnicodeBidi             string
	TextTransform           string
	VerticalAlign           string
	ListStyleTypeRaw        string
	ListStyleImage          string
	BackgroundAttachment    string
	BackgroundBlendModes    []string
	BackgroundImageRaw      string
	JustifyContent          string
	JustifySelf             string
	AlignItems              string
	AlignSelf               string
	ObjectFit               string
	ImageRendering          string
	GridTemplateColumns     string
	GridTemplateRows        string
	GridTemplateAreas       string
	GridAutoFlow            string
	GridAutoColumns         string
	GridAutoRows            string
	GridArea                string
	GridColumn              string
	GridRow                 string
	JustifyItems            string
	AlignContent            string
	TableLayout             string
	CaptionSide             string
	EmptyCells              string
	Overlay                 string
	Content                 string
	ContentRaw              string
	AnimationName           string
	AnimationPlayState      string
	ContainerType           string
	ContainerName           string
	ScrollSnapType          string
	ScrollSnapStrictness    string
	ScrollSnapAlign         string
	ScrollSnapStop          string
	PointerEvents           string
	UserSelect              string
	OverscrollBehaviorX     string
	OverscrollBehaviorY     string
	WordBreak               string
	OverflowWrap            string
	Hyphens                 string
	WritingMode             string
	TextOrientation         string
	FontVariantNumeric      string
	Custom                  map[string]string
	Starting                *StartingStyle
	LineClamp               int
	ColumnCount             int
	ColumnSpanAll           bool
	Order                   int
	GridColumnSpan          int
	GridRowSpan             int
	CounterReset            map[string]int
	CounterSet              map[string]int
	CounterIncrement        map[string]int
	AnimationDuration       time.Duration
	AnimationDelay          time.Duration
	AnimationIterCount      int
	AnimationDirection      css.AnimationDirection
	AnimationFillMode       css.AnimationFillMode
	BorderRadius            [4][2]float32
	inheritedMargin         marginGroup
	inheritedInset          insetGroup
	inheritedPadding        paddingGroup
	TransformOrigin         css.TransformOrigin
	ContainIntrinsicWidth   float32
	ContainIntrinsicHeight  float32
	PositionAnchorNodeID    dom.NodeID
	OffsetDistance          float32
	ShapeMargin             float32
	ClipTop                 float32
	ClipRight               float32
	ClipBottom              float32
	ClipLeft                float32
	Opacity                 float32
	ZIndex                  int32
	Width                   float32
	Height                  float32
	MinWidth                float32
	MinHeight               float32
	MaxWidth                float32
	MaxHeight               float32
	WidthIntrinsic          IntrinsicSize
	MinWidthIntrinsic       IntrinsicSize
	MaxWidthIntrinsic       IntrinsicSize
	MarginTop               float32
	MarginRight             float32
	MarginBottom            float32
	MarginLeft              float32
	PaddingTop              float32
	PaddingRight            float32
	PaddingBottom           float32
	PaddingLeft             float32
	BorderTopWidth          float32
	BorderRightWidth        float32
	BorderBottomWidth       float32
	BorderLeftWidth         float32
	OutlineWidth            float32
	OutlineOffset           float32
	Top                     float32
	Right                   float32
	Bottom                  float32
	Left                    float32
	BgSizeW                 float32
	BgSizeH                 float32
	BackgroundPosX          float32
	BackgroundPosY          float32
	FontSize                float32
	MathFontSize            bool
	rootFontSize            float32
	fontSizeScale           float32
	fontSizeScaleSet        bool
	fontSizeScaleDescriptor bool
	FontWeight              FontWeight
	LineHeight              float32
	LineHeightRatio         float32
	LineHeightEm            float32
	TextIndent              float32
	WordSpacing             float32
	LetterSpacing           float32
	FlexGrow                float32
	FlexShrink              float32
	FlexBasis               float32
	FlexBasisIntrinsic      IntrinsicSize
	FlexLineCount           int
	RowGap                  float32
	ColumnGap               float32
	BorderSpacingH          float32
	BorderSpacingV          float32
	AspectRatio             float32
	ScrollPaddingTop        float32
	ScrollPaddingRight      float32
	ScrollPaddingBottom     float32
	ScrollPaddingLeft       float32
	ScrollMarginTop         float32
	ScrollMarginRight       float32
	ScrollMarginBottom      float32
	ScrollMarginLeft        float32
	TextUnderlineOffset     float32
	TextDecorationThickness float32
	TabSize                 float32
	CustomFontIdx           uint16
	BorderRadiusPct         [4][2]bool
	BorderTopColor          css.Color
	BorderRightColor        css.Color
	BorderBottomColor       css.Color
	BorderLeftColor         css.Color
	BorderColorCurrentMask  uint8
	OutlineColor            css.Color
	OutlineColorCurrent     bool
	Color                   css.Color
	BackgroundColor         css.Color
	AccentColor             css.Color
	TextDecorationColor     css.Color
	CaretColor              css.Color
	ColumnRuleColor         css.Color
	FillColor               css.Color
	StrokeColor             css.Color
	Display                 Display
	FlowRoot                bool
	Position                Position
	Float                   Float
	Clear                   Clear
	Overflow                Overflow
	OverflowX               Overflow
	OverflowY               Overflow
	BoxSizing               BoxSizing
	isDark                  bool
	HasClip                 bool
	HasZIndex               bool
	HeightContentSized      bool
	WidthStretch            bool
	HeightStretch           bool
	MinWidthAuto            bool
	MinHeightAuto           bool
	MarginTopAuto           bool
	MarginRightAuto         bool
	MarginBottomAuto        bool
	MarginLeftAuto          bool
	TopPct                  bool
	RightPct                bool
	BottomPct               bool
	LeftPct                 bool
	HasTop                  bool
	HasRight                bool
	HasBottom               bool
	HasLeft                 bool
	BackgroundRepeat        BgRepeat
	BackgroundRepeatY       BgRepeat
	BackgroundSize          BgSize
	BackgroundOrigin        BgBox
	BackgroundClip          BgBox
	BgSizeWPct              bool
	BgSizeHPct              bool
	BackgroundPosXMode      BgPosMode
	BackgroundPosYMode      BgPosMode
	BgPosXPct               bool
	BgPosYPct               bool
	FontFamily              frame.FontFamily
	FontStyle               FontStyle
	firstLineSpecified      uint8
	TextAlign               TextAlign
	TextDecoration          TextDecoration
	TextDecorationStyle     TextDecorationStyle
	WhiteSpace              WhiteSpace
	ListStyleType           ListStyleType
	FontStretchSpecified    bool
	FlexDirection           FlexDirection
	FlexWrap                FlexWrap
	ColumnGapNormal         bool
	BreakInsideAvoid        bool
	BorderCollapse          bool
	ContentIsString         bool
}

func InitAnonymousBlockStyle(s *ComputedStyle, parent *ComputedStyle) {
	if parent == nil {
		*s = DefaultStyle()
	} else {
		*s = *parent
		if s.Rare != nil {
			s.cloneRare()
		}
	}
	s.Display = DisplayBlock
	s.Position = PositionStatic
	s.Width = -1
	s.Height = -1
	s.MinWidth, s.MinHeight, s.MaxWidth, s.MaxHeight = 0, 0, -1, -1
	s.WidthIntrinsic = IntrinsicSizeNone
	s.MinWidthIntrinsic, s.MaxWidthIntrinsic = IntrinsicSizeNone, IntrinsicSizeNone
	s.MinWidthAuto = true
	s.MarginTop, s.MarginRight, s.MarginBottom, s.MarginLeft = 0, 0, 0, 0
	s.MarginLeftAuto, s.MarginRightAuto = false, false
	s.PaddingTop, s.PaddingRight, s.PaddingBottom, s.PaddingLeft = 0, 0, 0, 0
	s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth = 0, 0, 0, 0
	s.OutlineWidth, s.OutlineOffset = 0, 0
	s.OutlineStyle = ""
	s.OutlineColor = css.Color{}
	s.BackgroundColor = css.Color{}
	s.BackgroundImage = ""
	s.ClearBgGradients()
	s.BoxShadow = nil
	s.BorderRadius = [4][2]float32{}
	s.BorderRadiusPct = [4][2]bool{}
	s.MaskImage = ""
	if s.Rare != nil {
		s.Rare.MaskGradient = Gradient{}
		s.Rare.MaskRadialGradient = RadialGradient{}
	}
	s.MaskRepeat = ""
	s.MaskSize = ""
	s.MaskPosition = ""
	s.ClearBorderImage()
	resetAnonymousItemStyle(s)
}

func AnonymousBlockStyle(parent *ComputedStyle) *ComputedStyle {
	var s ComputedStyle
	InitAnonymousBlockStyle(&s, parent)
	return &s
}

func EstablishesFixedContainingBlock(s *ComputedStyle) bool {
	if s == nil {
		return false
	}
	if len(s.Transform) > 0 || len(s.Filter) > 0 || len(s.BackdropFilter) > 0 {
		return true
	}
	if r := s.Rare; r != nil {
		if (r.Perspective != "" && r.Perspective != "none") || (r.Scale != "" && r.Scale != "none") || (r.Rotate != "" && r.Rotate != "none") || (r.Translate != "" && r.Translate != "none") {
			return true
		}
	}
	if strings.Contains(s.Contain, "paint") || strings.Contains(s.Contain, "layout") ||
		strings.Contains(s.Contain, "strict") || strings.Contains(s.Contain, "content") {
		return true
	}
	if (s.OffsetPath != "" && !strings.EqualFold(s.OffsetPath, "none")) ||
		(s.OffsetPosition != "" && !strings.EqualFold(s.OffsetPosition, "normal") && !strings.EqualFold(s.OffsetPosition, "auto")) {
		return true
	}
	willChange := s.WillChange
	return strings.Contains(willChange, "transform") || strings.Contains(willChange, "filter") ||
		strings.Contains(willChange, "perspective") || strings.Contains(willChange, "translate") ||
		strings.Contains(willChange, "scale") || strings.Contains(willChange, "rotate") ||
		strings.Contains(willChange, "offset-path") || strings.Contains(willChange, "offset-position")
}

func resetAnonymousItemStyle(s *ComputedStyle) {
	s.FlexGrow, s.FlexShrink, s.FlexBasis = 0, 1, -1
	s.FlexBasisIntrinsic = IntrinsicSizeNone
	s.FlexBasisRaw = ""
	s.FlexLineCount = 1
	s.Order = 0
	s.AlignSelf = ""
	s.GridColumnSpan, s.GridRowSpan = 0, 0
	s.GridColumn, s.GridRow = "", ""
}

func AnonymousTableStyle(parent *ComputedStyle, d Display) *ComputedStyle {
	var s ComputedStyle
	if parent == nil {
		s = DefaultStyle()
	} else {
		s = *parent
	}
	s.Display = d
	s.Position = PositionStatic
	s.Width = -1
	s.Height = -1
	s.MinWidth, s.MinHeight, s.MaxWidth, s.MaxHeight = 0, 0, -1, -1
	s.MinWidthAuto = true
	s.FlexLineCount = 1
	s.MarginTop, s.MarginRight, s.MarginBottom, s.MarginLeft = 0, 0, 0, 0
	s.MarginLeftAuto, s.MarginRightAuto = false, false
	s.PaddingTop, s.PaddingRight, s.PaddingBottom, s.PaddingLeft = 0, 0, 0, 0
	s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth = 0, 0, 0, 0
	s.BorderRadius = [4][2]float32{}
	s.BorderRadiusPct = [4][2]bool{}
	s.OutlineWidth, s.OutlineOffset = 0, 0
	s.OutlineStyle = ""
	s.OutlineColor = css.Color{}
	s.BackgroundColor = css.Color{}
	s.BackgroundImage = ""
	s.MaskImage = ""
	if s.Rare != nil {
		s.cloneRare()
		s.Rare.MaskGradient = Gradient{}
		s.Rare.MaskRadialGradient = RadialGradient{}
	}
	s.MaskRepeat = ""
	s.MaskSize = ""
	s.MaskPosition = ""
	s.ClearBgGradients()
	s.BoxShadow = nil
	s.ClearBorderImage()
	resetAnonymousItemStyle(&s)
	return &s
}
