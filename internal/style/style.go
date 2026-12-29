package style

import (
	"math"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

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
	MaskRadialGradient     RadialGradient
	MaskGradient           Gradient
	ClipPath               string
	TopCalc                string
	RightCalc              string
	BottomCalc             string
	LeftCalc               string
	BackgroundOriginRaw    string
	BackgroundClipRaw      string
	BackgroundSizeRaw      string
	BackgroundPositionRaw  string
	BackgroundPositionXRaw string
	BackgroundPositionYRaw string
	BackgroundRepeatRaw    string
	ListStylePosition      string
	FlexBasisRaw           string
	CounterResetRaw        string
	CounterSetRaw          string
	CounterIncrementRaw    string
	ScrollBehavior         string
	TouchAction            string
	FontVariant            string
	FontVariantCaps        string
	FontVariantLigatures   string
	FontVariantEastAsian   string
	FontVariantAlternates  string
	FontVariantPosition    string
	FontVariantEmoji       string
	FontFeatureSettings    string
	FontVariationSettings  string
	FontKerning            string
	FontOpticalSizing      string
	FontSizeAdjust         string
	FontSynthesis          string
	FontSynthesisWeight    string
	FontSynthesisStyle     string
	FontSynthesisSmallCaps string
	FontSynthesisPosition  string
	FontStretch            string
	FontWidth              string
	FontLanguageOverride   string
	MathStyle              string
	MathDepth              int
	BackfaceVisibility     string
	TransformStyle         string
	Perspective            string
	Scale                  string
	Rotate                 string
	AnchorName             string
	PositionAnchor         string
	PositionArea           string
	TopAnchor              string
	RightAnchor            string
	BottomAnchor           string
	LeftAnchor             string
	WidthAnchor            string
	HeightAnchor           string
	ViewTransitionName     string
	ScrollTimelineName     string
	ScrollTimelineAxis     string
	ViewTimelineName       string
	inheritedOnly          bool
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
	Rare                     *RareStyle
	rareShared               bool
	FlexBasisRaw             string
	Animations               css.AnimationList
	BorderImage              css.BorderImage
	BackgroundRadialGradient RadialGradient
	AnimationTiming          css.TimingFunc
	inheritedFont            fontGroup
	BackgroundGradient       Gradient
	ContentParts             []ContentPart
	BoxShadow                []css.BoxShadow
	TextShadow               []css.TextShadow
	Transitions              []css.Transition
	Transform                []css.TransformFunc
	Filter                   []css.FilterFunc
	BackdropFilter           []css.FilterFunc
	Quotes                   []string
	Visibility               string
	ColorScheme              string
	ContentVisibility        string
	Contain                  string
	TextWrap                 string
	ViewTimelineAxis         string
	ViewTimelineInset        string
	AnimationTimeline        string
	FontPalette              string
	FontPaletteUsed          string
	OffsetPath               string
	OffsetRotate             string
	ShapeOutside             string
	WidthCalc                DeferredLength
	HeightCalc               DeferredLength
	MinWidthCalc             DeferredLength
	MinHeightCalc            DeferredLength
	MaxWidthCalc             DeferredLength
	MaxHeightCalc            DeferredLength
	BorderTopStyle           string
	BorderRightStyle         string
	BorderBottomStyle        string
	BorderLeftStyle          string
	OutlineStyle             string
	ColorRaw                 string
	BackgroundColorRaw       string
	BackgroundImage          string
	MaskImage                string
	MaskRepeat               string
	MaskSize                 string
	MaskPosition             string
	WillChange               string
	FontFamilyRaw            string
	fontFallbacks            string
	fontFallbacksReady       bool
	Lang                     string
	CustomFamily             string
	FontStyleRaw             string
	Direction                string
	UnicodeBidi              string
	TextTransform            string
	VerticalAlign            string
	ListStyleTypeRaw         string
	ListStyleImage           string
	BackgroundAttachment     string
	BackgroundBlendModes     []string
	BackgroundImageRaw       string
	JustifyContent           string
	JustifySelf              string
	AlignItems               string
	AlignSelf                string
	ObjectFit                string
	ImageRendering           string
	GridTemplateColumns      string
	GridTemplateRows         string
	GridTemplateAreas        string
	GridAutoFlow             string
	GridAutoColumns          string
	GridAutoRows             string
	GridArea                 string
	GridColumn               string
	GridRow                  string
	JustifyItems             string
	AlignContent             string
	TableLayout              string
	CaptionSide              string
	EmptyCells               string
	Overlay                  string
	Content                  string
	ContentRaw               string
	AnimationName            string
	AnimationPlayState       string
	ContainerType            string
	ContainerName            string
	ScrollSnapType           string
	ScrollSnapStrictness     string
	ScrollSnapAlign          string
	ScrollSnapStop           string
	PointerEvents            string
	UserSelect               string
	OverscrollBehaviorX      string
	OverscrollBehaviorY      string
	WordBreak                string
	OverflowWrap             string
	Hyphens                  string
	WritingMode              string
	TextOrientation          string
	FontVariantNumeric       string
	Custom                   map[string]string
	Starting                 *StartingStyle
	LineClamp                int
	ColumnCount              int
	ColumnSpanAll            bool
	Order                    int
	GridColumnSpan           int
	GridRowSpan              int
	CounterReset             map[string]int
	CounterSet               map[string]int
	CounterIncrement         map[string]int
	AnimationDuration        time.Duration
	AnimationDelay           time.Duration
	AnimationIterCount       int
	AnimationDirection       css.AnimationDirection
	AnimationFillMode        css.AnimationFillMode
	BorderRadius             [4][2]float32
	inheritedMargin          marginGroup
	inheritedInset           insetGroup
	inheritedPadding         paddingGroup
	TransformOrigin          css.TransformOrigin
	ContainIntrinsicWidth    float32
	ContainIntrinsicHeight   float32
	PositionAnchorNodeID     dom.NodeID
	OffsetDistance           float32
	ShapeMargin              float32
	ClipTop                  float32
	ClipRight                float32
	ClipBottom               float32
	ClipLeft                 float32
	Opacity                  float32
	ZIndex                   int32
	Width                    float32
	Height                   float32
	MinWidth                 float32
	MinHeight                float32
	MaxWidth                 float32
	MaxHeight                float32
	WidthIntrinsic           IntrinsicSize
	MinWidthIntrinsic        IntrinsicSize
	MaxWidthIntrinsic        IntrinsicSize
	MarginTop                float32
	MarginRight              float32
	MarginBottom             float32
	MarginLeft               float32
	PaddingTop               float32
	PaddingRight             float32
	PaddingBottom            float32
	PaddingLeft              float32
	BorderTopWidth           float32
	BorderRightWidth         float32
	BorderBottomWidth        float32
	BorderLeftWidth          float32
	OutlineWidth             float32
	OutlineOffset            float32
	Top                      float32
	Right                    float32
	Bottom                   float32
	Left                     float32
	BgSizeW                  float32
	BgSizeH                  float32
	BackgroundPosX           float32
	BackgroundPosY           float32
	FontSize                 float32
	MathFontSize             bool
	rootFontSize             float32
	fontSizeScale            float32
	fontSizeScaleSet         bool
	fontSizeScaleDescriptor  bool
	FontWeight               FontWeight
	LineHeight               float32
	LineHeightRatio          float32
	LineHeightEm             float32
	TextIndent               float32
	WordSpacing              float32
	LetterSpacing            float32
	FlexGrow                 float32
	FlexShrink               float32
	FlexBasis                float32
	FlexBasisIntrinsic       IntrinsicSize
	FlexLineCount            int
	RowGap                   float32
	ColumnGap                float32
	BorderSpacingH           float32
	BorderSpacingV           float32
	AspectRatio              float32
	ScrollPaddingTop         float32
	ScrollPaddingRight       float32
	ScrollPaddingBottom      float32
	ScrollPaddingLeft        float32
	ScrollMarginTop          float32
	ScrollMarginRight        float32
	ScrollMarginBottom       float32
	ScrollMarginLeft         float32
	TextUnderlineOffset      float32
	TextDecorationThickness  float32
	TabSize                  float32
	CustomFontIdx            uint16
	BorderRadiusPct          [4][2]bool
	BorderTopColor           css.Color
	BorderRightColor         css.Color
	BorderBottomColor        css.Color
	BorderLeftColor          css.Color
	OutlineColor             css.Color
	Color                    css.Color
	BackgroundColor          css.Color
	AccentColor              css.Color
	TextDecorationColor      css.Color
	CaretColor               css.Color
	ColumnRuleColor          css.Color
	FillColor                css.Color
	StrokeColor              css.Color
	Display                  Display
	FlowRoot                 bool
	Position                 Position
	Float                    Float
	Clear                    Clear
	Overflow                 Overflow
	OverflowX                Overflow
	OverflowY                Overflow
	BoxSizing                BoxSizing
	isDark                   bool
	HasClip                  bool
	HasZIndex                bool
	HeightContentSized       bool
	WidthStretch             bool
	HeightStretch            bool
	MinWidthAuto             bool
	MinHeightAuto            bool
	MarginTopAuto            bool
	MarginRightAuto          bool
	MarginBottomAuto         bool
	MarginLeftAuto           bool
	TopPct                   bool
	RightPct                 bool
	BottomPct                bool
	LeftPct                  bool
	HasTop                   bool
	HasRight                 bool
	HasBottom                bool
	HasLeft                  bool
	BackgroundRepeat         BgRepeat
	BackgroundRepeatY        BgRepeat
	BackgroundSize           BgSize
	BackgroundOrigin         BgBox
	BackgroundClip           BgBox
	BgSizeWPct               bool
	BgSizeHPct               bool
	BackgroundPosXMode       BgPosMode
	BackgroundPosYMode       BgPosMode
	BgPosXPct                bool
	BgPosYPct                bool
	FontFamily               frame.FontFamily
	FontStyle                FontStyle
	firstLineSpecified       uint8
	TextAlign                TextAlign
	TextDecoration           TextDecoration
	TextDecorationStyle      TextDecorationStyle
	WhiteSpace               WhiteSpace
	ListStyleType            ListStyleType
	FontStretchSpecified     bool
	FlexDirection            FlexDirection
	FlexWrap                 FlexWrap
	ColumnGapNormal          bool
	BreakInsideAvoid         bool
	BorderCollapse           bool
	ContentIsString          bool
}

func InitAnonymousBlockStyle(s *ComputedStyle, parent *ComputedStyle) {
	if parent == nil {
		*s = DefaultStyle()
	} else {
		*s = *parent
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
	s.BackgroundGradient = Gradient{}
	s.BackgroundRadialGradient = RadialGradient{}
	s.BoxShadow = nil
	s.BorderRadius = [4][2]float32{}
	s.BorderRadiusPct = [4][2]bool{}
	s.MaskImage = ""
	if s.Rare != nil {
		s.cloneRare()
		s.Rare.MaskGradient = Gradient{}
		s.Rare.MaskRadialGradient = RadialGradient{}
	}
	s.MaskRepeat = ""
	s.MaskSize = ""
	s.MaskPosition = ""
	s.BorderImage = css.BorderImage{}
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
		if (r.Perspective != "" && r.Perspective != "none") || (r.Scale != "" && r.Scale != "none") || (r.Rotate != "" && r.Rotate != "none") {
			return true
		}
	}
	if strings.Contains(s.Contain, "paint") || strings.Contains(s.Contain, "layout") ||
		strings.Contains(s.Contain, "strict") || strings.Contains(s.Contain, "content") {
		return true
	}
	willChange := s.WillChange
	return strings.Contains(willChange, "transform") || strings.Contains(willChange, "filter") ||
		strings.Contains(willChange, "perspective") || strings.Contains(willChange, "translate") ||
		strings.Contains(willChange, "scale") || strings.Contains(willChange, "rotate")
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
	s.BackgroundGradient = Gradient{}
	s.BackgroundRadialGradient = RadialGradient{}
	s.BoxShadow = nil
	s.BorderImage = css.BorderImage{}
	resetAnonymousItemStyle(&s)
	return &s
}

var defaultStyleTemplate = defaultStyleInit()

func DefaultStyle() ComputedStyle {
	return defaultStyleTemplate
}

func defaultStyleInit() ComputedStyle {
	return ComputedStyle{
		Display:                DisplayInline,
		Position:               PositionStatic,
		Direction:              "ltr",
		Opacity:                1.0,
		Width:                  -1,
		Height:                 -1,
		MinWidth:               0,
		MinHeight:              0,
		MaxWidth:               -1,
		MaxHeight:              -1,
		MinWidthAuto:           true,
		MinHeightAuto:          true,
		Color:                  css.Color{R: 0, G: 0, B: 0, A: 255},
		FontSize:               16,
		rootFontSize:           16,
		fontSizeScale:          1,
		fontSizeScaleSet:       true,
		FontWeight:             WeightNormal,
		LineHeight:             -1,
		FontFamily:             frame.FontTimes,
		FlexShrink:             1,
		Visibility:             "visible",
		WhiteSpace:             WhiteSpaceNormal,
		FlexBasis:              -1,
		FlexBasisIntrinsic:     IntrinsicSizeNone,
		FlexLineCount:          1,
		Content:                "normal",
		ContentRaw:             "normal",
		BackgroundOrigin:       BgBoxPadding,
		BackgroundClip:         BgBoxBorder,
		WillChange:             "auto",
		CaptionSide:            "top",
		EmptyCells:             "show",
		BorderTopWidth:         3,
		BorderRightWidth:       3,
		BorderBottomWidth:      3,
		BorderLeftWidth:        3,
		Overlay:                "none",
		ContainerType:          "normal",
		ContainerName:          "",
		ContentVisibility:      "visible",
		ContainIntrinsicWidth:  -1,
		ContainIntrinsicHeight: -1,
		TextWrap:               "wrap",
		LineClamp:              0,
		ViewTimelineAxis:       "block",
		ViewTimelineInset:      "auto",
		AnimationTimeline:      "auto",
		AnimationIterCount:     1,
		AnimationPlayState:     "running",
		TransformOrigin:        css.DefaultTransformOrigin(),
		FontPalette:            "normal",
		OffsetPath:             "none",
		OffsetDistance:         0,
		OffsetRotate:           "auto",
		ShapeOutside:           "none",
		ShapeMargin:            0,
		Quotes:                 []string{"“", "”", "‘", "’"},
		AccentColor:            css.Color{},
		AspectRatio:            0,
		ScrollSnapType:         "none",
		ScrollSnapStrictness:   "proximity",
		ScrollSnapAlign:        "none",
		ScrollSnapStop:         "normal",
		PointerEvents:          "auto",
		UserSelect:             "auto",
		CaretColor:             css.Color{},
		FillColor:              css.Color{A: 255},
		OverscrollBehaviorX:    "auto",
		OverscrollBehaviorY:    "auto",
		WordBreak:              "normal",
		OverflowWrap:           "normal",
		Hyphens:                "manual",
		TabSize:                8,
		WritingMode:            "horizontal-tb",
		ColumnGapNormal:        true,
		TextOrientation:        "mixed",
		FontVariantNumeric:     "normal",
	}
}

func (cs *ComputedStyle) syncAnimationScalars() {
	a := cs.Animations.At(0)
	cs.AnimationName = a.Name
	cs.AnimationDuration = a.Duration
	cs.AnimationTiming = a.Timing
	cs.AnimationDelay = a.Delay
	cs.AnimationIterCount = a.IterCount
	cs.AnimationDirection = a.Direction
	cs.AnimationFillMode = a.FillMode
	cs.AnimationPlayState = a.PlayState
}

func (s *ComputedStyle) UsedBorderWidths() [4]float32 {
	w := [4]float32{s.BorderTopWidth, s.BorderRightWidth, s.BorderBottomWidth, s.BorderLeftWidth}
	st := [4]string{s.BorderTopStyle, s.BorderRightStyle, s.BorderBottomStyle, s.BorderLeftStyle}
	for i, t := range st {
		if t == "" || t == "none" || t == "hidden" {
			w[i] = 0
		}
	}
	return w
}

func (cs *ComputedStyle) FontSlot() frame.FontSlot {
	if cs == nil {
		return frame.FontSlot{}
	}
	fallbacks := cs.fontFallbacks
	if !cs.fontFallbacksReady {
		fallbacks = fontSlotFallbacks(cs.FontFamilyRaw)
	}
	slot := frame.FontSlot{
		Family:        cs.FontFamily,
		Bold:          cs.FontWeight >= WeightBold,
		Italic:        cs.FontStyle != FontStyleNormal,
		Light:         cs.FontWeight > 0 && cs.FontWeight < WeightNormal,
		CustomIdx:     cs.CustomFontIdx,
		Lang:          cs.Lang,
		Fallbacks:     fallbacks,
		Palette:       cs.FontPaletteUsed,
		SizeAdjust:    cs.fontSizeScale,
		SizeAdjustSet: cs.fontSizeScaleSet && (cs.CustomFontIdx != 0 || !cs.fontSizeScaleDescriptor),
	}
	if cs.Rare != nil {
		slot.Kerning = cs.Rare.FontKerning
		slot.Features = cs.Rare.FontFeatureSettings
		if cs.Rare.FontVariantPosition != "" {
			slot.VariantPosition = strings.ToLower(strings.TrimSpace(cs.Rare.FontVariantPosition))
		}
		if cs.Rare.FontVariantEmoji != "" {
			slot.VariantEmoji = strings.ToLower(strings.TrimSpace(cs.Rare.FontVariantEmoji))
		}
		if cs.Rare.FontSynthesisPosition == "none" || cs.Rare.FontSynthesis == "none" {
			slot.NoPositionSynthesis = true
		}
	}
	if slot.Palette == "" && cs.FontPalette != "" {
		switch cs.FontPalette {
		case "normal", "light", "dark":
			slot.Palette = cs.FontPalette
		default:
			lower := strings.ToLower(strings.TrimSpace(cs.FontPalette))
			if lower == "normal" || lower == "light" || lower == "dark" {
				slot.Palette = lower
			}
		}
	}
	return slot
}

func fontSlotFallbacks(raw string) string {
	if raw == "" || strings.TrimSpace(raw) == "" {
		return ""
	}
	if !strings.ContainsRune(raw, ',') {
		return normalizeFontName(raw)
	}
	var buf [8]string
	out := buf[:0]
	var quote byte
	start := 0
	flush := func(end int) {
		name := normalizeFontName(raw[start:end])
		if name != "" && len(out) < 8 {
			out = append(out, name)
		}
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote != 0 {
			if c == quote && (i == 0 || raw[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ',':
			flush(i)
			start = i + 1
		}
	}
	flush(len(raw))
	joined := strings.Join(out, ",")
	if len(joined) > 256 {
		joined = joined[:256]
	}
	return joined
}

func primaryLangTag(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if i := strings.IndexAny(value, "-_"); i > 0 {
		value = value[:i]
	}
	if i := strings.IndexByte(value, ';'); i > 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

func elementLangValue(n *dom.Node) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == dom.NSXML && strings.EqualFold(a.Name, "xml:lang") {
			return a.Value, true
		}
	}
	if n.HasAttribute("lang") {
		return n.GetAttribute("lang"), true
	}
	return "", false
}

func hasLangAttribute(n *dom.Node) bool {
	_, ok := elementLangValue(n)
	return ok
}

func UserAgentStylesheet() *css.Stylesheet { return uaSheet }

var uaSheet = css.Parse(uaCSS)

var uaCSS = `
table {
	box-sizing: border-box;
}
html { display: block; color: light-dark(#000000, #ffffff); }
:focus-visible { outline-style: auto; }
head { display: none; }
style, script, title, meta, link, template, noscript { display: none; }
[hidden] { display: none; }
body { display: block; margin: 8px; }
div { display: block; }
hgroup { display: block; }
center { display: block; text-align: center; }
mark { background-color: #ffff00; color: #000000; }
nobr { white-space: nowrap; }
xmp, plaintext { display: block; font-family: monospace; white-space: pre; margin: 1em 0; }
span { display: inline; }
p { display: block; margin-top: 1em; margin-bottom: 1em; }
h1 { display: block; font-size: 2em; font-weight: 700; margin-top: 0.67em; margin-bottom: 0.67em; }
article h1, aside h1, nav h1, section h1 { font-size: 1.5em; margin-top: 0.83em; margin-bottom: 0.83em; }
h2 { display: block; font-size: 1.5em; font-weight: 700; margin-top: 0.83em; margin-bottom: 0.83em; }
h3 { display: block; font-size: 1.17em; font-weight: 700; margin-top: 1em; margin-bottom: 1em; }
h4 { display: block; font-weight: 700; margin-top: 1.33em; margin-bottom: 1.33em; }
h5 { display: block; font-size: 0.83em; font-weight: 700; margin-top: 1.67em; margin-bottom: 1.67em; }
h6 { display: block; font-size: 0.67em; font-weight: 700; margin-top: 2.33em; margin-bottom: 2.33em; }
ul, ol { display: block; margin-top: 1em; margin-bottom: 1em; padding-left: 40px; }
ul { list-style-type: disc; }
ol { list-style-type: decimal; }
li { display: list-item; }
a { color: light-dark(#0000ee, #9ecbff); text-decoration: underline; }
table { display: table; border-collapse: separate; border-spacing: 2px; }
thead { display: table-header-group; vertical-align: middle; }
tbody { display: table-row-group; vertical-align: middle; }
tfoot { display: table-footer-group; vertical-align: middle; }
tr { display: table-row; vertical-align: middle; }
td { display: table-cell; padding: 1px; }
th { display: table-cell; padding: 1px; font-weight: 700; }
caption { display: table-caption; text-align: center; }
colgroup { display: table-column-group; }
col { display: table-column; }
pre { display: block; white-space: pre; font-family: monospace; margin: 1em 0; }
code, kbd, samp, tt { font-family: monospace; }
blockquote { display: block; margin: 1em 40px; }
hr { display: block; margin-top: 0.5em; margin-bottom: 0.5em; border-top: 1px solid; }
br { display: inline; }
img { display: inline; }
svg { overflow: hidden; }
b, strong { font-weight: 700; }
i, em { font-style: italic; }
u { text-decoration: underline; }
small { font-size: 0.83em; }
sub { font-size: 0.83em; vertical-align: sub; }
sup { font-size: 0.83em; vertical-align: super; }
header, footer { display: block; }
nav { display: block; }
main { display: block; }
search { display: block; }
section { display: block; }
article { display: block; }
aside { display: block; }
figure { display: block; margin: 1em 40px; }
figcaption { display: block; }
details { display: block; }
summary { display: block; }
/* A closed <details> hides its remaining content without removing its layout
   boxes: CSSOM geometry APIs must still report the closed subtree's box sizes. */
details:not([open]) > *:not(summary) { content-visibility: hidden; }
dialog { display: none; position: absolute; left: 0; right: 0; margin: auto; border: solid 1px; padding: 1em; background: white; color: black; }
dialog[open] { display: block; }
[popover] { display: none; position: fixed; inset: auto; margin: auto; border: solid 1px; padding: 0.25em; background: white; color: black; }
[popover]:popover-open { display: block; }
fieldset { display: block; margin: 0 2px; padding: 0.35em 0.75em 0.625em; border: 2px groove; }
legend { display: block; padding: 0 0.25em; }
form { display: block; }
label { display: inline; }
select { display: inline-block; }
progress { display: inline-block; width: 10em; height: 1em; vertical-align: -0.2em; }
meter { display: inline-block; width: 5em; height: 1em; vertical-align: -0.2em; }
datalist { display: none; }
/* A select is a replaced control: its option list is widget data, not content.
   Without this every option paints into the page's normal flow. */
option, optgroup { display: none; }
ruby { display: inline; }
rt { display: inline-block; font-size: 50%; line-height: 1; vertical-align: super; }
rp { display: none; }
picture { display: inline; }
source { display: none; }
/* MathML Core Foundation - basic display rules for MathML elements */
math { display: inline-block; }
mrow { display: inline; }
mfrac { display: inline-flex; flex-direction: column; vertical-align: middle; text-align: center; }
msup, msub { display: inline; font-size: 0.8em; }
msqrt { display: inline-block; }

/* A text or tick control is a replaced box: Chrome gives it a box of its own
   whose size comes from the control rather than from content. The date, time
   and colour controls are replaced boxes too even though the engine has no
   picker behind them: keeping them inline collapsed each one to 0x0, so the
   border and padding a page sets on it painted nothing and the row it sat in
   lost its height (five blank bands in forms/04-advanced-inputs). */
input { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); }
/* Chromium lays every control out in its own font rather than the document's.
   Measured with getComputedStyle 2026-11-12 (standards mode, body at 16px
   sans-serif): 13.3333px weight 400 in Arial for the fields, buttons,
   selects and the colour swatch, the same size in monospace for textarea and
   the date family, and line-height normal for all of them. It belongs in the
   cascade, not in a magic height in layout, because that is the only origin an
   author can beat: a declared font-size wins here exactly as it does in the
   reference (measured 24px on a field: 258x34 there, 153x34 here - the width
   is GOOSIE-CONTROLWIDTH-001). A CSS-wide keyword in the shorthand does not
   win yet, which is GOOSIE-FONTSHORTHANDWIDE-001. */
input, select, button { font: 400 13.3333px Arial; font-style: normal; }
textarea, input[type=date], input[type=time], input[type=month],
input[type=week], input[type=datetime-local] { font: 400 13.3333px monospace; font-style: normal; }
/* The chrome each control carries: measured 2026-11-12 with getComputedStyle,
   the style, the width and the box-sizing of every side plus the background, and
   it is what turns one line of the control font into the box the reference
   draws. A text field's 21px is a 15px line with 1px of padding and a 2px
   border either side; a select's 19px is its own 17px interior inside a 1px
   solid frame; a file, tick or range control carries no border and no padding,
   and the tick and file controls are transparent because the reference is.
   inset and outset are the reference's styles, and Goosie paints both as a
   solid strip in the border colour (GOOSIE-BEVELPAINT-001): the field frame's
   rgb(118,118,118) is what the reference computes and so reads correctly as a
   flat strip, while a button's border computes to currentColor because the
   reference derives its bevel from the face colour - so the #767676 below is
   the mid-grey Goosie has always painted a button frame with, standing in for
   a bevel, not a measured colour. */
input { box-sizing: content-box; border: 2px inset rgb(118, 118, 118); padding: 1px 2px; }
input[type=date], input[type=time], input[type=month],
input[type=week], input[type=datetime-local] { border: 2px inset rgb(118, 118, 118); padding: 0 0 0 1px; }
input[type=search], input[type=button], input[type=submit], input[type=reset],
input[type=checkbox], input[type=radio], input[type=color], select, button { box-sizing: border-box; }
input[type=file], input[type=range], input[type=checkbox],
input[type=radio], input[type=image] { border: 0; padding: 0; }
input[type=file], input[type=checkbox], input[type=radio], input[type=image] { background-color: transparent; }
input[type=button], input[type=submit], input[type=reset], button { background-color: light-dark(#efefef, #3b3b3b); padding: 1px 6px; border: 2px outset #767676; }
input[type=color] { background-color: light-dark(#efefef, #3b3b3b); border: 1px solid; padding: 1px 2px; }
textarea { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); border: 1px solid rgb(118, 118, 118); padding: 2px; white-space: pre-wrap; }
textarea[wrap="off" i] { white-space: pre; }
select { display: inline-block; background-color: light-dark(#ffffff, #1c1c1c); border: 1px solid rgb(118, 118, 118); padding: 0; }
/* Chrome lays button-like inputs out as inline-level boxes that shrink-wrap
   their value label. display:inline would send them down the generic inline
   descent with no children to measure, collapsing every submit button to 0x0,
   so they are inline-block like <button> below and sized by replacedSize. */
input[type=submit], input[type=reset], input[type=button] { display: inline-block; }
input[type=hidden] { display: none; }
/* The appearance-only widgets carry UA margins, and they are not decoration:
   a checkbox's baseline sits on its bottom *border* edge, so the 3px above and
   3px below are what lift a 13px box out of a 16px strut into a 20px line at
   offset 3 (Chromium computed margins, measured 2026-11-12: checkbox 3/3/3/4,
   radio 3/3/0/5, range 2 all round). They live in the cascade rather than in
   layout because an author margin: 0 has to win, as it does in the reference. */
input[type=checkbox] { margin: 3px 3px 3px 4px; }
input[type=radio] { margin: 3px 3px 0 5px; }
input[type=range] { margin: 2px; }
/* Chrome lays a button out as an inline-level box that shrinks to its label, so
   a row of buttons sits side by side and the label centres in it. The control
   font and the platform chrome it draws that box with are the shared rules
   above, where an author font-size or border can beat them. */
button { display: inline-block; text-align: center; }
dl { display: block; margin-top: 1em; margin-bottom: 1em; }
dt { display: block; font-weight: 700; }
dd { display: block; margin-left: 40px; }
address { display: block; font-style: italic; }
/* A list hanging off another list loses its block-axis margins: the parent's
   indentation survives, only the blank line around the child goes. */
dir dir, dir dl, dir menu, dir ol, dir ul,
dl dir, dl dl, dl menu, dl ol, dl ul,
menu dir, menu dl, menu menu, menu ol, menu ul,
ol dir, ol dl, ol menu, ol ol, ol ul,
ul dir, ul dl, ul menu, ul ol, ul ul { margin-top: 0; margin-bottom: 0; }
video, canvas { display: inline-block; }
iframe { display: inline-block; }
audio { display: inline-block; }
audio:not([controls]) { display: none; }
/* SVG elements: <svg> is a replaced inline box; container and definition elements
   are not rendered directly; shape and text elements are inline within the SVG
   coordinate system. */
svg { display: inline-block; overflow: hidden; }
g, defs, symbol, clipPath, mask, pattern, marker { display: none; }
linearGradient, radialGradient, stop, filter,
feBlend, feColorMatrix, feComponentTransfer, feComposite,
feConvolveMatrix, feDiffuseLighting, feDisplacementMap, feFlood,
feGaussianBlur, feImage, feMerge, feMergeNode, feMorphology,
feOffset, feSpecularLighting, feTile, feTurbulence,
animate, animateTransform, animateMotion, set, mpath,
title, desc, metadata { display: none; }
rect, circle, ellipse, line, polyline, polygon, path { display: inline; }
text, tspan, textPath { display: inline; }
foreignObject { display: block; }
image { display: inline; }
q::before { content: open-quote; }
q::after { content: close-quote; }
`

type Viewport struct {
	W, H     float32
	DarkMode bool
}

func usedColorScheme(supported string, prefersDark bool) string {
	light, dark := false, false
	for _, token := range strings.Fields(strings.ToLower(supported)) {
		switch token {
		case "light":
			light = true
		case "dark":
			dark = true
		}
	}
	if light && dark {
		if prefersDark {
			return "dark"
		}
		return "light"
	}
	if dark {
		return "dark"
	}
	if light {
		return "light"
	}
	if prefersDark {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) effectiveColorScheme(vp Viewport) string {
	if cs != nil {
		return usedColorScheme(cs.ColorScheme, vp.DarkMode)
	}
	if vp.DarkMode {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) scheme() string {
	if cs != nil && cs.isDark {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) UsedColorScheme() string {
	return cs.scheme()
}

func inViewport(d css.Declaration, vp Viewport) css.Declaration {
	if vp.W <= 0 || vp.H <= 0 {
		return d
	}
	v := d.Parsed
	if v.Type == css.ValueLength {
		switch v.Unit {
		case "vw", "vh", "vmin", "vmax", "svw", "svh", "dvw", "dvh", "lvw", "lvh", "vi", "vb", "svmin", "svmax", "dvmin", "dvmax", "lvmin", "lvmax":
		default:
			return d
		}
		d.Parsed = css.Value{Type: css.ValueLength, Num: float64(v.ToLengthWithContext(0, vp.W, vp.H)), Unit: "px"}
		return d
	}
	if strings.IndexAny(d.Value, "vV") < 0 || strings.IndexAny(d.Value, "0123456789") < 0 {
		return d
	}
	text, ok := css.ResolveViewportUnits(d.Value, vp.W, vp.H)
	if !ok {
		return d
	}
	d.Value = text
	d.Parsed = css.ParseValue(text)
	return d
}

func inContainerUnits(d css.Declaration, cqW, cqH float32) css.Declaration {
	if cqW <= 0 {
		cqW = 1440
	}
	if cqH <= 0 {
		cqH = 900
	}
	v := d.Parsed
	if v.Type == css.ValueLength {
		switch v.Unit {
		case "cqw", "cqi", "cqh", "cqb", "cqmin", "cqmax":
			px := v.ToLengthWithContainerContext(16, 16, cqW, cqH, cqW, cqH)
			d.Parsed = css.Value{Type: css.ValueLength, Num: float64(px), Unit: "px"}
			return d
		default:
			return d
		}
	}
	if strings.IndexAny(d.Value, "cC") < 0 || strings.IndexAny(d.Value, "0123456789") < 0 {
		return d
	}
	text, ok := css.ResolveContainerUnits(d.Value, cqW, cqH)
	if !ok {
		return d
	}
	d.Value = text
	d.Parsed = css.ParseValue(text)
	return d
}

func findNearestContainerDimensions(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, float32) {
	contNode, contStyle := findQueryContainer(n, "", containerAxisInline, result)
	if contNode == nil || contStyle == nil {
		vw, vh := vp.W, vp.H
		if vw <= 0 {
			vw = 1440
		}
		if vh <= 0 {
			vh = 900
		}
		return vw, vh
	}
	return getContainerDimensions(contNode, contStyle, result, vp)
}

type containerAxes uint8

const (
	containerAxisInline containerAxes = 1 << iota
	containerAxisBlock
)

func findQueryContainer(n *dom.Node, name string, axes containerAxes, result map[dom.NodeID]*ComputedStyle) (*dom.Node, *ComputedStyle) {
	if n == nil {
		return nil, nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil || cs.Display == DisplayContents {
			continue
		}
		if name != "" && !containerNameMatches(cs.ContainerName, name) {
			continue
		}
		if axes&containerAxisBlock != 0 && cs.ContainerType != "size" {
			continue
		}
		if axes&containerAxisInline != 0 && cs.ContainerType != "inline-size" && cs.ContainerType != "size" {
			continue
		}
		return p, cs
	}
	return nil, nil
}

func findStyleContainer(n *dom.Node, name string, result map[dom.NodeID]*ComputedStyle) (*dom.Node, *ComputedStyle) {
	if n == nil {
		return nil, nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		if name != "" && !containerNameMatches(cs.ContainerName, name) {
			continue
		}
		return p, cs
	}
	return nil, nil
}

func containerNameMatches(containerName, queryName string) bool {
	for _, f := range strings.Fields(containerName) {
		if f == queryName {
			return true
		}
	}
	return false
}

func normalizeContainerName(value string) string {
	var names []string
	for _, f := range strings.Fields(value) {
		if strings.EqualFold(f, "none") {
			continue
		}
		names = append(names, f)
	}
	return strings.Join(names, " ")
}

func ContainingBlockWidth(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	return getContainingBlockWidth(n, result, vp)
}

func getContainingBlockWidth(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	if n == nil {
		if vp.W > 0 {
			return vp.W
		}
		return 1280
	}
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		ubw := cs.UsedBorderWidths()
		padBorder := cs.PaddingLeft + cs.PaddingRight + ubw[1] + ubw[3]
		if cs.Width >= 0 {
			w := cs.Width
			if cs.BoxSizing == BoxSizingBorderBox {
				w -= padBorder
			}
			if w < 0 {
				w = 0
			}
			return w
		}
		if cs.Width <= -9000 {
			pct := -10000 - cs.Width
			base := getContainingBlockWidth(p, result, vp)
			w := pct * base / 100
			if cs.BoxSizing == BoxSizingBorderBox {
				w -= padBorder
			}
			if w < 0 {
				w = 0
			}
			return w
		}
		base := getContainingBlockWidth(p, result, vp)
		w := base - containerMargin(cs.MarginLeft, cs.MarginLeftAuto) - containerMargin(cs.MarginRight, cs.MarginRightAuto) - padBorder
		w = clampContainerExtent(w, cs.MinWidth, cs.MaxWidth, base, padBorder, cs.BoxSizing == BoxSizingBorderBox)
		if w < 0 {
			w = 0
		}
		return w
	}
	if vp.W > 0 {
		return vp.W
	}
	return 1280
}

func containerMargin(m float32, auto bool) float32 {
	if auto {
		return 0
	}
	return m
}

func clampContainerExtent(v, min, max, base, padBorder float32, borderBox bool) float32 {
	if max >= 0 || max <= -9000 {
		m := max
		if m <= -9000 {
			m = (-10000 - m) * base / 100
		}
		if borderBox {
			m -= padBorder
		}
		if v > m {
			v = m
		}
	}
	if min >= 0 || min <= -9000 {
		m := min
		if m <= -9000 {
			m = (-10000 - m) * base / 100
		}
		if borderBox {
			m -= padBorder
		}
		if v < m {
			v = m
		}
	}
	return v
}

func definiteContainingHeight(n *dom.Node, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, bool) {
	for p := n.Parent; p != nil; p = p.Parent {
		cs := result[p.ID]
		if cs == nil {
			continue
		}
		ubw := cs.UsedBorderWidths()
		padBorder := cs.PaddingTop + cs.PaddingBottom + ubw[0] + ubw[2]
		if cs.Height >= 0 {
			h := cs.Height
			if cs.BoxSizing == BoxSizingBorderBox {
				h -= padBorder
			}
			if h < 0 {
				h = 0
			}
			return h, true
		}
		if cs.Height <= -9000 {
			var base float32
			var ok bool
			if p.Parent == nil || p.Parent.Parent == nil {
				base, ok = vp.H, true
				if base <= 0 {
					base = 900
				}
			} else {
				base, ok = definiteContainingHeight(p, result, vp)
			}
			if !ok {
				return 0, false
			}
			h := (-10000 - cs.Height) * base / 100
			if cs.BoxSizing == BoxSizingBorderBox {
				h -= padBorder
			}
			if h < 0 {
				h = 0
			}
			return h, true
		}
		return 0, false
	}
	return 0, false
}

func getContainerDimensions(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) (float32, float32) {
	return containerContentWidth(n, cs, result, vp), containerContentHeight(n, cs, result, vp)
}

func containerContentWidth(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	ubw := cs.UsedBorderWidths()
	padBorder := cs.PaddingLeft + cs.PaddingRight + ubw[1] + ubw[3]
	borderBox := cs.BoxSizing == BoxSizingBorderBox
	avail := getContainingBlockWidth(n, result, vp)
	var w float32
	switch {
	case cs.Width >= 0:
		w = cs.Width
		if borderBox {
			w -= padBorder
		}
	case cs.Width <= -9000:
		w = (-10000 - cs.Width) * avail / 100
		if borderBox {
			w -= padBorder
		}
	default:
		w = avail - containerMargin(cs.MarginLeft, cs.MarginLeftAuto) - containerMargin(cs.MarginRight, cs.MarginRightAuto) - padBorder
	}
	w = clampContainerExtent(w, cs.MinWidth, cs.MaxWidth, avail, padBorder, borderBox)
	if w < 0 {
		w = 0
	}
	return w
}

func containerContentHeight(n *dom.Node, cs *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport) float32 {
	ubw := cs.UsedBorderWidths()
	padBorder := cs.PaddingTop + cs.PaddingBottom + ubw[0] + ubw[2]
	borderBox := cs.BoxSizing == BoxSizingBorderBox
	var h float32
	switch {
	case cs.Height >= 0:
		h = cs.Height
		if borderBox {
			h -= padBorder
		}
	case cs.Height <= -9000:
		base, ok := definiteContainingHeight(n, result, vp)
		if !ok {
			return 0
		}
		h = (-10000 - cs.Height) * base / 100
		if borderBox {
			h -= padBorder
		}
	default:
		return 0
	}
	h = clampContainerExtent(h, cs.MinHeight, cs.MaxHeight, vp.H, padBorder, borderBox)
	if h < 0 {
		h = 0
	}
	return h
}

type containerEval struct {
	node    *dom.Node
	name    string
	hasSize bool
	width   float32
	height  float32
	style   *ComputedStyle
	result  map[dom.NodeID]*ComputedStyle
	vp      Viewport
}

func matchesContainerQuery(n *dom.Node, query string, result map[dom.NodeID]*ComputedStyle, vp Viewport) bool {
	name, cond := splitContainerName(query)
	e := containerEval{node: n, name: name, result: result, vp: vp}
	if axes := containerConditionAxes(cond); axes != 0 {
		if contNode, contStyle := findQueryContainer(n, name, axes, result); contNode != nil && contStyle != nil {
			e.hasSize = true
			e.style = contStyle
			e.width, e.height = getContainerDimensions(contNode, contStyle, result, vp)
		}
	}
	return e.condition(cond)
}

func splitContainerName(query string) (string, string) {
	query = strings.TrimSpace(query)
	i := 0
	for i < len(query) && isContainerIdentByte(query[i]) {
		i++
	}
	if i == 0 || i >= len(query) || !isContainerSpace(query[i]) {
		return "", query
	}
	token := query[:i]
	switch strings.ToLower(token) {
	case "not", "and", "or":
		return "", query
	}
	return token, strings.TrimSpace(query[i:])
}

func isContainerIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func isContainerSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func containerConditionAxes(cond string) containerAxes {
	text := strings.ToLower(stripContainerFunctionCalls(cond, "style"))
	var axes containerAxes
	if strings.Contains(text, "width") || strings.Contains(text, "inline-size") || strings.Contains(text, "aspect-ratio") || strings.Contains(text, "orientation") {
		axes |= containerAxisInline
	}
	if strings.Contains(text, "height") || strings.Contains(text, "block-size") || strings.Contains(text, "aspect-ratio") || strings.Contains(text, "orientation") {
		axes |= containerAxisBlock
	}
	return axes
}

func stripContainerFunctionCalls(s, name string) string {
	var b strings.Builder
	lower := strings.ToLower(s)
	for i := 0; i < len(s); {
		idx := strings.Index(lower[i:], name+"(")
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		idx += i
		b.WriteString(s[i:idx])
		end := containerMatchingParen(s, idx+len(name))
		if end < 0 {
			break
		}
		i = end + 1
	}
	return b.String()
}

func containerMatchingParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (e containerEval) condition(cond string) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return true
	}
	if rest, ok := trimConditionKeyword(cond, "not"); ok {
		if rest == "" || hasConditionKeyword(rest, "and") || hasConditionKeyword(rest, "or") {
			return false
		}
		return !e.operand(rest)
	}
	if parts := splitConditionKeyword(cond, "or"); len(parts) > 1 {
		if len(splitConditionKeyword(cond, "and")) > 1 {
			return false
		}
		for _, part := range parts {
			if e.operand(part) {
				return true
			}
		}
		return false
	}
	if parts := splitConditionKeyword(cond, "and"); len(parts) > 1 {
		for _, part := range parts {
			if !e.operand(part) {
				return false
			}
		}
		return true
	}
	return e.operand(cond)
}

func trimConditionKeyword(s, keyword string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < len(keyword) || !strings.EqualFold(s[:len(keyword)], keyword) {
		return "", false
	}
	rest := s[len(keyword):]
	if rest == "" {
		return "", true
	}
	if !isContainerSpace(rest[0]) {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

func hasConditionKeyword(s, keyword string) bool {
	return len(splitConditionKeyword(s, keyword)) > 1
}

func splitConditionKeyword(s, keyword string) []string {
	var parts []string
	depth := 0
	start := 0
	i := 0
	for i < len(s) {
		switch s[i] {
		case '(':
			depth++
			i++
			continue
		case ')':
			if depth > 0 {
				depth--
			}
			i++
			continue
		}
		if depth == 0 && isContainerSpace(s[i]) {
			j := i
			for j < len(s) && isContainerSpace(s[j]) {
				j++
			}
			k := j
			for k < len(s) && !isContainerSpace(s[k]) && s[k] != '(' && s[k] != ')' {
				k++
			}
			if strings.EqualFold(s[j:k], keyword) {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				i = k
				start = k
				continue
			}
			i = j
			continue
		}
		i++
	}
	return append(parts, strings.TrimSpace(s[start:]))
}

func (e containerEval) operand(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if s[0] == '(' {
		inner, ok := stripOuterParens(s)
		if !ok {
			return false
		}
		return e.condition(inner)
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "style(") && s[len(s)-1] == ')' {
		return e.styleQuery(s[len("style(") : len(s)-1])
	}
	return e.feature(s)
}

func stripOuterParens(s string) (string, bool) {
	if len(s) < 2 || s[0] != '(' {
		return "", false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(s[1:i]), i == len(s)-1
			}
		}
	}
	return "", false
}

func (e containerEval) feature(s string) bool {
	if !e.hasSize || e.style == nil {
		return false
	}
	if strings.ContainsAny(s, "<>=") {
		return evalContainerRange(s, e.width, e.height, e.style, e.vp)
	}
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return false
	}
	feature := strings.ToLower(strings.TrimSpace(s[:colon]))
	val := strings.TrimSpace(s[colon+1:])
	return evalSingleContainerFeature(feature, val, e.width, e.height, e.style, e.vp)
}

func (e containerEval) styleQuery(expr string) bool {
	_, cs := findStyleContainer(e.node, e.name, e.result)
	if cs == nil {
		return false
	}
	return evalStyleCondition(expr, cs)
}

func evalStyleCondition(expr string, cs *ComputedStyle) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true
	}
	if rest, ok := trimConditionKeyword(expr, "not"); ok {
		if rest == "" || hasConditionKeyword(rest, "and") || hasConditionKeyword(rest, "or") {
			return false
		}
		return !evalStyleOperand(rest, cs)
	}
	if parts := splitConditionKeyword(expr, "or"); len(parts) > 1 {
		if len(splitConditionKeyword(expr, "and")) > 1 {
			return false
		}
		for _, part := range parts {
			if evalStyleOperand(part, cs) {
				return true
			}
		}
		return false
	}
	if parts := splitConditionKeyword(expr, "and"); len(parts) > 1 {
		for _, part := range parts {
			if !evalStyleOperand(part, cs) {
				return false
			}
		}
		return true
	}
	return evalStyleOperand(expr, cs)
}

func evalStyleOperand(expr string, cs *ComputedStyle) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	if expr[0] == '(' {
		inner, ok := stripOuterParens(expr)
		if !ok {
			return false
		}
		return evalStyleCondition(inner, cs)
	}
	colon := strings.IndexByte(expr, ':')
	if colon < 0 {
		prop := strings.TrimSpace(expr)
		if !strings.HasPrefix(prop, "--") {
			return false
		}
		_, ok := cs.Custom[prop]
		return ok
	}
	prop := strings.TrimSpace(expr[:colon])
	val := strings.TrimSpace(expr[colon+1:])
	if !strings.HasPrefix(prop, "--") {
		return false
	}
	actual, ok := cs.Custom[prop]
	if !ok {
		return false
	}
	actual = resolveStyleCustom(cs, actual, 0)
	return normalizeStyleValue(actual) == normalizeStyleValue(val)
}

func resolveStyleCustom(cs *ComputedStyle, value string, depth int) string {
	if depth > 8 {
		return value
	}
	for {
		i := strings.Index(value, "var(")
		if i < 0 {
			return value
		}
		end := containerMatchingParen(value, i+len("var(")-1)
		if end < 0 {
			return value
		}
		inner := value[i+len("var(") : end]
		name, fallback := inner, ""
		if c := strings.IndexByte(inner, ','); c >= 0 {
			name, fallback = inner[:c], inner[c+1:]
		}
		name = strings.TrimSpace(name)
		repl, ok := cs.Custom[name]
		if !ok {
			repl = fallback
		}
		repl = resolveStyleCustom(cs, repl, depth+1)
		value = value[:i] + repl + value[end+1:]
	}
}

func normalizeStyleValue(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func evalSingleContainerFeature(feature, val string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	switch feature {
	case "min-width", "min-inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return w >= px
		}
	case "max-width", "max-inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return w <= px
		}
	case "width", "inline-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return float32(math.Abs(float64(w-px))) < 0.5
		}
	case "min-height", "min-block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return h >= px
		}
	case "max-height", "max-block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return h <= px
		}
	case "height", "block-size":
		if px, ok := containerLength(val, cs, vp); ok {
			return float32(math.Abs(float64(h-px))) < 0.5
		}
	case "orientation":
		v := strings.ToLower(strings.TrimSpace(val))
		if v == "portrait" {
			return h > w
		} else if v == "landscape" {
			return w >= h
		}
	case "min-aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return containerAspect(w, h) >= ratio
		}
	case "max-aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return containerAspect(w, h) <= ratio
		}
	case "aspect-ratio":
		if ratio, ok := parseContainerRatio(val); ok {
			return float32(math.Abs(float64(containerAspect(w, h)-ratio))) < 0.01
		}
	}
	return false
}

func parseContainerRatio(val string) (float32, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if i := strings.IndexByte(val, '/'); i >= 0 {
		num, errNum := strconv.ParseFloat(strings.TrimSpace(val[:i]), 32)
		den, errDen := strconv.ParseFloat(strings.TrimSpace(val[i+1:]), 32)
		if errNum != nil || errDen != nil || den <= 0 {
			return 0, false
		}
		return float32(num / den), true
	}
	f, err := strconv.ParseFloat(val, 32)
	if err != nil {
		return 0, false
	}
	return float32(f), true
}

func containerAspect(w, h float32) float32 {
	if h <= 0 {
		if w > 0 {
			return math.MaxFloat32
		}
		return 0
	}
	return w / h
}

func evalContainerRange(expr string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	tokens, ops := splitContainerRange(expr)
	if len(tokens) == 2 && len(ops) == 1 {
		featIdx, valIdx := 0, 1
		if !isContainerFeatureName(tokens[0]) {
			if !isContainerFeatureName(tokens[1]) {
				return false
			}
			featIdx, valIdx = 1, 0
		}
		op := ops[0]
		if featIdx == 1 {
			op = flipContainerOp(op)
		}
		return compareContainerFeature(tokens[featIdx], op, tokens[valIdx], w, h, cs, vp)
	}
	if len(tokens) == 3 && len(ops) == 2 {
		if !isContainerFeatureName(tokens[1]) {
			return false
		}
		return compareContainerFeature(tokens[1], flipContainerOp(ops[0]), tokens[0], w, h, cs, vp) &&
			compareContainerFeature(tokens[1], ops[1], tokens[2], w, h, cs, vp)
	}
	return false
}

func splitContainerRange(expr string) ([]string, []string) {
	var tokens []string
	var ops []string
	start := 0
	i := 0
	for i < len(expr) {
		if expr[i] == '<' || expr[i] == '>' || expr[i] == '=' {
			if token := strings.TrimSpace(expr[start:i]); token != "" {
				tokens = append(tokens, token)
			}
			opStart := i
			for i < len(expr) && (expr[i] == '<' || expr[i] == '>' || expr[i] == '=') {
				i++
			}
			ops = append(ops, expr[opStart:i])
			start = i
			continue
		}
		i++
	}
	if token := strings.TrimSpace(expr[start:]); token != "" {
		tokens = append(tokens, token)
	}
	return tokens, ops
}

func compareContainerFeature(name, op, val string, w, h float32, cs *ComputedStyle, vp Viewport) bool {
	dim, ok := containerFeatureValue(name, w, h)
	if !ok {
		return false
	}
	var target float32
	if strings.EqualFold(strings.TrimSpace(name), "aspect-ratio") {
		target, ok = parseContainerRatio(val)
	} else {
		target, ok = containerLength(val, cs, vp)
	}
	if !ok {
		return false
	}
	return compareDim(dim, op, target)
}

func isContainerFeatureName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "width", "inline-size", "height", "block-size", "aspect-ratio":
		return true
	}
	return false
}

func containerFeatureValue(name string, w, h float32) (float32, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "width", "inline-size":
		return w, true
	case "height", "block-size":
		return h, true
	case "aspect-ratio":
		return containerAspect(w, h), true
	}
	return 0, false
}

func flipContainerOp(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	}
	return op
}

func compareDim(dim float32, op string, target float32) bool {
	switch op {
	case "<":
		return dim < target
	case "<=":
		return dim <= target
	case ">":
		return dim > target
	case ">=":
		return dim >= target
	case "=", "==":
		return float32(math.Abs(float64(dim-target))) < 0.5
	}
	return false
}

func containerLength(val string, cs *ComputedStyle, vp Viewport) (float32, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	v := css.ParseValue(val)
	switch v.Type {
	case css.ValueLength, css.ValueNumber, css.ValueFunc:
		em, root := float32(16), float32(16)
		if cs != nil {
			if cs.FontSize > 0 {
				em = cs.FontSize
			}
			if cs.rootFontSize > 0 {
				root = cs.rootFontSize
			}
		}
		return v.ToLengthWithFullContext(em, root, vp.W, vp.H), true
	}
	return 0, false
}

func Resolve(doc *dom.Document, sheets []*css.Stylesheet, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	return ResolveViewport(doc, sheets, Viewport{}, fonts)
}

type Resolver struct {
	mu                         sync.Mutex
	index                      *ruleIndex
	incrementalInteractiveSafe bool
	hasSnapshot                bool
	snapshotViewport           Viewport
	snapshotTreeSeq            uint64
	snapshotInteractiveSeq     uint64
	snapshotStates             map[*dom.Node]uint8
	snapshotProperties         map[string]dom.PropertyDefinition
	lastResultSize             int
	hasFullResolve             bool
	lastDoc                    *dom.Document
	lastViewport               Viewport
	lastFonts                  *CustomFonts
	lastTargetID               string
}

func NewResolver(sheets []*css.Stylesheet) *Resolver {
	allSheets := make([]*css.Stylesheet, 0, len(sheets)+1)
	allSheets = append(allSheets, UserAgentStylesheet())
	allSheets = append(allSheets, sheets...)
	index := buildRuleIndex(allSheets)
	interactiveSafe, _ := interactiveSelectorSupport(index.selectors)
	return &Resolver{index: index, incrementalInteractiveSafe: interactiveSafe}
}

func (r *Resolver) ResolveViewport(doc *dom.Document, vp Viewport, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	if r == nil || r.index == nil || doc == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.index.loadDocumentProperties(doc)
	result := make(map[dom.NodeID]*ComputedStyle, r.lastResultSize)
	six := css.NewSiblingIndex()
	r.index.styleSlab = nil
	r.index.styleSlabIdx = 0
	r.index.useStyleSlab = true
	r.index.resetMPC()
	defer func() {
		r.index.useStyleSlab = false
		r.index.styleSlab = nil
		r.index.styleSlabIdx = 0
		if r.index.mpc != nil {
			clear(r.index.mpc[:])
		}
	}()
	canParallel := runtime.GOMAXPROCS(0) > 1 && !r.index.hasScope && !r.index.hasHas
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		resolveNodeTop(c, r.index, nil, result, vp, fonts, six, nil, false, canParallel, 0)
	}
	r.lastResultSize = len(result)
	r.hasFullResolve = true
	r.lastDoc = doc
	r.lastViewport = vp
	r.lastFonts = fonts
	r.lastTargetID = doc.TargetID
	doc.FullStyleDirty = false
	doc.Node.ClearStyleDirty()
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return result
}

func nodeHasHasCandidate(index *ruleIndex, n *dom.Node) bool {
	if !index.hasHas || n == nil || !n.Element() {
		return false
	}
	for _, c := range index.candidates(n) {
		if c.hasHas {
			return true
		}
	}
	return false
}

func deleteNodePseudos(pseudos map[PseudoKey]*ComputedStyle, id dom.NodeID) {
	if len(pseudos) == 0 {
		return
	}
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "before"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "after"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "first-letter"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "first-line"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "placeholder"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "selection"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "marker"})
}

func saveNodePseudos(pseudos map[PseudoKey]*ComputedStyle, dst map[PseudoKey]*ComputedStyle, id dom.NodeID) {
	if len(pseudos) == 0 {
		return
	}
	for _, name := range [...]string{"before", "after", "first-letter", "first-line", "placeholder", "selection", "marker"} {
		key := PseudoKey{NodeID: id, Pseudo: name}
		if cs, ok := pseudos[key]; ok {
			if _, saved := dst[key]; !saved {
				dst[key] = cs
			}
		}
	}
}

func (r *Resolver) ResolveViewportIncrementalDelta(doc *dom.Document, vp Viewport, fonts *CustomFonts, styles map[dom.NodeID]*ComputedStyle, pseudos map[PseudoKey]*ComputedStyle) (InteractiveResolution, bool) {
	var out InteractiveResolution
	if r == nil || r.index == nil || doc == nil {
		return out, false
	}
	if !r.hasFullResolve || styles == nil || doc.FullStyleDirty || r.lastDoc != doc || r.lastViewport != vp || r.lastFonts != fonts || r.lastTargetID != doc.TargetID || len(doc.RegisteredProperties()) > 0 {
		return out, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !doc.Node.StyleDirty && !doc.Node.ChildStyleDirty {
		return out, true
	}
	if pseudos == nil {
		pseudos = make(map[PseudoKey]*ComputedStyle)
	}
	r.index.styleSlab = nil
	r.index.styleSlabIdx = 0
	r.index.useStyleSlab = true
	r.index.resetMPC()
	defer func() {
		r.index.useStyleSlab = false
		r.index.styleSlab = nil
		r.index.styleSlabIdx = 0
		if r.index.mpc != nil {
			clear(r.index.mpc[:])
		}
	}()
	six := css.NewSiblingIndex()
	recordPrev := func(id dom.NodeID) {
		if out.PreviousStyles == nil {
			out.PreviousStyles = make(map[dom.NodeID]*ComputedStyle, 16)
		}
		if _, exists := out.PreviousStyles[id]; !exists {
			out.PreviousStyles[id] = styles[id]
			out.Nodes = append(out.Nodes, id)
		}
	}
	var walk func(n *dom.Node, force bool)
	walk = func(n *dom.Node, force bool) {
		if n == nil {
			return
		}
		if !force && !n.StyleDirty && !n.ChildStyleDirty {
			return
		}
		recompute := force || n.StyleDirty || nodeHasHasCandidate(r.index, n)
		onlyHasCheck := recompute && !force && !n.StyleDirty
		var prevStyle *ComputedStyle
		if onlyHasCheck && n.Element() {
			prevStyle = styles[n.ID]
		}
		if recompute {
			out.Visited++
			if n.Element() {
				recordPrev(n.ID)
				parentStyle := findParentStyle(n, styles)
				cs := computeStyle(n, r.index, nil, parentStyle, vp, fonts, six, styles)
				styles[n.ID] = cs
				if len(pseudos) > 0 {
					if out.PreviousPseudo == nil {
						out.PreviousPseudo = make(map[PseudoKey]*ComputedStyle)
					}
					saveNodePseudos(pseudos, out.PreviousPseudo, n.ID)
					deleteNodePseudos(pseudos, n.ID)
				}
				if r.index.pseudoMask != 0 {
					cands := r.index.candidates(n)
					resolveGeneratedPseudoStyles(n, cands, generatedPseudoMask(cands), cs, fonts, six, pseudos)
				}
			} else if n.Text() {
				if parentStyle := findParentStyle(n, styles); parentStyle != nil {
					recordPrev(n.ID)
					styles[n.ID] = inheritStyle(parentStyle)
				}
			}
		}
		n.StyleDirty = false
		n.ChildStyleDirty = false
		if n.ShadowRoot != nil {
			sub := make(map[dom.NodeID]struct{})
			collectStyleSubtree(n, sub)
			for id := range sub {
				recordPrev(id)
			}
			resolveNode(n, r.index, nil, styles, vp, fonts, six)
			return
		}
		childForce := recompute
		if onlyHasCheck && !r.index.hasHasNonSubject && prevStyle != nil && reflect.DeepEqual(prevStyle, styles[n.ID]) {
			childForce = false
		}
		hasDirtyChild := false
		if !childForce && r.index.hasHas && r.index.hasSiblingCombinator {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.StyleDirty {
					hasDirtyChild = true
					break
				}
			}
		}
		var selfStyle, textStyle *ComputedStyle
		if childForce && n.Element() {
			selfStyle = styles[n.ID]
		}
		siblingDirty := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if childForce && c.Text() && selfStyle != nil {
				if textStyle == nil {
					textStyle = inheritStyle(selfStyle)
				}
				recordPrev(c.ID)
				styles[c.ID] = textStyle
				c.StyleDirty = false
				c.ChildStyleDirty = false
				out.Visited++
				continue
			}
			forceChild := childForce || siblingDirty
			if !forceChild && !c.StyleDirty && !c.ChildStyleDirty {
				if hasDirtyChild && nodeHasHasCandidate(r.index, c) {
					walk(c, false)
				}
				continue
			}
			wasDirty := c.StyleDirty
			walk(c, forceChild)
			if r.index.hasSiblingCombinator && wasDirty && c.Element() {
				siblingDirty = true
			}
		}
	}
	doc.Node.StyleDirty = false
	doc.Node.ChildStyleDirty = false
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		walk(c, false)
	}
	r.lastResultSize = len(styles)
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return out, true
}

func (r *Resolver) ResolveViewportIncremental(doc *dom.Document, vp Viewport, fonts *CustomFonts, prevStyles map[dom.NodeID]*ComputedStyle, prevPseudos map[PseudoKey]*ComputedStyle) (map[dom.NodeID]*ComputedStyle, map[PseudoKey]*ComputedStyle, int, bool) {
	if r == nil || r.index == nil || doc == nil {
		return nil, nil, 0, false
	}
	if !r.hasFullResolve || prevStyles == nil || doc.FullStyleDirty || r.lastDoc != doc || r.lastViewport != vp || r.lastFonts != fonts || r.lastTargetID != doc.TargetID || len(doc.RegisteredProperties()) > 0 {
		styles := r.ResolveViewport(doc, vp, fonts)
		pseudos := r.ResolvePseudoElements(doc, styles, fonts)
		return styles, pseudos, len(styles), false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !doc.Node.StyleDirty && !doc.Node.ChildStyleDirty {
		return prevStyles, prevPseudos, 0, true
	}
	result := make(map[dom.NodeID]*ComputedStyle, len(prevStyles)+16)
	for k, v := range prevStyles {
		result[k] = v
	}
	pseudos := make(map[PseudoKey]*ComputedStyle, len(prevPseudos)+8)
	for k, v := range prevPseudos {
		pseudos[k] = v
	}
	six := css.NewSiblingIndex()
	visited := 0
	var walk func(n *dom.Node, force bool)
	walk = func(n *dom.Node, force bool) {
		if n == nil {
			return
		}
		if !force && !n.StyleDirty && !n.ChildStyleDirty {
			return
		}
		recompute := force || n.StyleDirty || nodeHasHasCandidate(r.index, n)
		onlyHasCheck := recompute && !force && !n.StyleDirty
		var prevStyle *ComputedStyle
		if onlyHasCheck && n.Element() {
			prevStyle = result[n.ID]
		}
		if recompute {
			visited++
			if n.Element() {
				parentStyle := findParentStyle(n, result)
				cs := computeStyle(n, r.index, nil, parentStyle, vp, fonts, six, result)
				result[n.ID] = cs
				deleteNodePseudos(pseudos, n.ID)
				if r.index.pseudoMask != 0 {
					cands := r.index.candidates(n)
					resolveGeneratedPseudoStyles(n, cands, generatedPseudoMask(cands), cs, fonts, six, pseudos)
				}
			} else if n.Text() {
				if parentStyle := findParentStyle(n, result); parentStyle != nil {
					result[n.ID] = inheritStyle(parentStyle)
				}
			}
		}
		n.StyleDirty = false
		n.ChildStyleDirty = false
		if n.ShadowRoot != nil {
			resolveNode(n, r.index, nil, result, vp, fonts, six)
			return
		}
		childForce := recompute
		if onlyHasCheck && !r.index.hasHasNonSubject && prevStyle != nil && reflect.DeepEqual(prevStyle, result[n.ID]) {
			childForce = false
		}
		hasDirtyChild := false
		if !childForce && r.index.hasHas && r.index.hasSiblingCombinator {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.StyleDirty {
					hasDirtyChild = true
					break
				}
			}
		}
		var selfStyle, textStyle *ComputedStyle
		if childForce && n.Element() {
			selfStyle = result[n.ID]
		}
		siblingDirty := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if childForce && c.Text() && selfStyle != nil {
				if textStyle == nil {
					textStyle = inheritStyle(selfStyle)
				}
				result[c.ID] = textStyle
				c.StyleDirty = false
				c.ChildStyleDirty = false
				visited++
				continue
			}
			forceChild := childForce || siblingDirty
			if !forceChild && !c.StyleDirty && !c.ChildStyleDirty {
				if hasDirtyChild && nodeHasHasCandidate(r.index, c) {
					walk(c, false)
				}
				continue
			}
			wasDirty := c.StyleDirty
			walk(c, forceChild)
			if r.index.hasSiblingCombinator && wasDirty && c.Element() {
				siblingDirty = true
			}
		}
	}
	doc.Node.StyleDirty = false
	doc.Node.ChildStyleDirty = false
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		walk(c, false)
	}
	r.lastResultSize = len(result)
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return result, pseudos, visited, true
}

func (r *Resolver) ResolvePseudoElements(doc *dom.Document, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts) map[PseudoKey]*ComputedStyle {
	if r == nil || r.index == nil || doc == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return resolvePseudoElements(doc, r.index, elementStyles, fonts)
}

func ResolveViewport(doc *dom.Document, sheets []*css.Stylesheet, vp Viewport, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	return NewResolver(sheets).ResolveViewport(doc, vp, fonts)
}

type nodeStylePair struct {
	id dom.NodeID
	cs *ComputedStyle
}

func resolveNode(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex) {
	parentStyle := findParentStyle(n, result)
	resolveNodeTop(n, index, slotted, result, vp, fonts, six, parentStyle, true, false, ancestorBloomMask(n))
}

func resolveNodeTop(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, parentStyle *ComputedStyle, hasContainer bool, canParallel bool, ancestorMask uint64) {
	if n == nil {
		return
	}
	var selfStyle *ComputedStyle
	if n.Element() {
		selfStyle = computeStyleWithContainer(n, index, slotted, parentStyle, vp, fonts, six, result, hasContainer, ancestorMask)
		ancestorMask |= nodeBloomMask(n)
		result[n.ID] = selfStyle
		if selfStyle.ContainerType != "" && selfStyle.ContainerType != "normal" {
			hasContainer = true
		}
	} else if n.Text() {
		if parentStyle != nil {
			result[n.ID] = inheritStyleWithIndex(index, parentStyle)
		}
		return
	}
	if n.ShadowRoot != nil {
		prevShadowStyle := six.InShadowStyle()
		six.SetShadowStyle(true)
		var shadowSheets []*css.Stylesheet
		collectShadowStyleSheets(n.ShadowRoot.FirstChild, &shadowSheets)
		partSheet := &css.Stylesheet{}
		for _, indexed := range index.part {
			rule := *indexed.rule
			rule.Selectors = []css.Selector{indexed.sel}
			partSheet.Rules = append(partSheet.Rules, rule)
		}
		if len(partSheet.Rules) > 0 {
			shadowSheets = append(shadowSheets, partSheet)
		}
		for _, text := range n.ShadowRoot.AdoptedStyleSheetTexts {
			if strings.TrimSpace(text) != "" {
				shadowSheets = append(shadowSheets, css.Parse(text))
			}
		}
		shadowIndex := index
		var slottedRules []*indexedSelector
		if len(shadowSheets) > 0 {
			allShadowSheets := []*css.Stylesheet{UserAgentStylesheet()}
			allShadowSheets = append(allShadowSheets, shadowSheets...)
			shadowIndex = buildRuleIndex(allShadowSheets)
			slottedRules = shadowIndex.slotted
			if n.Doc != nil {
				shadowIndex.loadDocumentProperties(n.Doc)
			}

			pSize := float32(16)
			if parentStyle != nil {
				pSize = parentStyle.FontSize
			}
			applyHostStyles(n, shadowSheets, selfStyle, pSize, vp, fonts, six)
		}
		for sc := n.ShadowRoot.FirstChild; sc != nil; sc = sc.NextSibling {
			resolveNodeTop(sc, shadowIndex, nil, result, vp, fonts, six, selfStyle, true, false, ^uint64(0))
		}
		for sc := n.ShadowRoot.FirstChild; sc != nil; sc = sc.NextSibling {
			sc.ClearStyleDirty()
		}
		six.SetShadowStyle(prevShadowStyle)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			parentForChild := selfStyle
			if slot := c.AssignedSlot(); slot != nil {
				if cs, ok := result[slot.ID]; ok {
					parentForChild = cs
				}
			}
			resolveNodeTop(c, index, slottedRules, result, vp, fonts, six, parentForChild, true, false, ancestorMask)
		}
		return
	}
	if canParallel && !hasContainer && selfStyle != nil && slotted == nil {
		elemKids := 0
		hasShadow := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() {
				elemKids++
				if c.ShadowRoot != nil {
					hasShadow = true
					break
				}
			}
		}
		if !hasShadow && elemKids >= 32 {
			resolveChildrenParallel(n, elemKids, index, selfStyle, result, vp, fonts, ancestorMask)
			return
		}
	}
	var textStyle *ComputedStyle
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() && selfStyle != nil {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, selfStyle)
			}
			result[c.ID] = textStyle
			continue
		}
		resolveNodeTop(c, index, nil, result, vp, fonts, six, selfStyle, hasContainer, canParallel, ancestorMask)
	}
}

func resolveChildrenParallel(parent *dom.Node, elemKids int, index *ruleIndex, parentStyle *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, ancestorMask uint64) {
	kids := make([]*dom.Node, 0, elemKids)
	var textStyle *ComputedStyle
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, parentStyle)
			}
			result[c.ID] = textStyle
			continue
		}
		if c.Element() {
			_ = c.ClassList()
			kids = append(kids, c)
		}
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > len(kids) {
		workers = len(kids)
	}
	if workers < 2 {
		six := css.NewSiblingIndex()
		for _, c := range kids {
			resolveNodeTop(c, index, nil, result, vp, fonts, six, parentStyle, false, false, ancestorMask)
		}
		return
	}
	chunks := make([][]nodeStylePair, workers)
	fallbacks := make([]map[dom.NodeID]*ComputedStyle, workers)
	var wg sync.WaitGroup
	chunkSize := (len(kids) + workers - 1) / workers
	for w := 0; w < workers; w++ {
		start := w * chunkSize
		if start >= len(kids) {
			break
		}
		end := start + chunkSize
		if end > len(kids) {
			end = len(kids)
		}
		wg.Add(1)
		go func(wi int, slice []*dom.Node) {
			defer wg.Done()
			wIdx := index.workerClone()
			wSix := css.NewSiblingIndex()
			local := make([]nodeStylePair, 0, len(slice)*4)
			var localMap map[dom.NodeID]*ComputedStyle
			for _, c := range slice {
				resolveSubtreeLocal(c, wIdx, parentStyle, vp, fonts, wSix, &local, &localMap, ancestorMask)
			}
			chunks[wi] = local
			fallbacks[wi] = localMap
		}(w, kids[start:end])
	}
	wg.Wait()
	for _, ch := range chunks {
		for _, p := range ch {
			result[p.id] = p.cs
		}
	}
	for _, fm := range fallbacks {
		for id, cs := range fm {
			result[id] = cs
		}
	}
}

func resolveSubtreeLocal(n *dom.Node, index *ruleIndex, parentStyle *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, out *[]nodeStylePair, fallback *map[dom.NodeID]*ComputedStyle, ancestorMask uint64) {
	if n == nil {
		return
	}
	if n.Text() {
		if parentStyle != nil {
			*out = append(*out, nodeStylePair{id: n.ID, cs: inheritStyleWithIndex(index, parentStyle)})
		}
		return
	}
	if !n.Element() {
		return
	}
	if n.ShadowRoot != nil {
		if *fallback == nil {
			*fallback = make(map[dom.NodeID]*ComputedStyle, 32)
		}
		resolveNodeTop(n, index, nil, *fallback, vp, fonts, six, parentStyle, true, false, ancestorMask)
		return
	}
	selfStyle := computeStyleWithContainer(n, index, nil, parentStyle, vp, fonts, six, nil, false, ancestorMask)
	*out = append(*out, nodeStylePair{id: n.ID, cs: selfStyle})
	childMask := ancestorMask | nodeBloomMask(n)
	if selfStyle.ContainerType != "" && selfStyle.ContainerType != "normal" {
		if *fallback == nil {
			*fallback = make(map[dom.NodeID]*ComputedStyle, 32)
		}
		(*fallback)[n.ID] = selfStyle
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			resolveNodeTop(c, index, nil, *fallback, vp, fonts, six, selfStyle, true, false, childMask)
		}
		return
	}
	var textStyle *ComputedStyle
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, selfStyle)
			}
			*out = append(*out, nodeStylePair{id: c.ID, cs: textStyle})
			continue
		}
		if c.Element() {
			resolveSubtreeLocal(c, index, selfStyle, vp, fonts, six, out, fallback, childMask)
		}
	}
}

func slottedRulesFor(n *dom.Node) []*indexedSelector {
	if n == nil || n.Parent == nil || n.Parent.ShadowRoot == nil || n.AssignedSlot() == nil {
		return nil
	}
	var sheets []*css.Stylesheet
	collectShadowStyleSheets(n.Parent.ShadowRoot.FirstChild, &sheets)
	for _, text := range n.Parent.ShadowRoot.AdoptedStyleSheetTexts {
		if strings.TrimSpace(text) != "" {
			sheets = append(sheets, css.Parse(text))
		}
	}
	if len(sheets) == 0 {
		return nil
	}
	return buildRuleIndex(sheets).slotted
}

func collectShadowStyleSheets(root *dom.Node, sheets *[]*css.Stylesheet) {
	for c := root; c != nil; c = c.NextSibling {
		if c.Element() && c.Data == "style" {
			text := c.TextContent()
			if strings.TrimSpace(text) != "" {
				*sheets = append(*sheets, css.Parse(text))
			}
		}
		if c.FirstChild != nil {
			collectShadowStyleSheets(c.FirstChild, sheets)
		}
	}
}

func applyHostStyles(n *dom.Node, shadowSheets []*css.Stylesheet, cs *ComputedStyle, parentFontSize float32, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex) {
	if cs == nil || n == nil {
		return
	}
	var normal, important []cascadeEntry
	order := 0
	for _, sheet := range shadowSheets {
		for i := range sheet.Rules {
			rule := &sheet.Rules[i]
			matches := false
			for _, sel := range rule.Selectors {
				if sel.MatchesIndexed(n, six) {
					matches = true
					break
				}
			}
			if matches {
				for _, d := range rule.Declarations {
					e := cascadeEntry{
						decl:       inViewport(d, vp),
						origin:     2,
						layerOrder: 0,
						order:      order,
					}
					order++
					if d.Important {
						important = append(important, e)
					} else {
						normal = append(normal, e)
					}
				}
			}
		}
	}
	sortCascade(normal)
	sortCascade(important)
	vars := expanderFor(cs.Custom, normal, important, nil)
	if winner, ok := winningDeclValue("writing-mode", normal, important); ok {
		preResolveWritingMode(cs, nil, winner, vars)
	}
	for _, e := range normal {
		applyCascadeEntry(cs, nil, e, parentFontSize, vars, fonts)
	}
	for _, e := range important {
		applyCascadeEntry(cs, nil, e, parentFontSize, vars, fonts)
	}
}

func findParentStyle(n *dom.Node, result map[dom.NodeID]*ComputedStyle) *ComputedStyle {
	if slot := n.AssignedSlot(); slot != nil {
		if cs, ok := result[slot.ID]; ok {
			return cs
		}
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if cs, ok := result[p.ID]; ok {
			return cs
		}
	}
	return nil
}

func inheritStyle(parent *ComputedStyle) *ComputedStyle {
	return inheritStyleWithIndex(nil, parent)
}

func inheritStyleWithIndex(index *ruleIndex, parent *ComputedStyle) *ComputedStyle {
	if (parent.Display == DisplayInline || parent.Display == DisplayInlineListItem) && parent.Position == PositionStatic {
		return parent
	}
	switch parent.Display {
	case DisplayBlock, DisplayListItem, DisplayInlineBlock:
		if parent.Float == FloatNone && parent.Position == PositionStatic && parent.firstLineSpecified == 0 && (parent.VerticalAlign == "" || parent.VerticalAlign == "baseline") {
			return parent
		}
	}
	if index != nil && index.useStyleSlab {
		if index.styleSlabIdx >= len(index.styleSlab) {
			index.styleSlab = make([]ComputedStyle, 64)
			index.styleSlabIdx = 0
		}
		cs := &index.styleSlab[index.styleSlabIdx]
		index.styleSlabIdx++
		*cs = *parent
		cs.Display = DisplayInline
		cs.Float = FloatNone
		cs.Position = PositionStatic
		cs.firstLineSpecified = 0
		if parent.Display != DisplayInline {
			cs.VerticalAlign = "baseline"
		}
		return cs
	}
	cs := *parent
	cs.Display = DisplayInline
	cs.Float = FloatNone
	cs.Position = PositionStatic
	cs.firstLineSpecified = 0
	if parent.Display != DisplayInline {
		cs.VerticalAlign = "baseline"
	}
	return &cs
}

type cascadeEntry struct {
	decl       css.Declaration
	origin     int
	layerOrder int
	scopeDist  int
	a, b, c    int
	order      int
}

func layerPrecedenceRank(layerOrder int, important bool) int {
	if !important {
		if layerOrder == 0 {
			return 1_000_000_000
		}
		return layerOrder
	}
	if layerOrder == 0 {
		return 0
	}
	return 1_000_000_000 - layerOrder
}

func (e cascadeEntry) before(o cascadeEntry) bool {
	if e.origin != o.origin {
		return e.origin < o.origin
	}
	if e.origin > 0 {
		rE := layerPrecedenceRank(e.layerOrder, e.decl.Important)
		rO := layerPrecedenceRank(o.layerOrder, o.decl.Important)
		if rE != rO {
			return rE < rO
		}
	}
	if e.a != o.a {
		return e.a < o.a
	}
	if e.b != o.b {
		return e.b < o.b
	}
	if e.c != o.c {
		return e.c < o.c
	}
	if e.scopeDist != o.scopeDist {
		if e.scopeDist == 0 && o.scopeDist > 0 {
			return true
		}
		if e.scopeDist > 0 && o.scopeDist == 0 {
			return false
		}
		return e.scopeDist > o.scopeDist
	}
	return e.order < o.order
}

func sortCascade(entries []cascadeEntry) {
	if len(entries) < 2 {
		return
	}
	slices.SortStableFunc(entries, func(a, b cascadeEntry) int {
		if a.before(b) {
			return -1
		}
		if b.before(a) {
			return 1
		}
		return 0
	})
}

func capSlice(s []cascadeEntry) int {
	return cap(s)
}

func computeStyle(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, parent *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, result map[dom.NodeID]*ComputedStyle) *ComputedStyle {
	return computeStyleWithContainer(n, index, slotted, parent, vp, fonts, six, result, true, ^uint64(0))
}

func computeStyleWithContainer(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, parent *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, result map[dom.NodeID]*ComputedStyle, hasContainer bool, ancestorMask uint64) *ComputedStyle {
	var normal, important []cascadeEntry
	order := index.declCount
	cands := index.candidates(n)
	matched := cands[:0]
	var startingMatched []*indexedSelector
	ruleDecls, ruleImportant := 0, 0
	for _, cand := range cands {
		if cand.rule.StartingStyle {
			startingMatched = append(startingMatched, cand)
			continue
		}
		if cand.rule.ScopeRoot != "" || cand.rule.ScopeLimit != "" {
			var rootNode *dom.Node
			if cand.rule.ScopeRoot == "" {
				if n.Doc != nil {
					rootNode = &n.Doc.Node
				}
			} else {
				rootSel := css.ParseSelector(cand.rule.ScopeRoot)
				if rootSel.Matches(n) {
					rootNode = n
				} else {
					for cur := n.Parent; cur != nil; cur = cur.Parent {
						if cur.Element() && rootSel.Matches(cur) {
							rootNode = cur
							break
						}
					}
				}
			}
			if rootNode == nil {
				continue
			}
			if cand.rule.ScopeLimit != "" {
				limitSel := css.ParseSelector(cand.rule.ScopeLimit)
				blocked := false
				for cur := n; cur != nil && cur != rootNode; cur = cur.Parent {
					if cur.Element() && limitSel.Matches(cur) {
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
			}
			rootNode.IsScopeRoot = true
			matchedSel := cand.sel.MatchesIndexed(n, six)
			rootNode.IsScopeRoot = false
			if !matchedSel {
				continue
			}
		} else {
			if !cand.hasPart && (ancestorMask&cand.ancestorMask) != cand.ancestorMask {
				continue
			}
			matchedSelector := cand.sel.MatchesIndexed(n, six)
			if !matchedSelector && cand.hasPart {
				for host := n.Parent; host != nil; host = host.Parent {
					if host.ShadowRoot != nil && isShadowDescendant(host, n) && cand.sel.MatchesPart(host, n) {
						matchedSelector = true
						break
					}
				}
			}
			if !matchedSelector {
				continue
			}
		}
		if cand.rule.ContainerQuery != "" && !matchesContainerQuery(n, cand.rule.ContainerQuery, result, vp) {
			continue
		}
		matched = append(matched, cand)
		for _, d := range cand.rule.Declarations {
			ruleDecls++
			if d.Important {
				ruleImportant++
			}
		}
	}

	var inlineDecls []css.Declaration
	if inline := n.GetAttribute("style"); inline != "" {
		inlineDecls = parseInlineDeclarations(inline)
	}

	hintDecls := presentationalHints(n, vp.W)

	mpcEligible := index != nil && index.mpc != nil && !hasLangAttribute(n) &&
		len(inlineDecls) == 0 && len(hintDecls) == 0 &&
		len(slotted) == 0 && len(startingMatched) == 0 &&
		(!hasContainer || !index.hasContainerQuery) && !index.hasScope &&
		n.ShadowRoot == nil &&
		!(n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table")
	mpcSlot := -1
	if mpcEligible {
		var cached *ComputedStyle
		cached, mpcSlot = index.lookupMPC(parent, matched)
		if cached != nil {
			return cached
		}
	}

	cs := index.allocStyle()
	if parent != nil {
		inheritFromParent(cs, parent)
	}
	if lang, ok := elementLangValue(n); ok {
		cs.Lang = primaryLangTag(lang)
	}
	if n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table" {
		resetQuirksTableFont(cs)
	}
	cs.inheritedFont = readFontGroup(cs)

	parentFontSize := float32(16)
	if parent != nil {
		parentFontSize = parent.FontSize
	}

	if cap := ruleDecls - ruleImportant + len(inlineDecls) + len(hintDecls); cap > 0 {
		normal = index.normalScratch[:0]
		if cap > capSlice(normal) {
			normal = make([]cascadeEntry, 0, cap)
		}
	}
	if cap := ruleImportant + len(inlineDecls); cap > 0 {
		important = index.importantScratch[:0]
		if cap > capSlice(important) {
			important = make([]cascadeEntry, 0, cap)
		}
	}

	var cqW, cqH float32
	if hasContainer {
		cqW, cqH = findNearestContainerDimensions(n, result, vp)
	} else {
		cqW, cqH = vp.W, vp.H
		if cqW <= 0 {
			cqW = 1440
		}
		if cqH <= 0 {
			cqH = 900
		}
	}
	for _, cand := range matched {
		dist := computeScopeDist(n, cand.rule.ScopeRoot)
		for _, d := range cand.rule.Declarations {
			d = inContainerUnits(inViewport(d, vp), cqW, cqH)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, scopeDist: dist, a: cand.a, b: cand.b, c: cand.c, order: cand.rank}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}

	for i, cand := range slotted {
		if !cand.sel.MatchesSlotted(n, six) {
			continue
		}
		if cand.rule.ContainerQuery != "" && !matchesContainerQuery(n, cand.rule.ContainerQuery, result, vp) {
			continue
		}
		dist := computeScopeDist(n, cand.rule.ScopeRoot)
		for _, d := range cand.rule.Declarations {
			d = inContainerUnits(inViewport(d, vp), cqW, cqH)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, scopeDist: dist, a: cand.a, b: cand.b, c: cand.c, order: index.declCount + i}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}

	for _, d := range inlineDecls {
		d = inContainerUnits(inViewport(d, vp), cqW, cqH)
		e := cascadeEntry{decl: d, origin: 2, a: 1, b: 1, c: 1, order: order}
		order++
		if d.Important {
			important = append(important, e)
		} else {
			normal = append(normal, e)
		}
	}

	for _, d := range hintDecls {
		normal = append(normal, cascadeEntry{decl: d, origin: 1, a: 0, b: 0, c: 0, order: -1})
	}

	sortCascade(normal)
	sortCascade(important)
	cs.Custom = resolveCustom(parent, normal, important, index.properties)
	cs.ColorScheme = resolveColorScheme(parent, normal, important)
	cs.isDark = usedColorScheme(cs.ColorScheme, vp.DarkMode) == "dark"
	vars := expanderFor(cs.Custom, normal, important, index.properties)
	if winner, ok := winningDeclValue("writing-mode", normal, important); ok {
		preResolveWritingMode(cs, parent, winner, vars)
	}
	for _, e := range normal {
		applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
	}
	for _, e := range important {
		applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
	}
	if len(startingMatched) > 0 {
		cs.Starting = resolveStartingStyle(startingMatched, vp, fonts, parentFontSize, vars)
	}

	resetSizeSlots(cs)
	resolveCustomFont(cs, fonts)
	cs.resolveFontSizeScale(fonts)
	computedFontSize := cs.FontSize
	if cs.fontSizeScaleSet && cs.fontSizeScale != 1 {
		cs.FontSize = computedFontSize * cs.FontSizeScaleFactor()
	}
	for _, e := range normal {
		if againstOwnFont(e.decl.Property) {
			applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
		}
	}
	for _, e := range important {
		if againstOwnFont(e.decl.Property) {
			applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
		}
	}
	cs.FontSize = computedFontSize
	if normal != nil {
		index.normalScratch = normal[:0]
	}
	if important != nil {
		index.importantScratch = important[:0]
	}

	if n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table" && !declaresTextAlign(normal, important) {
		cs.TextAlign = TextAlignStart
	}

	if parent != nil && cs.Position != PositionAbsolute && cs.Position != PositionFixed {
		switch parent.Display {
		case DisplayFlex, DisplayInlineFlex, DisplayGrid, DisplayInlineGrid:
			switch cs.Display {
			case DisplayInline, DisplayInlineBlock:
				cs.Display = DisplayBlock
			case DisplayInlineListItem:
				cs.Display = DisplayListItem
			case DisplayInlineFlex:
				cs.Display = DisplayFlex
			case DisplayInlineGrid:
				cs.Display = DisplayGrid
			}
		}
	}

	if cs.Float != FloatNone {
		switch cs.Display {
		case DisplayInline, DisplayInlineBlock, DisplayInlineFlex:
			cs.Display = DisplayBlock
		case DisplayInlineListItem:
			cs.Display = DisplayListItem
		case DisplayInlineGrid:
			cs.Display = DisplayGrid
		}
	}

	if cs.Position == PositionAbsolute || cs.Position == PositionFixed {
		switch cs.Display {
		case DisplayInline, DisplayInlineBlock, DisplayInlineFlex:
			cs.Display = DisplayBlock
		case DisplayInlineListItem:
			cs.Display = DisplayListItem
		case DisplayInlineGrid:
			cs.Display = DisplayGrid
		case DisplayInlineTable:
			cs.Display = DisplayTable
		}
	}

	if parent != nil && parent.Display == DisplayInline && cs.Display == DisplayInline {
		cs.firstLineSpecified |= parent.firstLineSpecified
	}

	resolveCurrentColor(cs, matched, inlineDecls, hintDecls)
	resolveBorderColors(cs, parent, normal, important, vars)
	resolveShadowColors(cs, parent, normal, important)
	resolveCustomFont(cs, fonts)
	if cs.MathFontSize {
		parentDepth := 0
		if parent != nil && parent.Rare != nil {
			parentDepth = parent.Rare.MathDepth
		}
		depth := 0
		if cs.Rare != nil {
			depth = cs.Rare.MathDepth
		}
		scales, hasScales := fonts.MathScriptScalesFor(cs.CustomFontIdx)
		cs.FontSize = clampFontSize(cs.FontSize * float32(mathScriptLevelScale(depth, scales, hasScales)/mathScriptLevelScale(parentDepth, scales, hasScales)))
	}
	if cs.LineHeightRatio > 0 {
		cs.LineHeight = cs.LineHeightRatio * cs.FontSize
	}
	if cs.LineHeightEm > 0 {
		cs.LineHeight = cs.LineHeightEm * cs.FontSize
	}
	resolveFontPaletteUsed(cs, index)
	if cs.CustomFontIdx != 0 && fonts != nil {
		if ranges := fonts.UnicodeRangeFor(cs.CustomFontIdx); len(ranges) > 0 {
			covered := false
			for _, ch := range n.TextContent() {
				for _, r := range ranges {
					if r.Contains(ch) {
						covered = true
						break
					}
				}
				if covered {
					break
				}
			}
			if !covered && n.TextContent() != "" {
				cs.CustomFontIdx = 0
			}
		}
	}
	if parent == nil {
		cs.rootFontSize = cs.FontSize
	}
	normalizeOverflowAxes(cs)
	if mpcEligible && mpcSlot >= 0 {
		index.storeMPC(mpcSlot, parent, matched, cs)
	}

	return cs
}

func resetQuirksTableFont(cs *ComputedStyle) {
	base := DefaultStyle()
	cs.FontSize = base.FontSize
	cs.FontFamily = base.FontFamily
	cs.FontFamilyRaw = base.FontFamilyRaw
	cs.fontFallbacks = base.fontFallbacks
	cs.fontFallbacksReady = base.fontFallbacksReady
	cs.Lang = base.Lang
	cs.CustomFamily = base.CustomFamily
	cs.FontWeight = base.FontWeight
	cs.FontStyle = base.FontStyle
	cs.FontStyleRaw = base.FontStyleRaw
	cs.LineHeight = base.LineHeight
	cs.LineHeightRatio = 0
	cs.LineHeightEm = 0
	cs.MathFontSize = false
}

func normalizeOverflowAxes(cs *ComputedStyle) {
	if cs == nil {
		return
	}
	if cs.OverflowX == OverflowVisible && scrollContainerOverflow(cs.OverflowY) {
		cs.OverflowX = OverflowAuto
	} else if cs.OverflowY == OverflowVisible && scrollContainerOverflow(cs.OverflowX) {
		cs.OverflowY = OverflowAuto
	}
}

func declaresTextAlign(normal, important []cascadeEntry) bool {
	for _, e := range normal {
		if e.decl.Property == "text-align" {
			return true
		}
	}
	for _, e := range important {
		if e.decl.Property == "text-align" {
			return true
		}
	}
	return false
}

func isShadowDescendant(host, n *dom.Node) bool {
	for child := n; child != nil; child = child.Parent {
		if child.Parent != host {
			continue
		}
		for rootChild := host.ShadowRoot.FirstChild; rootChild != nil; rootChild = rootChild.NextSibling {
			if rootChild == child {
				return true
			}
		}
		return false
	}
	return false
}

func computeScopeDist(n *dom.Node, scopeRoot string) int {
	if scopeRoot == "" || n == nil {
		return 0
	}
	rootSel := css.ParseSelector(scopeRoot)
	hops := 1
	if rootSel.Matches(n) {
		return hops
	}
	for cur := n.Parent; cur != nil; cur = cur.Parent {
		hops++
		if cur.Element() && rootSel.Matches(cur) {
			return hops
		}
	}
	return 0
}

func resolveStartingStyle(matched []*indexedSelector, vp Viewport, fonts *CustomFonts, parentFontSize float32, vars *varExpander) *StartingStyle {
	var normal, important []cascadeEntry
	for _, cand := range matched {
		for _, d := range cand.rule.Declarations {
			d = inViewport(d, vp)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, a: cand.a, b: cand.b, c: cand.c, order: cand.rank}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}
	sortCascade(normal)
	sortCascade(important)

	st := &StartingStyle{
		Values: make(map[string]string),
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			val := e.decl.Value
			if vars != nil && hasSubstitution(val) {
				val = vars.expand(val)
			}
			st.Values[e.decl.Property] = val
			switch e.decl.Property {
			case "opacity":
				if op, err := strconv.ParseFloat(val, 32); err == nil {
					st.Opacity = float32(op)
					st.HasOpacity = true
				}
			case "display":
				if d, ok := parseDisplay(val); ok {
					st.Display = d
				}
			}
		}
	}
	return st
}

func resolveShadowColors(cs *ComputedStyle, parent *ComputedStyle, normal, important []cascadeEntry) {
	if v, ok := winningDeclValue("box-shadow", normal, important); ok && strings.EqualFold(strings.TrimSpace(v), "inherit") {
		cs.BoxShadow = nil
		if parent != nil && len(parent.BoxShadow) > 0 {
			cs.BoxShadow = append([]css.BoxShadow(nil), parent.BoxShadow...)
		}
	}
	if v, ok := winningDeclValue("text-shadow", normal, important); ok {
		v = strings.TrimSpace(v)
		if strings.EqualFold(v, "inherit") || strings.EqualFold(v, "unset") {
			cs.TextShadow = nil
			if parent != nil && len(parent.TextShadow) > 0 {
				cs.TextShadow = append([]css.TextShadow(nil), parent.TextShadow...)
			}
		}
	}
}

func winningDeclValue(prop string, normal, important []cascadeEntry) (string, bool) {
	for i := len(important) - 1; i >= 0; i-- {
		if important[i].decl.Property == prop {
			return important[i].decl.Value, true
		}
	}
	for i := len(normal) - 1; i >= 0; i-- {
		if normal[i].decl.Property == prop {
			return normal[i].decl.Value, true
		}
	}
	return "", false
}

func lastCascadeValue(entries []cascadeEntry, prop string) (string, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].decl.Property == prop {
			return entries[i].decl.Value, true
		}
	}
	return "", false
}

func resolveBorderColors(cs *ComputedStyle, parent *ComputedStyle, normal, important []cascadeEntry, vars *varExpander) {
	if !borderColourDeclared(normal, important) {
		cs.BorderTopColor, cs.BorderRightColor, cs.BorderBottomColor, cs.BorderLeftColor = cs.Color, cs.Color, cs.Color, cs.Color
		return
	}
	var colours [4]css.Color
	colours[0], colours[1], colours[2], colours[3] = cs.Color, cs.Color, cs.Color, cs.Color
	var done [4]bool
	scheme := cs.scheme()

	for p := 0; p < 2; p++ {
		list := normal
		if p == 0 {
			list = important
		}
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			var sides [4]int
			n, shorthand := borderColourSidesInto(e.decl.Property, cs, &sides)
			if n == 0 || (done[0] && done[1] && done[2] && done[3]) {
				continue
			}
			value := e.decl.Value
			if vars != nil && hasSubstitution(value) {
				value = vars.expand(value)
			}
			var itemBuf [4]string
			items, overflow := splitColorTokensInto(strings.TrimSpace(value), &itemBuf)
			if len(items) == 0 {
				continue
			}
			if kw, ok := cssWideKeyword(items); ok {
				for _, s := range sides[:n] {
					if done[s] {
						continue
					}
					done[s] = true
					if kw == "inherit" {
						colours[s] = borderColourInherited(cs, parent, s)
					} else {
						colours[s] = cs.Color
					}
				}
				continue
			}
			if shorthand {
				if overflow {
					continue
				}
				c, has, valid := borderColourShorthand(cs, scheme, items)
				if !valid {
					continue
				}
				if !has {
					c = cs.Color
				}
				for _, s := range sides[:n] {
					if !done[s] {
						done[s] = true
						colours[s] = c
					}
				}
				continue
			}
			if overflow || len(items) > n {
				continue
			}
			var vals [4]css.Color
			bad := false
			for idx, it := range items {
				c, ok := borderColourToken(cs, scheme, it)
				if !ok {
					bad = true
					break
				}
				vals[idx] = c
			}
			if bad {
				continue
			}
			var out [4]css.Color
			switch n {
			case 1:
				out[0] = vals[0]
			case 2:
				if len(items) == 1 {
					out[0], out[1] = vals[0], vals[0]
				} else {
					out[0], out[1] = vals[0], vals[1]
				}
			default:
				switch len(items) {
				case 1:
					out[0], out[1], out[2], out[3] = vals[0], vals[0], vals[0], vals[0]
				case 2:
					out[0], out[1], out[2], out[3] = vals[0], vals[1], vals[0], vals[1]
				case 3:
					out[0], out[1], out[2], out[3] = vals[0], vals[1], vals[2], vals[1]
				default:
					out = vals
				}
			}
			for idx, s := range sides[:n] {
				if !done[s] {
					done[s] = true
					colours[s] = out[idx]
				}
			}
		}
	}
	cs.BorderTopColor = colours[0]
	cs.BorderRightColor = colours[1]
	cs.BorderBottomColor = colours[2]
	cs.BorderLeftColor = colours[3]
}

func borderColourToken(cs *ComputedStyle, scheme, item string) (css.Color, bool) {
	if isCurrentColor(item) {
		return cs.Color, true
	}
	return css.ParseColorWithScheme(item, scheme)
}

func borderColourInherited(cs, parent *ComputedStyle, side int) css.Color {
	if parent == nil {
		return cs.Color
	}
	switch side {
	case 0:
		return parent.BorderTopColor
	case 1:
		return parent.BorderRightColor
	case 2:
		return parent.BorderBottomColor
	}
	return parent.BorderLeftColor
}

func borderColourShorthand(cs *ComputedStyle, scheme string, items []string) (css.Color, bool, bool) {
	var out css.Color
	have := false
	for _, it := range items {
		lower := strings.ToLower(it)
		if isBorderStyle(lower) {
			continue
		}
		if c, ok := borderColourToken(cs, scheme, lower); ok {
			if have {
				return css.Color{}, false, false
			}
			out, have = c, true
			continue
		}
		if !isBorderWidthToken(lower) {
			return css.Color{}, false, false
		}
	}
	return out, have, true
}

func splitColorTokensInto(v string, buf *[4]string) ([]string, bool) {
	count := 0
	overflow := false
	depth := 0
	start := -1
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t':
			if depth == 0 {
				if start >= 0 {
					var ov bool
					count, ov = storeColorToken(buf, count, strings.TrimSpace(v[start:i]))
					overflow = overflow || ov
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		var ov bool
		count, ov = storeColorToken(buf, count, strings.TrimSpace(v[start:]))
		overflow = overflow || ov
	}
	if overflow {
		return buf[:], true
	}
	return buf[:count], false
}

func storeColorToken(buf *[4]string, count int, tok string) (int, bool) {
	if count >= len(buf) {
		return count, true
	}
	buf[count] = tok
	return count + 1, false
}

func isBorderWidthToken(v string) bool {
	switch v {
	case "thin", "medium", "thick":
		return true
	}
	if n := len(v); n > 0 {
		c := v[0]
		if (c >= '0' && c <= '9') || c == '.' {
			return true
		}
		if (c == '+' || c == '-') && n > 1 {
			if d := v[1]; (d >= '0' && d <= '9') || d == '.' {
				return true
			}
		}
	}
	parsed := css.ParseValue(v)
	return parsed.Type == css.ValueNumber || parsed.Type == css.ValueLength || parsed.Type == css.ValueFunc
}

func borderColourDeclared(normal, important []cascadeEntry) bool {
	for i := range important {
		if affectsBorderColour(important[i].decl.Property) {
			return true
		}
	}
	for i := range normal {
		if affectsBorderColour(normal[i].decl.Property) {
			return true
		}
	}
	return false
}

func affectsBorderColour(prop string) bool {
	switch prop {
	case "border", "border-top", "border-right", "border-bottom", "border-left",
		"border-color", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color",
		"border-block", "border-block-color", "border-inline", "border-inline-color",
		"border-block-start", "border-block-start-color", "border-block-end", "border-block-end-color",
		"border-inline-start", "border-inline-start-color", "border-inline-end", "border-inline-end-color":
		return true
	}
	return false
}

func borderColourSidesInto(prop string, cs *ComputedStyle, sides *[4]int) (int, bool) {
	switch prop {
	case "border":
		*sides = [4]int{0, 1, 2, 3}
		return 4, true
	case "border-top":
		sides[0] = 0
		return 1, true
	case "border-right":
		sides[0] = 1
		return 1, true
	case "border-bottom":
		sides[0] = 2
		return 1, true
	case "border-left":
		sides[0] = 3
		return 1, true
	case "border-color":
		*sides = [4]int{0, 1, 2, 3}
		return 4, false
	case "border-top-color":
		sides[0] = 0
		return 1, false
	case "border-right-color":
		sides[0] = 1
		return 1, false
	case "border-bottom-color":
		sides[0] = 2
		return 1, false
	case "border-left-color":
		sides[0] = 3
		return 1, false
	case "border-block":
		sides[0], sides[1] = borderBlockStartSide(cs), borderBlockEndSide(cs)
		return 2, true
	case "border-block-color":
		sides[0], sides[1] = borderBlockStartSide(cs), borderBlockEndSide(cs)
		return 2, false
	case "border-inline":
		sides[0], sides[1] = borderInlineStartSide(cs), borderInlineEndSide(cs)
		return 2, true
	case "border-inline-color":
		sides[0], sides[1] = borderInlineStartSide(cs), borderInlineEndSide(cs)
		return 2, false
	case "border-block-start":
		sides[0] = borderBlockStartSide(cs)
		return 1, true
	case "border-block-start-color":
		sides[0] = borderBlockStartSide(cs)
		return 1, false
	case "border-block-end":
		sides[0] = borderBlockEndSide(cs)
		return 1, true
	case "border-block-end-color":
		sides[0] = borderBlockEndSide(cs)
		return 1, false
	case "border-inline-start":
		sides[0] = borderInlineStartSide(cs)
		return 1, true
	case "border-inline-start-color":
		sides[0] = borderInlineStartSide(cs)
		return 1, false
	case "border-inline-end":
		sides[0] = borderInlineEndSide(cs)
		return 1, true
	case "border-inline-end-color":
		sides[0] = borderInlineEndSide(cs)
		return 1, false
	}
	return 0, false
}

func writingModeVertical(wm string) bool {
	switch wm {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return true
	}
	return false
}

func sizeSlotIsHeight(prop, wm string) bool {
	p := strings.TrimPrefix(prop, "min-")
	p = strings.TrimPrefix(p, "max-")
	switch p {
	case "height":
		return true
	case "block-size":
		return !writingModeVertical(wm)
	case "inline-size":
		return writingModeVertical(wm)
	}
	return false
}

func isSizeProperty(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size":
		return true
	}
	return false
}

func resetSizeSlots(cs *ComputedStyle) {
	cs.Width, cs.WidthCalc, cs.WidthIntrinsic = -1, DeferredLength{}, IntrinsicSizeNone
	cs.WidthStretch = false
	cs.Height, cs.HeightCalc = -1, DeferredLength{}
	cs.HeightStretch = false
	if cs.Rare != nil {
		r := cs.ensureRare()
		r.WidthAnchor = ""
		r.HeightAnchor = ""
	}
	cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = 0, DeferredLength{}, true
	cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = 0, DeferredLength{}, true
	cs.MaxWidth, cs.MaxWidthCalc = -1, DeferredLength{}
	cs.MaxHeight, cs.MaxHeightCalc = -1, DeferredLength{}
	cs.MinWidthIntrinsic, cs.MaxWidthIntrinsic = IntrinsicSizeNone, IntrinsicSizeNone
}

func preResolveWritingMode(cs, parent *ComputedStyle, winner string, vars *varExpander) {
	value := winner
	if vars != nil && hasSubstitution(value) {
		vars.failed = false
		value = vars.expand(value)
		if vars.failed || strings.TrimSpace(value) == "" {
			return
		}
	}
	if kw, ok := cssWideKeywordValue(css.ParseValue(value)); ok {
		switch kw {
		case "inherit", "unset":
			if parent != nil && parent.WritingMode != "" {
				cs.WritingMode = parent.WritingMode
			}
		case "initial", "revert", "revert-layer":
			cs.WritingMode = "horizontal-tb"
		}
		return
	}
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		cs.WritingMode = v
	}
}

func applyWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = -1, DeferredLength{}, kw
		if cs.Rare != nil {
			cs.ensureRare().WidthAnchor = ""
		}
		cs.WidthStretch = false
		return
	}
	cs.WidthIntrinsic = IntrinsicSizeNone
	cs.WidthStretch = false
	if isAnchorSizeFunc(value) {
		cs.ensureRare().WidthAnchor = extractAnchorArgs(value)
		cs.WidthCalc = DeferredLength{}
		cs.Width = -1
	} else if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.WidthCalc, cs.Width = d, -1
		if cs.Rare != nil {
			cs.ensureRare().WidthAnchor = ""
		}
	} else {
		cs.WidthCalc = DeferredLength{}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "stretch", "fill-available", "-webkit-fill-available", "-moz-available":
			cs.Width = -1
			cs.WidthStretch = true
			if cs.Rare != nil {
				cs.ensureRare().WidthAnchor = ""
			}
		default:
			cs.Width = resolveLengthEm(parsed, -1, cs.FontSize, cs.rootFontSize)
			if cs.Rare != nil {
				cs.ensureRare().WidthAnchor = ""
			}
		}
	}
}

func applyHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	cs.HeightContentSized = false
	if isAnchorSizeFunc(value) {
		cs.ensureRare().HeightAnchor = extractAnchorArgs(value)
	} else if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.HeightCalc, cs.Height = d, -1
	} else {
		cs.HeightCalc = DeferredLength{}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "max-content", "min-content", "fit-content", "-moz-fit-content":
			cs.Height = -1
			cs.HeightContentSized = true
			return
		case "stretch", "fill-available", "-webkit-fill-available", "-moz-available":
			cs.Height = -1
			cs.HeightStretch = true
			return
		}
		cs.Height = resolveLengthEm(parsed, -1, cs.FontSize, cs.rootFontSize)
	}
}

func applyMinWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.MinWidthCalc, cs.MinWidth, cs.MinWidthAuto, cs.MinWidthIntrinsic = DeferredLength{}, 0, false, kw
		return
	}
	cs.MinWidthIntrinsic = IntrinsicSizeNone
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MinWidthCalc, cs.MinWidth = d, 0
		cs.MinWidthAuto = false
	} else {
		cs.MinWidthCalc = DeferredLength{}
		cs.MinWidthAuto = valueIsAuto(parsed)
		cs.MinWidth = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	}
}

func applyMinHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	if isFitContentKeyword(value) {
		cs.MinHeightCalc, cs.MinHeight, cs.MinHeightAuto = DeferredLength{}, 0, true
		return
	}
	cs.MinHeightAuto = valueIsAuto(parsed) || (parsed.Type == css.ValueKeyword && strings.EqualFold(strings.TrimSpace(value), "auto"))
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MinHeightCalc, cs.MinHeight = d, 0
	} else {
		cs.MinHeightCalc = DeferredLength{}
		cs.MinHeight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	}
}

func applyMaxWidthSize(cs *ComputedStyle, value string, parsed css.Value) {
	if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
		cs.MaxWidthCalc, cs.MaxWidth, cs.MaxWidthIntrinsic = DeferredLength{}, -1, kw
		return
	}
	cs.MaxWidthIntrinsic = IntrinsicSizeNone
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MaxWidthCalc, cs.MaxWidth = d, -1
	} else {
		cs.MaxWidthCalc = DeferredLength{}
		cs.MaxWidth = resolveMaxLength(parsed, cs.FontSize, cs.rootFontSize)
	}
}

func applyMaxHeightSize(cs *ComputedStyle, value string, parsed css.Value) {
	if isFitContentKeyword(value) {
		cs.MaxHeightCalc, cs.MaxHeight = DeferredLength{}, -1
		return
	}
	if d, ok := deferPercentFunc(parsed, cs.FontSize, cs.rootFontSize); ok {
		cs.MaxHeightCalc, cs.MaxHeight = d, -1
	} else {
		cs.MaxHeightCalc = DeferredLength{}
		cs.MaxHeight = resolveMaxLength(parsed, cs.FontSize, cs.rootFontSize)
	}
}

func isFitContentKeyword(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "fit-content", "-moz-fit-content":
		return true
	}
	return false
}

func copySizeProperty(cs, src *ComputedStyle, prop string) {
	destHeight := sizeSlotIsHeight(prop, cs.WritingMode)
	srcHeight := sizeSlotIsHeight(prop, src.WritingMode)
	if strings.HasPrefix(prop, "min-") {
		if destHeight {
			if srcHeight {
				cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = src.MinHeight, src.MinHeightCalc, src.MinHeightAuto
			} else {
				cs.MinHeight, cs.MinHeightCalc, cs.MinHeightAuto = src.MinWidth, src.MinWidthCalc, src.MinWidthAuto
			}
		} else if srcHeight {
			cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = src.MinHeight, src.MinHeightCalc, src.MinHeightAuto
			cs.MinWidthIntrinsic = IntrinsicSizeNone
		} else {
			cs.MinWidth, cs.MinWidthCalc, cs.MinWidthAuto = src.MinWidth, src.MinWidthCalc, src.MinWidthAuto
			cs.MinWidthIntrinsic = src.MinWidthIntrinsic
		}
		return
	}
	if strings.HasPrefix(prop, "max-") {
		if destHeight {
			if srcHeight {
				cs.MaxHeight, cs.MaxHeightCalc = src.MaxHeight, src.MaxHeightCalc
			} else {
				cs.MaxHeight, cs.MaxHeightCalc = src.MaxWidth, src.MaxWidthCalc
			}
		} else if srcHeight {
			cs.MaxWidth, cs.MaxWidthCalc = src.MaxHeight, src.MaxHeightCalc
			cs.MaxWidthIntrinsic = IntrinsicSizeNone
		} else {
			cs.MaxWidth, cs.MaxWidthCalc = src.MaxWidth, src.MaxWidthCalc
			cs.MaxWidthIntrinsic = src.MaxWidthIntrinsic
		}
		return
	}
	var srcAnchor string
	if destHeight {
		if srcHeight {
			cs.Height, cs.HeightCalc = src.Height, src.HeightCalc
			if src.Rare != nil {
				srcAnchor = src.Rare.HeightAnchor
			}
			if srcAnchor != "" || cs.Rare != nil {
				cs.ensureRare().HeightAnchor = srcAnchor
			}
			cs.HeightStretch = src.HeightStretch
		} else {
			cs.Height, cs.HeightCalc = src.Width, src.WidthCalc
			if src.Rare != nil {
				srcAnchor = src.Rare.WidthAnchor
			}
			if srcAnchor != "" || cs.Rare != nil {
				cs.ensureRare().HeightAnchor = srcAnchor
			}
			cs.HeightStretch = src.WidthStretch
		}
	} else if srcHeight {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = src.Height, src.HeightCalc, IntrinsicSizeNone
		if src.Rare != nil {
			srcAnchor = src.Rare.HeightAnchor
		}
		if srcAnchor != "" || cs.Rare != nil {
			cs.ensureRare().WidthAnchor = srcAnchor
		}
		cs.WidthStretch = src.HeightStretch
	} else {
		cs.Width, cs.WidthCalc, cs.WidthIntrinsic = src.Width, src.WidthCalc, src.WidthIntrinsic
		if src.Rare != nil {
			srcAnchor = src.Rare.WidthAnchor
		}
		if srcAnchor != "" || cs.Rare != nil {
			cs.ensureRare().WidthAnchor = srcAnchor
		}
		cs.WidthStretch = src.WidthStretch
	}
}

func borderBlockStartSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "sideways-rl":
		return 1
	case "vertical-lr", "sideways-lr":
		return 3
	}
	return 0
}

func borderBlockEndSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "sideways-rl":
		return 3
	case "vertical-lr", "sideways-lr":
		return 1
	}
	return 2
}

func borderInlineStartSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return 0
	}
	if cs.Direction == "rtl" {
		return 1
	}
	return 3
}

func borderInlineEndSide(cs *ComputedStyle) int {
	switch cs.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return 2
	}
	if cs.Direction == "rtl" {
		return 3
	}
	return 1
}

func (cs *ComputedStyle) setMarginSide(side int, v float32, auto bool) {
	switch side {
	case 0:
		cs.MarginTop, cs.MarginTopAuto = v, auto
	case 1:
		cs.MarginRight, cs.MarginRightAuto = v, auto
	case 2:
		cs.MarginBottom, cs.MarginBottomAuto = v, auto
	default:
		cs.MarginLeft, cs.MarginLeftAuto = v, auto
	}
}

func logicalMarginAutos(value string) (bool, bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	if len(parts) == 1 {
		return strIsAuto(parts[0]), strIsAuto(parts[0])
	}
	if len(parts) >= 2 {
		return strIsAuto(parts[0]), strIsAuto(parts[1])
	}
	return false, false
}

func resolveCustomFont(cs *ComputedStyle, fonts *CustomFonts) {
	if cs.CustomFamily == "" {
		cs.CustomFontIdx = 0
		return
	}
	stretch := float32(100)
	if cs.Rare != nil && cs.Rare.FontStretch != "" {
		stretch = ParseStretchPercent(cs.Rare.FontStretch)
	} else if cs.Rare != nil && cs.Rare.FontWidth != "" {
		stretch = ParseStretchPercent(cs.Rare.FontWidth)
	}
	cs.CustomFontIdx = fonts.index(cs.CustomFamily, cs.FontWeight, cs.FontStyle, stretch)
}

func (cs *ComputedStyle) FontSizeScaleFactor() float32 {
	if cs == nil || !cs.fontSizeScaleSet {
		return 1
	}
	if cs.fontSizeScale < 0 {
		return 0
	}
	return cs.fontSizeScale
}

func (cs *ComputedStyle) resolveFontSizeScale(fonts *CustomFonts) {
	cs.fontSizeScale = 1
	cs.fontSizeScaleSet = true
	cs.fontSizeScaleDescriptor = false
	if cs.Rare != nil && strings.TrimSpace(cs.Rare.FontSizeAdjust) != "" {
		if scale, ok := fontSizeAdjustScale(cs, fonts); ok {
			cs.fontSizeScale = scale
			return
		}
	}
	if fonts != nil && cs.CustomFontIdx != 0 {
		if scale, ok := fonts.DescriptorSizeAdjustFor(cs.CustomFontIdx); ok && scale >= 0 {
			cs.fontSizeScale = scale
			cs.fontSizeScaleDescriptor = true
		}
	}
}

func fontSizeAdjustScale(cs *ComputedStyle, fonts *CustomFonts) (float32, bool) {
	fields := splitTopLevelSpaceBuf(strings.ToLower(strings.TrimSpace(cs.Rare.FontSizeAdjust)), nil)
	if len(fields) == 0 || len(fields) > 2 {
		return 0, false
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	switch item {
	case "none":
		return 0, false
	case "from-font":
		return 1, true
	}
	var target float32
	if strings.HasPrefix(item, "calc(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(item, "calc("), ")")
		v, ok := css.EvalCalc(inner, cs.FontSize, 1440, 900)
		if !ok {
			return 0, false
		}
		target = v
	} else {
		n, err := strconv.ParseFloat(item, 32)
		if err != nil || n < 0 {
			return 0, false
		}
		target = float32(n)
	}
	actual := fontSizeAdjustMetric(basis, fonts, cs.CustomFontIdx)
	if actual <= 0 {
		return 0, false
	}
	return target / actual, true
}

func fontSizeAdjustMetric(basis string, fonts *CustomFonts, idx uint16) float32 {
	var m FontSizeAdjustMetrics
	if fonts != nil && idx != 0 {
		m, _ = fonts.SizeAdjustMetricsFor(idx)
	}
	switch basis {
	case "cap-height":
		if m.CapHeight > 0 {
			return m.CapHeight
		}
		return 0.7
	case "ch-width":
		if m.ChWidth > 0 {
			return m.ChWidth
		}
		return 0.5
	case "ic-width":
		if m.IcWidth > 0 {
			return m.IcWidth
		}
		return 1
	case "ic-height":
		if m.IcHeight > 0 {
			return m.IcHeight
		}
		if m.IcWidth > 0 {
			return m.IcWidth
		}
		return 1
	default:
		if m.ExHeight > 0 {
			return m.ExHeight
		}
		return 0.5
	}
}

func htmlFontSizeKeyword(size string) (string, bool) {
	if size == "" {
		return "", false
	}
	level := 3
	if size[0] == '+' || size[0] == '-' {
		delta, err := strconv.Atoi(size)
		if err != nil {
			return "", false
		}
		level += delta
	} else {
		n, err := strconv.Atoi(size)
		if err != nil {
			return "", false
		}
		level = n
	}
	switch {
	case level <= 1:
		return "x-small", true
	case level == 2:
		return "small", true
	case level == 3:
		return "medium", true
	case level == 4:
		return "large", true
	case level == 5:
		return "x-large", true
	case level == 6:
		return "xx-large", true
	default:
		return "xxx-large", true
	}
}

func presentationalHints(n *dom.Node, viewportW float32) []css.Declaration {
	var out []css.Declaration
	add := func(prop, v string) {
		if v == "" {
			return
		}
		if _, ok := css.ParseColor(v); !ok {
			return
		}
		out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
	}
	addLen := func(prop, v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		parsed := css.ParseValue(v)
		if parsed.Type == css.ValueLength && parsed.Unit == "px" && parsed.Num >= 0 {
			out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
			return
		}
		if parsed.Type == css.ValuePercentage && parsed.Num >= 0 {
			out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
			return
		}
		f, err := strconv.ParseFloat(v, 32)
		if err != nil || f < 0 {
			return
		}
		v = strconv.FormatFloat(f, 'f', -1, 32) + "px"
		parsed = css.ParseValue(v)
		out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
	}
	add("background-color", n.GetAttribute("bgcolor"))
	add("color", n.GetAttribute("color"))
	dir := strings.ToLower(strings.TrimSpace(n.GetAttribute("dir")))
	if dir == "auto" || n.Data == "bdi" && dir == "" {
		dir = n.Directionality()
	}
	if dir == "" && n.Data == "input" && strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "tel") {
		dir = "ltr"
	}
	if dir == "ltr" || dir == "rtl" {
		out = append(out, css.Declaration{Property: "direction", Value: dir, Parsed: css.ParseValue(dir)})
	}
	widthAttr, heightAttr := n.GetAttribute("width"), n.GetAttribute("height")
	if (n.Data == "img" || dom.IsImageInput(n)) && viewportW > 0 && n.Parent != nil && n.Parent.Data == "picture" {
		selected := SelectedImageSource(n, viewportW)
		if selected.W > 0 {
			widthAttr = strconv.FormatFloat(float64(selected.W), 'f', -1, 32)
		}
		if selected.H > 0 {
			heightAttr = strconv.FormatFloat(float64(selected.H), 'f', -1, 32)
		}
	}
	if n.Data != "canvas" {
		addLen("width", widthAttr)
		addLen("height", heightAttr)
	}
	addLen("border-spacing", n.GetAttribute("cellspacing"))
	switch n.Data {
	case "font":
		if keyword, ok := htmlFontSizeKeyword(strings.TrimSpace(n.GetAttribute("size"))); ok {
			out = append(out, css.Declaration{Property: "font-size", Value: keyword, Parsed: css.ParseValue(keyword)})
		}
	case "div", "p", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "tbody", "thead", "tfoot":
		switch v := strings.ToLower(strings.TrimSpace(n.GetAttribute("align"))); v {
		case "left", "right", "center", "justify":
			out = append(out, css.Declaration{Property: "text-align", Value: v, Parsed: css.ParseValue(v)})
		}
	case "table":
		borderAttr := n.GetAttribute("border")
		hasBorder := n.HasAttribute("border")
		frameAttr := strings.ToLower(strings.TrimSpace(n.GetAttribute("frame")))
		rulesAttr := strings.ToLower(strings.TrimSpace(n.GetAttribute("rules")))
		if hasBorder {
			bw := 1
			borderStr := strings.TrimSpace(borderAttr)
			if borderStr == "" {
				bw = 1
			} else if parsedBW, err := strconv.Atoi(borderStr); err == nil {
				if parsedBW < 0 {
					bw = 1
				} else if parsedBW > 1000 {
					bw = 1000
				} else {
					bw = parsedBW
				}
			} else {
				bw = 1
			}
			borderColor := "rgb(128, 128, 128)"
			borderStyle := "outset"
			if rulesAttr == "groups" && bw == 0 && frameAttr != "box" && frameAttr != "border" {
				borderStyle = "hidden"
			}
			if frameAttr == "box" || frameAttr == "border" {
				borderStyle = "outset"
				if bw == 0 {
					bw = 1
				}
				if rulesAttr == "groups" && strings.TrimSpace(borderAttr) == "0" {
					borderColor = "rgb(0, 0, 0)"
				}
			}
			add("border-top-color", borderColor)
			add("border-right-color", borderColor)
			add("border-bottom-color", borderColor)
			add("border-left-color", borderColor)
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			addDecl("border-top-style", borderStyle)
			addDecl("border-right-style", borderStyle)
			addDecl("border-bottom-style", borderStyle)
			addDecl("border-left-style", borderStyle)
			bwStr := strconv.Itoa(bw) + "px"
			addDecl("border-top-width", bwStr)
			addDecl("border-right-width", bwStr)
			addDecl("border-bottom-width", bwStr)
			addDecl("border-left-width", bwStr)
			switch frameAttr {
			case "hsides":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-top-style", "outset")
				addDecl("border-bottom-style", "outset")
			case "vsides":
				addDecl("border-top-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "outset")
				addDecl("border-right-style", "outset")
			case "void":
				addDecl("border-top-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "hidden")
			case "above":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-top-style", "outset")
			case "below":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-top-style", "hidden")
				addDecl("border-bottom-style", "outset")
			case "lhs":
				addDecl("border-top-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "outset")
			case "rhs":
				addDecl("border-top-style", "hidden")
				addDecl("border-left-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-right-style", "outset")
			}
		} else if rulesAttr != "" && rulesAttr != "none" {
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			addDecl("border-top-style", "hidden")
			addDecl("border-right-style", "hidden")
			addDecl("border-bottom-style", "hidden")
			addDecl("border-left-style", "hidden")
			add("border-top-color", "rgb(0, 0, 0)")
			add("border-right-color", "rgb(0, 0, 0)")
			add("border-bottom-color", "rgb(0, 0, 0)")
			add("border-left-color", "rgb(0, 0, 0)")
		}
	case "td", "th":
		var tableNode *dom.Node
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Data == "table" {
				tableNode = p
				if p.HasAttribute("cellpadding") {
					raw := strings.TrimLeft(p.GetAttribute("cellpadding"), " \t\n\r\f")
					if raw != "" {
						i := 0
						for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
							i++
						}
						v := "0px"
						if i > 0 {
							v = raw[:i] + "px"
						}
						out = append(out, css.Declaration{Property: "padding", Value: v, Parsed: css.ParseValue(v)})
					}
				}
				break
			}
		}
		if tableNode != nil {
			hasBorder := tableNode.HasAttribute("border")
			rulesAttr := strings.ToLower(strings.TrimSpace(tableNode.GetAttribute("rules")))
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			if hasBorder {
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				add("border-left-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-left-width", "1px")
				addDecl("border-top-style", "inset")
				addDecl("border-right-style", "inset")
				addDecl("border-bottom-style", "inset")
				addDecl("border-left-style", "inset")
			}
			switch rulesAttr {
			case "all":
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				add("border-left-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-left-width", "1px")
				addDecl("border-top-style", "solid")
				addDecl("border-right-style", "solid")
				addDecl("border-bottom-style", "solid")
				addDecl("border-left-style", "solid")
			case "rows":
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-top-style", "solid")
				addDecl("border-bottom-style", "solid")
			case "cols":
				add("border-left-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				addDecl("border-left-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-left-style", "solid")
				addDecl("border-right-style", "solid")
			case "groups":
				// group borders handled at row-group/col-group level; leave cells alone
			case "none":
				// no cell borders
			}
		}
		switch v := strings.ToLower(strings.TrimSpace(n.GetAttribute("align"))); v {
		case "left", "right", "center", "justify":
			out = append(out, css.Declaration{Property: "text-align", Value: v, Parsed: css.ParseValue(v)})
		}
	}
	return out
}

func resolveCustom(parent *ComputedStyle, normal, important []cascadeEntry, registered map[string]dom.PropertyDefinition) map[string]string {
	custom := 0
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if strings.HasPrefix(e.decl.Property, "--") {
				custom++
			}
		}
	}
	if custom == 0 && len(registered) == 0 {
		if parent != nil {
			return parent.Custom
		}
		return nil
	}
	n := custom + len(registered)
	if parent != nil {
		n += len(parent.Custom)
	}
	m := make(map[string]string, n)
	if parent != nil {
		for k, v := range parent.Custom {
			if reg, ok := registered[k]; ok && !reg.Inherits {
				continue
			}
			m[k] = v
		}
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if strings.HasPrefix(e.decl.Property, "--") {
				val := e.decl.Value
				if reg, ok := registered[e.decl.Property]; ok && reg.Syntax != "*" {
					if !css.MatchesPropertySyntax(reg.Syntax, val) {
						if reg.InitialValue != "" {
							m[e.decl.Property] = reg.InitialValue
						} else {
							delete(m, e.decl.Property)
						}
						continue
					}
				}
				m[e.decl.Property] = val
			}
		}
	}
	for k, reg := range registered {
		if _, ok := m[k]; !ok && reg.InitialValue != "" {
			if !reg.Inherits || parent == nil {
				m[k] = reg.InitialValue
			}
		}
	}
	return m
}

func resolveColorScheme(parent *ComputedStyle, normal, important []cascadeEntry) string {
	scheme := ""
	if parent != nil {
		scheme = parent.ColorScheme
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if e.decl.Property == "color-scheme" {
				val := strings.ToLower(strings.TrimSpace(e.decl.Value))
				if val != "" {
					scheme = val
				}
			}
		}
	}
	return scheme
}

func applyCascadeEntry(cs *ComputedStyle, parent *ComputedStyle, e cascadeEntry, parentFontSize float32, vars *varExpander, fonts *CustomFonts) {
	if strings.HasPrefix(e.decl.Property, "--") {
		return
	}
	value, parsed := e.decl.Value, e.decl.Parsed
	if vars != nil && hasSubstitution(value) {
		vars.failed = false
		value = vars.expand(value)
		if vars.failed || strings.TrimSpace(value) == "" {
			return
		}
		parsed = css.ParseValue(value)
	}
	if keyword, ok := cssWideKeywordValue(parsed); ok && !specialWideHandling(e.decl.Property) {
		applyWideKeyword(cs, parent, e.decl.Property, keyword)
		return
	}
	applyPropertySpecified(cs, e.decl.Property, value, parsed, parentFontSize, fonts, e.origin > 0)
}

func specialWideHandling(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if prop == "font" || prop == "margin" || prop == "padding" || prop == "inset" {
		return true
	}
	switch prop {
	case "border-width", "border-style", "border-color", "border-radius",
		"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius",
		"border-image", "border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat",
		"border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
		"border-top-style", "border-right-style", "border-bottom-style", "border-left-style",
		"border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		return false
	}
	switch prop {
	case "border", "border-top", "border-right", "border-bottom", "border-left":
		return false
	}
	return false
}

func applyWideKeyword(cs, parent *ComputedStyle, prop, keyword string) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if prop == "background-color" {
	}
	if keyword == "initial" {
		switch prop {
		case "border-top-width":
			cs.BorderTopWidth = 3
			return
		case "border-right-width":
			cs.BorderRightWidth = 3
			return
		case "border-bottom-width":
			cs.BorderBottomWidth = 3
			return
		case "border-left-width":
			cs.BorderLeftWidth = 3
			return
		case "border-width":
			cs.BorderTopWidth, cs.BorderRightWidth = 3, 3
			cs.BorderBottomWidth, cs.BorderLeftWidth = 3, 3
			return
		}
	}
	switch keyword {
	case "inherit":
		if parent != nil {
			copyProperty(cs, parent, prop)
		}
	case "initial":
		initial := DefaultStyle()
		copyProperty(cs, &initial, prop)
	case "unset":
		if propertyInherits(prop) {
			if parent != nil {
				copyProperty(cs, parent, prop)
			}
		} else {
			initial := DefaultStyle()
			copyProperty(cs, &initial, prop)
		}
	case "revert", "revert-layer":
		initial := DefaultStyle()
		copyProperty(cs, &initial, prop)
	}
}

const maxVarSubstitutions = 4096

type varExpander struct {
	custom     map[string]string
	registered map[string]dom.PropertyDefinition
	done       map[string]string
	visiting   map[string]bool
	budget     int
	failed     bool
}

func expanderFor(custom map[string]string, normal, important []cascadeEntry, registered map[string]dom.PropertyDefinition) *varExpander {
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if hasSubstitution(e.decl.Value) {
				return newVarExpander(custom, registered)
			}
		}
	}
	return nil
}

func hasSubstitution(value string) bool {
	return strings.Contains(value, "var(") || strings.Contains(value, "env(")
}

func envValue(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "safe-area-inset-top", "safe-area-inset-right", "safe-area-inset-bottom", "safe-area-inset-left":
		return "0px", true
	}
	return "", false
}

func newVarExpander(custom map[string]string, registered map[string]dom.PropertyDefinition) *varExpander {
	return &varExpander{custom: custom, registered: registered, budget: maxVarSubstitutions}
}

func (e *varExpander) expand(value string) string {
	for e.budget > 0 {
		vi := strings.Index(value, "var(")
		ei := strings.Index(value, "env(")
		i := vi
		isEnv := false
		if i < 0 || (ei >= 0 && ei < i) {
			i, isEnv = ei, ei >= 0
		}
		if i < 0 {
			return value
		}
		paren := 1
		j := i + 4
		for j < len(value) {
			switch value[j] {
			case '(':
				paren++
			case ')':
				paren--
			}
			if paren == 0 {
				break
			}
			j++
		}
		if paren != 0 {
			e.failed = true
			return value[:i]
		}
		e.budget--
		inner := value[i+4 : j]
		repl := ""
		name, fallback, hasFallback := inner, "", false
		if comma := strings.IndexByte(inner, ','); comma >= 0 {
			name, fallback, hasFallback = strings.TrimSpace(inner[:comma]), strings.TrimSpace(inner[comma+1:]), true
		} else {
			name = strings.TrimSpace(name)
		}
		var ok bool
		if isEnv {
			repl, ok = envValue(name)
		} else {
			repl, ok = e.resolve(name)
		}
		if !ok {
			if hasFallback {
				repl = e.expand(fallback)
			} else {
				e.failed = true
			}
		}
		value = value[:i] + repl + value[j+1:]
	}
	return value
}

const varInvalid = "\x00cycle"

func (e *varExpander) resolve(name string) (string, bool) {
	if e.done == nil {
		e.done = make(map[string]string)
		e.visiting = make(map[string]bool)
	}
	if v, ok := e.done[name]; ok {
		return v, v != varInvalid
	}
	raw, ok := e.custom[name]
	if !ok {
		if e.registered != nil {
			if reg, rok := e.registered[name]; rok && reg.InitialValue != "" {
				return reg.InitialValue, true
			}
		}
		return "", false
	}
	if strings.TrimSpace(raw) == "initial" {
		e.done[name] = varInvalid
		return "", false
	}
	if e.visiting[name] {
		e.done[name] = varInvalid
		return "", false
	}
	e.visiting[name] = true
	prevFailed := e.failed
	e.failed = false
	v := e.expand(raw)
	hadFailure := e.failed
	e.failed = prevFailed
	delete(e.visiting, name)
	if existing, bad := e.done[name]; bad && existing == varInvalid {
		return "", false
	}
	if hadFailure {
		e.done[name] = varInvalid
		return "", false
	}
	e.done[name] = v
	return v, true
}

func clampFontSize(f float32) float32 {
	if !(f >= 0) {
		return 0
	}
	if f > 4096 {
		return 4096
	}
	return f
}

func mathScriptLevelScale(level int, scales MathScriptScales, hasScales bool) float64 {
	switch {
	case level <= 0:
		return math.Pow(0.71, float64(level))
	case level == 1:
		if hasScales && scales.Script > 0 {
			return float64(scales.Script)
		}
		return 0.71
	case level == 2:
		if hasScales && scales.ScriptScript > 0 {
			return float64(scales.ScriptScript)
		}
		return 0.71 * 0.71
	default:
		return mathScriptLevelScale(2, scales, hasScales) * math.Pow(0.71, float64(level-2))
	}
}

func clampOpacity(f float64) float32 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return float32(f)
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

func parseInlineDeclaration(s string) css.Declaration {
	colonIdx := strings.Index(s, ":")
	if colonIdx < 0 {
		return css.Declaration{}
	}
	prop := strings.TrimSpace(s[:colonIdx])
	val := strings.TrimSpace(s[colonIdx+1:])
	important := false
	if strings.Contains(val, "!") {
		if idx := strings.Index(strings.ToLower(val), "!important"); idx >= 0 {
			important = true
			val = strings.TrimSpace(val[:idx])
		}
	}
	if !strings.HasPrefix(prop, "--") {
		prop = strings.ToLower(prop)
	}
	return css.Declaration{
		Property:  prop,
		Value:     val,
		Parsed:    css.ParseValue(val),
		Important: important,
	}
}

func parseInlineDeclarations(s string) []css.Declaration {
	var decls []css.Declaration
	for _, part := range css.SplitDeclarations(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		decls = append(decls, parseInlineDeclaration(css.StripComments(part)))
	}
	return decls
}

type specificity struct {
	a, b, c int
	inline  bool
}

func resolveSignLengthExpression(token string, fontSize float32) (float32, bool) {
	lower := strings.ToLower(token)
	si := strings.Index(lower, "+ (sign(")
	if si < 0 {
		return 0, false
	}
	left := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token[:si]), "calc("))
	condStart := si + len("+ (sign(")
	condEnd := strings.Index(lower[condStart:], ")")
	if condEnd < 0 {
		return 0, false
	}
	cond := strings.ReplaceAll(token[condStart:condStart+condEnd], "cqw", "px")
	rest := token[condStart+condEnd+1:]
	star := strings.Index(rest, "*")
	if star < 0 {
		return 0, false
	}
	mult := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest[star+1:]), ")"))
	parse := func(v string) (float32, bool) {
		v = strings.TrimSpace(strings.ToLower(v))
		v = strings.TrimSuffix(v, "px")
		f, err := strconv.ParseFloat(v, 32)
		return float32(f), err == nil
	}
	a, okA := parse(left)
	b, okB := parse(mult)
	cv, okC := css.EvalCalc("calc("+cond+")", fontSize, 0, 0)
	if !okA || !okB || !okC {
		return 0, false
	}
	if cv < 0 {
		return a - b, true
	}
	return a + b, true
}
func computedHasLengthUnitOutsideSign(token string) bool {
	lower := strings.ToLower(token)
	var b strings.Builder
	for i := 0; i < len(lower); {
		idx := strings.Index(lower[i:], "sign(")
		if idx < 0 {
			b.WriteString(lower[i:])
			break
		}
		idx += i
		b.WriteString(lower[i:idx])
		depth := 0
		j := idx + len("sign(")
		for j < len(lower) {
			if lower[j] == '(' {
				depth++
			} else if lower[j] == ')' {
				if depth == 0 {
					j++
					break
				}
				depth--
			}
			j++
		}
		i = j
	}
	return computedHasLengthUnit(b.String())
}

func computedHasLengthUnit(token string) bool {
	lower := strings.ToLower(token)
	for _, unit := range []string{"px", "em", "rem", "ch", "ex", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "cqw", "cqh", "cqi", "cqb"} {
		if strings.Contains(lower, unit) {
			return true
		}
	}
	return false
}

func resolveComputedCalcTokens(value string, fontSize float32, asLength bool) string {
	value = strings.TrimSpace(strings.TrimRight(value, ";"))
	var tokensBuf [8]string
	tokens := splitTopLevelSpaceBuf(value, tokensBuf[:0])
	for i, token := range tokens {
		token = strings.TrimSpace(strings.TrimRight(token, ";"))
		tokens[i] = token
		if !strings.HasPrefix(strings.ToLower(token), "calc(") {
			continue
		}
		evalToken := token
		if asLength && strings.Contains(token, "%") && computedHasLengthUnitOutsideSign(token) {
			continue
		}
		percentMode := strings.Contains(token, "%")
		if percentMode {
			evalToken = strings.ReplaceAll(token, "%", "")
		}
		resolved, ok := resolveSignLengthExpression(token, fontSize)
		if !ok {
			resolved, ok = css.EvalCalc(evalToken, fontSize, 0, 0)
		}
		if !ok {
			continue
		}
		if resolved < 0 {
			resolved = 0
		}
		text := strconv.FormatFloat(float64(resolved), 'f', -1, 32)
		switch {
		case percentMode:
			tokens[i] = text + "%"
		case asLength && computedHasLengthUnitOutsideSign(token):
			tokens[i] = text + "px"
		default:
			tokens[i] = text
		}
	}
	return strings.Join(tokens, " ")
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
		w, ok := css.ParseBorderImageWidth(width)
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
	cs.BorderImage = bi
}

func acceptedFirstLineFontSize(v css.Value) bool {
	switch v.Type {
	case css.ValueKeyword:
		switch v.Str {
		case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "smaller", "larger":
			return true
		}
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return v.Num >= 0
	case css.ValueNumber:
		return v.Num == 0
	}
	return false
}

func acceptedFirstLineFontWeight(v css.Value) bool {
	if v.Type == css.ValueNumber {
		return v.Num >= 1 && v.Num <= 1000
	}
	if v.Type != css.ValueKeyword {
		return false
	}
	switch v.Str {
	case "normal", "bold", "bolder", "lighter":
		return true
	}
	return false
}

func acceptedFirstLineFontStyle(v css.Value) bool {
	if v.Type != css.ValueKeyword {
		return false
	}
	switch v.Str {
	case "normal", "italic", "oblique":
		return true
	}
	return false
}

func acceptedFirstLineLineHeight(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueNumber, css.ValueFunc:
		return true
	case css.ValueKeyword:
		return v.Str == "normal"
	}
	return false
}

func acceptedFirstLineSpacing(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return true
	case css.ValueNumber:
		return v.Num == 0
	case css.ValueKeyword:
		return v.Str == "normal"
	}
	return false
}

func DeclarationChanges(prop, value string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	value = strings.TrimSpace(value)
	if prop == "" || value == "" {
		return false
	}
	base := DefaultStyle()
	test := DefaultStyle()
	applyProperty(&test, prop, value, css.ParseValue(value), base.FontSize, &CustomFonts{})
	return !computedStyleEqual(&base, &test)
}

func computedStyleEqual(a, b *ComputedStyle) bool {
	left := *a
	right := *b
	left.Custom = nil
	right.Custom = nil
	left.Starting = nil
	right.Starting = nil
	var lr, rr RareStyle
	if left.Rare != nil {
		lr = *left.Rare
		left.Rare = nil
	}
	if right.Rare != nil {
		rr = *right.Rare
		right.Rare = nil
	}
	if !reflect.DeepEqual(lr, rr) {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func applyProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts) {
	applyPropertySpecified(cs, prop, value, parsed, parentFontSize, fonts, false)
}

func applyPropertySpecified(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) {
	if bit := firstLineLonghandMask(prop); bit != 0 {
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "initial" {
				applyFirstLineInitial(cs, prop)
				if author {
					cs.firstLineSpecified |= bit
				}
			}
			return
		}
	}
	switch prop {
	case "display":
		applyDisplay(cs, value)
	case "position":
		cs.Position = parsePosition(value)
	case "float":
		cs.Float = parseFloatProp(value)
	case "clear":
		cs.Clear = parseClear(value)
	case "overflow":
		fields := strings.Fields(strings.ToLower(value))
		if len(fields) == 0 {
			break
		}
		x := parseOverflowProp(fields[0])
		y := x
		if len(fields) > 1 {
			y = parseOverflowProp(fields[1])
		}
		cs.OverflowX, cs.OverflowY = x, y
		if x == y {
			cs.Overflow = x
		} else {
			cs.Overflow = OverflowVisible
		}
	case "overflow-x":
		cs.OverflowX = parseOverflowProp(value)
	case "overflow-y":
		cs.OverflowY = parseOverflowProp(value)
	case "box-sizing":
		if value == "border-box" {
			cs.BoxSizing = BoxSizingBorderBox
		} else if value == "content-box" {
			cs.BoxSizing = BoxSizingContentBox
		}
	case "visibility":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "inherit", "unset":
			if cs.Visibility == "" {
				cs.Visibility = "visible"
			}
		case "initial":
			cs.Visibility = "visible"
		default:
			cs.Visibility = v
		}
	case "content-visibility":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "hidden" || val == "auto" || val == "visible" {
			cs.ContentVisibility = val
		}
	case "contain-intrinsic-size":
		fields := strings.Fields(strings.ToLower(value))
		var lens []float32
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				lens = append(lens, resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize))
			}
		}
		if len(lens) == 1 {
			cs.ContainIntrinsicWidth = lens[0]
			cs.ContainIntrinsicHeight = lens[0]
		} else if len(lens) >= 2 {
			cs.ContainIntrinsicWidth = lens[0]
			cs.ContainIntrinsicHeight = lens[1]
		}
	case "contain-intrinsic-width":
		fields := strings.Fields(strings.ToLower(value))
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				cs.ContainIntrinsicWidth = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
				break
			}
		}
	case "contain-intrinsic-height":
		fields := strings.Fields(strings.ToLower(value))
		for _, f := range fields {
			if f == "auto" || f == "none" {
				continue
			}
			v := css.ParseValue(f)
			if lengthSpecified(v) {
				cs.ContainIntrinsicHeight = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
				break
			}
		}
	case "anchor-name":
		cs.ensureRare().AnchorName = strings.TrimSpace(value)
	case "position-anchor":
		cs.ensureRare().PositionAnchor = strings.TrimSpace(value)
	case "position-area":
		cs.ensureRare().PositionArea = strings.ToLower(strings.TrimSpace(value))
	case "text-wrap", "text-wrap-mode", "text-wrap-style":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "wrap" || val == "nowrap" || val == "balance" || val == "pretty" {
			cs.TextWrap = val
		}
	case "line-clamp", "-webkit-line-clamp":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.LineClamp = 0
		} else if n, err := strconv.Atoi(val); err == nil && n >= 0 {
			cs.LineClamp = n
		}
	case "view-transition-name":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.ensureRare().ViewTransitionName = "none"
		} else {
			cs.ensureRare().ViewTransitionName = val
		}
	case "scroll-timeline-name":
		cs.ensureRare().ScrollTimelineName = strings.TrimSpace(value)
	case "scroll-timeline-axis":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "block" || val == "inline" || val == "x" || val == "y" {
			cs.ensureRare().ScrollTimelineAxis = val
		}
	case "scroll-timeline":
		fields := strings.Fields(strings.TrimSpace(value))
		for _, f := range fields {
			lower := strings.ToLower(f)
			if lower == "block" || lower == "inline" || lower == "x" || lower == "y" {
				cs.ensureRare().ScrollTimelineAxis = lower
			} else {
				cs.ensureRare().ScrollTimelineName = f
			}
		}
	case "view-timeline-name":
		cs.ensureRare().ViewTimelineName = strings.TrimSpace(value)
	case "view-timeline-axis":
		val := strings.ToLower(strings.TrimSpace(value))
		if val == "block" || val == "inline" || val == "x" || val == "y" {
			cs.ViewTimelineAxis = val
		}
	case "view-timeline-inset":
		cs.ViewTimelineInset = strings.TrimSpace(value)
	case "view-timeline":
		fields := strings.Fields(strings.TrimSpace(value))
		for _, f := range fields {
			lower := strings.ToLower(f)
			if lower == "block" || lower == "inline" || lower == "x" || lower == "y" {
				cs.ViewTimelineAxis = lower
			} else {
				cs.ensureRare().ViewTimelineName = f
			}
		}
	case "animation-timeline":
		cs.AnimationTimeline = strings.TrimSpace(value)
	case "scroll-behavior":
		switch strings.TrimSpace(strings.ToLower(value)) {
		case "auto", "smooth":
			cs.ensureRare().ScrollBehavior = strings.TrimSpace(strings.ToLower(value))
		}
	case "scroll-snap-type":
		fields := strings.Fields(strings.ToLower(value))
		if len(fields) == 1 {
			if fields[0] == "none" {
				cs.ScrollSnapType = "none"
			} else if fields[0] == "mandatory" || fields[0] == "proximity" {
				cs.ScrollSnapStrictness = fields[0]
			} else {
				cs.ScrollSnapType = fields[0]
			}
		} else if len(fields) >= 2 {
			for _, f := range fields {
				switch f {
				case "none", "x", "y", "block", "inline", "both":
					cs.ScrollSnapType = f
				case "mandatory", "proximity":
					cs.ScrollSnapStrictness = f
				}
			}
		}
	case "scroll-snap-align":
		cs.ScrollSnapAlign = strings.TrimSpace(strings.ToLower(value))
	case "scroll-snap-stop":
		cs.ScrollSnapStop = strings.TrimSpace(strings.ToLower(value))
	case "scroll-padding":
		t, r, b, l := parsePaddingShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.ScrollPaddingTop = t
		cs.ScrollPaddingRight = r
		cs.ScrollPaddingBottom = b
		cs.ScrollPaddingLeft = l
	case "scroll-padding-top":
		cs.ScrollPaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-right":
		cs.ScrollPaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-bottom":
		cs.ScrollPaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-padding-left":
		cs.ScrollPaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin":
		t, r, b, l, _, _, _, _ := parseMarginShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.ScrollMarginTop = t
		cs.ScrollMarginRight = r
		cs.ScrollMarginBottom = b
		cs.ScrollMarginLeft = l
	case "scroll-margin-top":
		cs.ScrollMarginTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-right":
		cs.ScrollMarginRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-bottom":
		cs.ScrollMarginBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "scroll-margin-left":
		cs.ScrollMarginLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "font-palette":
		cs.FontPalette = strings.TrimSpace(value)
	case "offset-path":
		cs.OffsetPath = strings.TrimSpace(value)
	case "offset-distance":
		cs.OffsetDistance = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "offset-rotate":
		cs.OffsetRotate = strings.TrimSpace(value)
	case "offset":
		val := strings.TrimSpace(value)
		if strings.EqualFold(val, "none") {
			cs.OffsetPath = "none"
			cs.OffsetDistance = 0
			cs.OffsetRotate = "auto"
		} else {
			pathStr := ""
			rem := val
			if idx := strings.Index(val, "path("); idx != -1 {
				closeIdx := strings.Index(val[idx:], ")")
				if closeIdx != -1 {
					pathStr = val[idx : idx+closeIdx+1]
					rem = strings.TrimSpace(val[:idx] + " " + val[idx+closeIdx+1:])
				}
			} else if idx := strings.Index(val, "ray("); idx != -1 {
				closeIdx := strings.Index(val[idx:], ")")
				if closeIdx != -1 {
					pathStr = val[idx : idx+closeIdx+1]
					rem = strings.TrimSpace(val[:idx] + " " + val[idx+closeIdx+1:])
				}
			}
			if pathStr != "" {
				cs.OffsetPath = pathStr
			}
			fields := strings.Fields(rem)
			for _, f := range fields {
				p := css.ParseValue(f)
				if p.Type == css.ValueLength || (p.Type == css.ValueNumber && p.Num == 0) {
					cs.OffsetDistance = resolveLengthEm(p, 0, cs.FontSize, cs.rootFontSize)
				} else if strings.EqualFold(f, "auto") || strings.EqualFold(f, "reverse") || strings.HasSuffix(f, "deg") || strings.HasSuffix(f, "rad") || strings.HasSuffix(f, "turn") {
					cs.OffsetRotate = f
				} else if cs.OffsetPath == "" {
					cs.OffsetPath = f
				}
			}
		}
	case "shape-outside":
		cs.ShapeOutside = strings.TrimSpace(value)
	case "shape-margin":
		cs.ShapeMargin = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "clip":
		parts := parsed.Parts
		if parsed.Type == css.ValueFunc && strings.EqualFold(parsed.Func, "rect") {
			inner := value
			if i := strings.Index(inner, "("); i >= 0 && strings.HasSuffix(inner, ")") {
				inner = inner[i+1 : len(inner)-1]
			}
			var split []css.Value
			for _, f := range strings.Fields(strings.ReplaceAll(inner, ",", " ")) {
				split = append(split, css.ParseValue(f))
			}
			if len(split) == 4 {
				parts = split
			}
		}
		if parsed.Type == css.ValueFunc && strings.EqualFold(parsed.Func, "rect") && len(parts) == 4 {
			cs.HasClip = true
			cs.ClipTop = resolveLengthEm(parts[0], 0, cs.FontSize)
			cs.ClipRight = resolveLengthEm(parts[1], 0, cs.FontSize)
			cs.ClipBottom = resolveLengthEm(parts[2], 0, cs.FontSize)
			cs.ClipLeft = resolveLengthEm(parts[3], 0, cs.FontSize)
		} else if value == "auto" {
			cs.HasClip = false
		}
	case "content":
		cs.ContentRaw = strings.TrimSpace(value)
		if parsed.Type == css.ValueString {
			cs.Content = parsed.Str
			cs.ContentIsString = true
		} else if parts, ok := ParseContentParts(value); ok {
			cs.Content = ""
			cs.ContentIsString = false
			cs.ContentParts = parts
		} else {
			cs.Content = value
			cs.ContentIsString = false
		}
	case "counter-reset":
		cs.CounterReset = ParseCounterDecls(value, 0)
		cs.ensureRare().CounterResetRaw = strings.TrimSpace(value)
	case "counter-set":
		cs.CounterSet = ParseCounterDecls(value, 0)
		cs.ensureRare().CounterSetRaw = strings.TrimSpace(value)
	case "counter-increment":
		cs.CounterIncrement = ParseCounterDecls(value, 1)
		cs.ensureRare().CounterIncrementRaw = strings.TrimSpace(value)
	case "contain":
		cs.Contain = strings.ToLower(strings.TrimSpace(value))
	case "opacity":
		if v, percent, ok := css.EvalOpacity(value); ok {
			if percent {
				v /= 100
			}
			cs.Opacity = clampOpacity(v)
		}
	case "z-index":
		if value == "auto" {
			cs.HasZIndex = false
		} else if parsed.Type == css.ValueFunc {
			if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, cs.FontSize, 16, 1440, 900); ok {
				cs.HasZIndex = true
				cs.ZIndex = int32(v)
			}
		} else {
			cs.HasZIndex = true
			cs.ZIndex = int32(parsed.Num)
		}

	case "container-type":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "size", "inline-size":
			cs.ContainerType = v
		default:
			cs.ContainerType = "normal"
		}
	case "container-name":
		cs.ContainerName = normalizeContainerName(value)
	case "container":
		parts := strings.Split(value, "/")
		if len(parts) == 2 {
			name := strings.TrimSpace(parts[0])
			typ := strings.ToLower(strings.TrimSpace(parts[1]))
			if name == "none" {
				cs.ContainerName = ""
			} else {
				cs.ContainerName = name
			}
			switch typ {
			case "normal", "size", "inline-size":
				cs.ContainerType = typ
			default:
				cs.ContainerType = "normal"
			}
		} else {
			val := strings.TrimSpace(value)
			valLower := strings.ToLower(val)
			if valLower == "normal" || valLower == "size" || valLower == "inline-size" {
				cs.ContainerType = valLower
				cs.ContainerName = ""
			} else if valLower == "none" {
				cs.ContainerName = ""
				cs.ContainerType = "normal"
			} else {
				cs.ContainerName = val
				cs.ContainerType = "normal"
			}
		}

	case "width", "inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyHeightSize(cs, value, parsed)
		} else {
			applyWidthSize(cs, value, parsed)
		}
	case "height", "block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyHeightSize(cs, value, parsed)
		} else {
			applyWidthSize(cs, value, parsed)
		}
	case "min-width", "min-inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMinHeightSize(cs, value, parsed)
		} else {
			applyMinWidthSize(cs, value, parsed)
		}
	case "min-height", "min-block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMinHeightSize(cs, value, parsed)
		} else {
			applyMinWidthSize(cs, value, parsed)
		}
	case "max-width", "max-inline-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMaxHeightSize(cs, value, parsed)
		} else {
			applyMaxWidthSize(cs, value, parsed)
		}
	case "max-height", "max-block-size":
		if sizeSlotIsHeight(prop, cs.WritingMode) {
			applyMaxHeightSize(cs, value, parsed)
		} else {
			applyMaxWidthSize(cs, value, parsed)
		}

	case "margin":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writeMarginGroup(cs.inheritedMargin)
			} else {
				cs.writeMarginGroup(marginGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		t, r, b, l, tAuto, rAuto, bAuto, lAuto := parseMarginShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.MarginTop = t
		cs.MarginRight = r
		cs.MarginBottom = b
		cs.MarginLeft = l
		cs.MarginTopAuto = tAuto
		cs.MarginRightAuto = rAuto
		cs.MarginBottomAuto = bAuto
		cs.MarginLeftAuto = lAuto
	case "margin-top":
		cs.MarginTopAuto = valueIsAuto(parsed)
		cs.MarginTop = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-right":
		cs.MarginRightAuto = valueIsAuto(parsed)
		cs.MarginRight = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-bottom":
		cs.MarginBottomAuto = valueIsAuto(parsed)
		cs.MarginBottom = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)
	case "margin-left":
		cs.MarginLeftAuto = valueIsAuto(parsed)
		cs.MarginLeft = resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize)

	case "padding":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writePaddingGroup(cs.inheritedPadding)
			} else {
				cs.writePaddingGroup(paddingGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		t, r, b, l := parsePaddingShorthand(value, cs.FontSize, cs.rootFontSize)
		cs.PaddingTop = t
		cs.PaddingRight = r
		cs.PaddingBottom = b
		cs.PaddingLeft = l
	case "padding-top":
		cs.PaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-right":
		cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-bottom":
		cs.PaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-left":
		cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)

	case "margin-block":
		a, b := logicalMarginPair(value, MarginAuto, cs.FontSize, cs.rootFontSize)
		aAuto, bAuto := logicalMarginAutos(value)
		cs.setMarginSide(borderBlockStartSide(cs), a, aAuto)
		cs.setMarginSide(borderBlockEndSide(cs), b, bAuto)
	case "margin-inline":
		a, b := logicalMarginPair(value, MarginAuto, cs.FontSize, cs.rootFontSize)
		aAuto, bAuto := logicalMarginAutos(value)
		cs.setMarginSide(borderInlineStartSide(cs), a, aAuto)
		cs.setMarginSide(borderInlineEndSide(cs), b, bAuto)
	case "margin-block-start":
		cs.setMarginSide(borderBlockStartSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-block-end":
		cs.setMarginSide(borderBlockEndSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-inline-start":
		cs.setMarginSide(borderInlineStartSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "margin-inline-end":
		cs.setMarginSide(borderInlineEndSide(cs), resolveMarginLengthEm(parsed, MarginAuto, cs.FontSize, cs.rootFontSize), valueIsAuto(parsed))
	case "padding-block":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.PaddingTop, cs.PaddingBottom = a, b
	case "padding-inline":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.PaddingLeft, cs.PaddingRight = a, b
	case "padding-block-start":
		cs.PaddingTop = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-block-end":
		cs.PaddingBottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "padding-inline-start":
		if cs.Direction == "rtl" {
			cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		} else {
			cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
	case "padding-inline-end":
		if cs.Direction == "rtl" {
			cs.PaddingLeft = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		} else {
			cs.PaddingRight = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}

	case "border-inline":
		w, s, c := parseBorderShorthand(value)
		cs.BorderLeftWidth, cs.BorderRightWidth = w, w
		cs.BorderLeftStyle, cs.BorderRightStyle = s, s
		cs.BorderLeftColor, cs.BorderRightColor = c, c
	case "border-block":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth, cs.BorderBottomWidth = w, w
		cs.BorderTopStyle, cs.BorderBottomStyle = s, s
		cs.BorderTopColor, cs.BorderBottomColor = c, c
	case "border-inline-start":
		w, s, c := parseBorderShorthand(value)
		if cs.Direction == "rtl" {
			cs.BorderRightWidth, cs.BorderRightStyle, cs.BorderRightColor = w, s, c
		} else {
			cs.BorderLeftWidth, cs.BorderLeftStyle, cs.BorderLeftColor = w, s, c
		}
	case "border-inline-end":
		w, s, c := parseBorderShorthand(value)
		if cs.Direction == "rtl" {
			cs.BorderLeftWidth, cs.BorderLeftStyle, cs.BorderLeftColor = w, s, c
		} else {
			cs.BorderRightWidth, cs.BorderRightStyle, cs.BorderRightColor = w, s, c
		}
	case "border-block-start":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth, cs.BorderTopStyle, cs.BorderTopColor = w, s, c
	case "border-block-end":
		w, s, c := parseBorderShorthand(value)
		cs.BorderBottomWidth, cs.BorderBottomStyle, cs.BorderBottomColor = w, s, c
	case "border-inline-width":
		w := resolveLength(parsed, 0)
		cs.BorderLeftWidth, cs.BorderRightWidth = w, w
	case "border-block-width":
		w := resolveLength(parsed, 0)
		cs.BorderTopWidth, cs.BorderBottomWidth = w, w
	case "border-inline-start-width":
		w := resolveLength(parsed, 0)
		if cs.Direction == "rtl" {
			cs.BorderRightWidth = w
		} else {
			cs.BorderLeftWidth = w
		}
	case "border-inline-end-width":
		w := resolveLength(parsed, 0)
		if cs.Direction == "rtl" {
			cs.BorderLeftWidth = w
		} else {
			cs.BorderRightWidth = w
		}
	case "border-block-start-width":
		cs.BorderTopWidth = resolveLength(parsed, 0)
	case "border-block-end-width":
		cs.BorderBottomWidth = resolveLength(parsed, 0)
	case "border-inline-style":
		cs.BorderLeftStyle, cs.BorderRightStyle = value, value
	case "border-block-style":
		cs.BorderTopStyle, cs.BorderBottomStyle = value, value
	case "border-inline-start-style":
		if cs.Direction == "rtl" {
			cs.BorderRightStyle = value
		} else {
			cs.BorderLeftStyle = value
		}
	case "border-inline-end-style":
		if cs.Direction == "rtl" {
			cs.BorderLeftStyle = value
		} else {
			cs.BorderRightStyle = value
		}
	case "border-block-start-style":
		cs.BorderTopStyle = value
	case "border-block-end-style":
		cs.BorderBottomStyle = value
	case "border-inline-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		cs.BorderLeftColor, cs.BorderRightColor = clr, clr
	case "border-block-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		cs.BorderTopColor, cs.BorderBottomColor = clr, clr
	case "border-inline-start-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		if cs.Direction == "rtl" {
			cs.BorderRightColor = clr
		} else {
			cs.BorderLeftColor = clr
		}
	case "border-inline-end-color":
		clr := parseColorValueWithScheme(value, cs.scheme())
		if cs.Direction == "rtl" {
			cs.BorderLeftColor = clr
		} else {
			cs.BorderRightColor = clr
		}
	case "border-block-start-color":
		cs.BorderTopColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-block-end-color":
		cs.BorderBottomColor = parseColorValueWithScheme(value, cs.scheme())

	case "border":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth = w
		cs.BorderRightWidth = w
		cs.BorderBottomWidth = w
		cs.BorderLeftWidth = w
		cs.BorderTopStyle = s
		cs.BorderRightStyle = s
		cs.BorderBottomStyle = s
		cs.BorderLeftStyle = s
		cs.BorderTopColor = c
		cs.BorderRightColor = c
		cs.BorderBottomColor = c
		cs.BorderLeftColor = c
	case "outline":
		w, s, c := parseBorderShorthand(value)
		cs.OutlineWidth = w
		cs.OutlineStyle = s
		cs.OutlineColor = c
	case "outline-width":
		cs.OutlineWidth = resolveLength(parsed, 0)
	case "outline-style":
		cs.OutlineStyle = strings.ToLower(value)
	case "outline-color":
		cs.OutlineColor = parseColorValueWithScheme(value, cs.scheme())
	case "outline-offset":
		cs.OutlineOffset = resolveLength(parsed, 0)
	case "border-width":
		t, r, b, l := parseBorderWidthShorthand(value, cs.FontSize)
		cs.BorderTopWidth = t
		cs.BorderRightWidth = r
		cs.BorderBottomWidth = b
		cs.BorderLeftWidth = l
	case "border-top-width":
		cs.BorderTopWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-right-width":
		cs.BorderRightWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-bottom-width":
		cs.BorderBottomWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-left-width":
		cs.BorderLeftWidth = borderWidthLength(parsed, cs.FontSize)
	case "border-style":
		t, r, b, l := parseBorderStyles(value)
		cs.BorderTopStyle = t
		cs.BorderRightStyle = r
		cs.BorderBottomStyle = b
		cs.BorderLeftStyle = l
	case "border-top-style":
		cs.BorderTopStyle = value
	case "border-right-style":
		cs.BorderRightStyle = value
	case "border-bottom-style":
		cs.BorderBottomStyle = value
	case "border-left-style":
		cs.BorderLeftStyle = value
	case "border-color":
		colors := parseBorderColorsWithScheme(value, cs.scheme())
		cs.BorderTopColor = colors[0]
		cs.BorderRightColor = colors[1]
		cs.BorderBottomColor = colors[2]
		cs.BorderLeftColor = colors[3]
	case "border-top-color":
		cs.BorderTopColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-right-color":
		cs.BorderRightColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-bottom-color":
		cs.BorderBottomColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-left-color":
		cs.BorderLeftColor = parseColorValueWithScheme(value, cs.scheme())
	case "border-top":
		w, s, c := parseBorderShorthand(value)
		cs.BorderTopWidth = w
		cs.BorderTopStyle = s
		cs.BorderTopColor = c
	case "border-right":
		w, s, c := parseBorderShorthand(value)
		cs.BorderRightWidth = w
		cs.BorderRightStyle = s
		cs.BorderRightColor = c
	case "border-bottom":
		w, s, c := parseBorderShorthand(value)
		cs.BorderBottomWidth = w
		cs.BorderBottomStyle = s
		cs.BorderBottomColor = c
	case "border-left":
		w, s, c := parseBorderShorthand(value)
		cs.BorderLeftWidth = w
		cs.BorderLeftStyle = s
		cs.BorderLeftColor = c
	case "border-radius":
		parseBorderRadius(cs, value)
	case "border-top-left-radius":
		parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
	case "border-top-right-radius":
		parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
	case "border-bottom-right-radius":
		parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
	case "border-bottom-left-radius":
		parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
	case "border-start-start-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
		}
	case "border-start-end-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[0], &cs.BorderRadiusPct[0], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[1], &cs.BorderRadiusPct[1], value)
		}
	case "border-end-start-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
		}
	case "border-end-end-radius":
		if cs.Direction == "rtl" {
			parseCornerRadius(cs, &cs.BorderRadius[3], &cs.BorderRadiusPct[3], value)
		} else {
			parseCornerRadius(cs, &cs.BorderRadius[2], &cs.BorderRadiusPct[2], value)
		}
	case "border-image-source":
		cs.BorderImage.Source = css.ParseBorderImageSource(value)
		cs.BorderImage.SourceRaw = strings.TrimSpace(value)
	case "border-image-slice":
		if bi, ok := css.ParseBorderImageSlice(value); ok {
			mergeBorderImage(&cs.BorderImage, bi)
		}
		if strings.Contains(value, "calc(") {
			cs.BorderImage.SliceComputed = resolveComputedCalcTokens(value, cs.FontSize, false)
		}
	case "border-image-width":
		if bi, ok := css.ParseBorderImageWidth(value); ok {
			mergeBorderImage(&cs.BorderImage, bi)
		}
		if strings.Contains(value, "calc(") {
			cs.BorderImage.WidthComputed = resolveComputedCalcTokens(value, cs.FontSize, true)
		}
	case "border-image-outset":
		if bi, ok := css.ParseBorderImageOutset(value); ok {
			mergeBorderImage(&cs.BorderImage, bi)
		}
		if strings.Contains(value, "calc(") {
			cs.BorderImage.OutsetComputed = resolveComputedCalcTokens(value, cs.FontSize, true)
		}
	case "border-image-repeat":
		if bi, ok := css.ParseBorderImageRepeat(value); ok {
			mergeBorderImage(&cs.BorderImage, bi)
		}
	case "border-image":
		applyBorderImageShorthand(cs, value)
	case "top":
		if isAnchorFunc(value) {
			cs.ensureRare().TopAnchor = extractAnchorArgs(value)
			cs.HasTop = true
		} else {
			cs.Top = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasTop = lengthSpecified(parsed)
			cs.TopPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().TopCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.TopCalc = ""
				}
			}
		}
	case "right":
		if isAnchorFunc(value) {
			cs.ensureRare().RightAnchor = extractAnchorArgs(value)
			cs.HasRight = true
		} else {
			cs.Right = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().RightCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.RightCalc = ""
				}
			}
		}
	case "bottom":
		if isAnchorFunc(value) {
			cs.ensureRare().BottomAnchor = extractAnchorArgs(value)
			cs.HasBottom = true
		} else {
			cs.Bottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasBottom = lengthSpecified(parsed)
			cs.BottomPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().BottomCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.BottomCalc = ""
				}
			}
		}
	case "left":
		if isAnchorFunc(value) {
			cs.ensureRare().LeftAnchor = extractAnchorArgs(value)
			cs.HasLeft = true
		} else {
			cs.Left = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
				cs.ensureRare().LeftCalc = strings.TrimSpace(value)
			} else {
				if cs.Rare != nil {
					cs.Rare.LeftCalc = ""
				}
			}
		}
	case "inset":
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "inherit" {
				cs.writeInsetGroup(cs.inheritedInset)
			} else {
				cs.writeInsetGroup(insetGroup{})
			}
			break
		}
		if hasMixedCSSWideKeyword(parsed) {
			break
		}
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		applyInset := func(dst *float32, has *bool, pct *bool, calc *string, v css.Value, raw string) {
			*dst = resolveLengthEm(v, 0, cs.FontSize, cs.rootFontSize)
			*has = lengthSpecified(v)
			*pct = v.Type == css.ValuePercentage
			*calc = insetCalcString(v, raw)
		}
		ensureInsetCalc := func() *RareStyle {
			r := cs.ensureRare()
			return r
		}
		switch len(parts) {
		case 1:
			v := css.ParseValue(parts[0])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v, parts[0])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v, parts[0])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v, parts[0])
		case 2:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v1, parts[1])
		case 3:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			v2 := css.ParseValue(parts[2])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v1, parts[1])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v2, parts[2])
		case 4:
			v0 := css.ParseValue(parts[0])
			v1 := css.ParseValue(parts[1])
			v2 := css.ParseValue(parts[2])
			v3 := css.ParseValue(parts[3])
			r := ensureInsetCalc()
			applyInset(&cs.Top, &cs.HasTop, &cs.TopPct, &r.TopCalc, v0, parts[0])
			applyInset(&cs.Right, &cs.HasRight, &cs.RightPct, &r.RightCalc, v1, parts[1])
			applyInset(&cs.Bottom, &cs.HasBottom, &cs.BottomPct, &r.BottomCalc, v2, parts[2])
			applyInset(&cs.Left, &cs.HasLeft, &cs.LeftPct, &r.LeftCalc, v3, parts[3])
		}
	case "inset-block":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		cs.Top, cs.Bottom = a, b
		cs.HasTop, cs.HasBottom = true, true
	case "inset-inline":
		a, b := logicalPair(value, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Right, cs.Left = a, b
		} else {
			cs.Left, cs.Right = a, b
		}
		cs.HasLeft, cs.HasRight = true, true
	case "inset-block-start":
		cs.Top = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.HasTop = lengthSpecified(parsed)
		cs.TopPct = parsed.Type == css.ValuePercentage
		cs.ensureRare().TopCalc = insetCalcString(parsed, value)
	case "inset-block-end":
		cs.Bottom = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.HasBottom = lengthSpecified(parsed)
		cs.BottomPct = parsed.Type == css.ValuePercentage
		cs.ensureRare().BottomCalc = insetCalcString(parsed, value)
	case "inset-inline-start":
		val := resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Right = val
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().RightCalc = insetCalcString(parsed, value)
		} else {
			cs.Left = val
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().LeftCalc = insetCalcString(parsed, value)
		}
	case "inset-inline-end":
		val := resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		if cs.Direction == "rtl" {
			cs.Left = val
			cs.HasLeft = lengthSpecified(parsed)
			cs.LeftPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().LeftCalc = insetCalcString(parsed, value)
		} else {
			cs.Right = val
			cs.HasRight = lengthSpecified(parsed)
			cs.RightPct = parsed.Type == css.ValuePercentage
			cs.ensureRare().RightCalc = insetCalcString(parsed, value)
		}

	case "math-style":
		cs.ensureRare().MathStyle = strings.ToLower(strings.TrimSpace(value))

	case "math-depth":
		parentDepth := 0
		if cs.Rare != nil {
			parentDepth = cs.Rare.MathDepth
		}
		v := strings.ToLower(strings.TrimSpace(value))
		setDepth := func(n int) {
			cs.ensureRare().MathDepth = n
		}
		switch {
		case v == "auto-add":
			depth := parentDepth
			if cs.ensureRare().MathStyle == "compact" {
				depth++
			}
			setDepth(depth)
		case strings.HasPrefix(v, "add(") && strings.HasSuffix(v, ")"):
			inner := strings.TrimSpace(v[len("add(") : len(v)-1])
			if n, err := strconv.Atoi(inner); err == nil {
				setDepth(parentDepth + n)
			} else if strings.HasPrefix(inner, "calc(") {
				if f, ok := css.EvalCalc(inner, 16, 0, 0); ok {
					setDepth(parentDepth + int(math.Round(float64(f))))
				}
			}
		case strings.HasPrefix(v, "calc("):
			if f, ok := css.EvalCalc(v, 16, 0, 0); ok {
				setDepth(int(math.Round(float64(f))))
			}
		default:
			if n, err := strconv.Atoi(v); err == nil {
				setDepth(n)
			}
		}

	case "color-scheme":
		cs.ColorScheme = strings.ToLower(strings.TrimSpace(value))
	case "color":
		if _, canonOK := css.CanonicalComputedColor(value); canonOK {
			cs.ColorRaw = strings.ToLower(strings.TrimSpace(value))
		}
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.Color = c
			cs.ColorRaw = strings.ToLower(strings.TrimSpace(value))
		}
	case "accent-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.AccentColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.AccentColor = c
		}
	case "background-color":
		lowerValue := strings.ToLower(strings.TrimSpace(value))
		if strings.HasPrefix(lowerValue, "color-layers(") {
			if c, ok := css.ParseColorLayers(value, cs.Color, cs.scheme()); ok {
				cs.BackgroundColor = c
				cs.BackgroundColorRaw = ""
			}
			break
		}
		if lowerValue == "currentcolor" || strings.Contains(lowerValue, "currentcolor") || strings.Contains(lowerValue, "contrast-color(") {
			cs.BackgroundColorRaw = lowerValue
			cur := "rgba(" + strconv.Itoa(int(cs.Color.R)) + "," + strconv.Itoa(int(cs.Color.G)) + "," + strconv.Itoa(int(cs.Color.B)) + "," + strconv.FormatFloat(float64(cs.Color.A)/255.0, 'f', -1, 64) + ")"
			resolved := strings.ReplaceAll(lowerValue, "currentcolor", cur)
			if c, ok := css.ParseColorWithScheme(resolved, cs.scheme()); ok {
				cs.BackgroundColor = c
			}
			break
		}
		if strings.HasPrefix(lowerValue, "color(") || strings.HasPrefix(lowerValue, "color-mix(") {
			cs.BackgroundColorRaw = lowerValue
			if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
				cs.BackgroundColor = c
			}
			break
		}
		if _, canonOK := css.CanonicalComputedColor(value); canonOK {
			cs.BackgroundColorRaw = lowerValue
			cs.BackgroundColor = parseColorValueWithScheme(value, cs.scheme())
			break
		}
		cs.BackgroundColorRaw = ""
		cs.BackgroundColor = parseColorValueWithScheme(value, cs.scheme())
	case "background":
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionXRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionYRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundSizeRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundOriginRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundClipRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundRepeatRaw = ""
		}
		cs.BackgroundOrigin = BgBoxPadding
		cs.BackgroundClip = BgBoxBorder
		cs.BackgroundRepeat = BgRepeatRepeat
		cs.BackgroundRepeatY = BgRepeatRepeat
		cs.BackgroundAttachment = ""
		cs.BackgroundBlendModes = nil
		cs.BackgroundPosX = 0
		cs.BackgroundPosY = 0
		cs.BgPosXPct = false
		cs.BgPosYPct = false
		cs.BackgroundPosXMode = 0
		cs.BackgroundPosYMode = 0
		cs.BgSizeW = 0
		cs.BgSizeH = 0
		cs.BgSizeWPct = false
		cs.BgSizeHPct = false
		cs.BackgroundColorRaw = ""
		cs.BackgroundColor, cs.BackgroundGradient, cs.BackgroundRadialGradient = parseBackgroundWithScheme(value, cs.scheme())
		if target := extractBackgroundURL(value); target != "" {
			cs.BackgroundImage = target
			cs.BackgroundImageRaw = "url(\"" + target + "\")"
		} else {
			cs.BackgroundImage = ""
			cs.BackgroundImageRaw = ""
		}
		parseBackgroundShorthandExtras(cs, value)
	case "background-image":
		cs.BackgroundGradient = parseGradient(value)
		cs.BackgroundRadialGradient = parseRadialGradient(value)
		cs.BackgroundImage = extractBackgroundURL(value)
		cs.BackgroundImageRaw = strings.TrimSpace(value)
	case "mask-image", "-webkit-mask-image":
		cs.ensureRare().MaskGradient = parseGradient(value)
		cs.ensureRare().MaskRadialGradient = parseRadialGradient(value)
		cs.MaskImage = extractBackgroundURL(value)
	case "mask-repeat", "-webkit-mask-repeat":
		cs.MaskRepeat = strings.ToLower(strings.TrimSpace(value))
	case "mask-size", "-webkit-mask-size":
		cs.MaskSize = strings.ToLower(strings.TrimSpace(value))
	case "clip-path", "-webkit-clip-path":
		v := strings.TrimSpace(value)
		if strings.EqualFold(v, "none") {
			if cs.Rare != nil {
				cs.Rare.ClipPath = ""
			}
		} else {
			cs.ensureRare().ClipPath = v
		}
	case "mask-position", "-webkit-mask-position":
		cs.MaskPosition = strings.ToLower(strings.TrimSpace(value))
	case "mask", "-webkit-mask":
		v := strings.TrimSpace(value)
		cs.ensureRare().MaskGradient = parseGradient(v)
		cs.ensureRare().MaskRadialGradient = parseRadialGradient(v)
		if u := extractBackgroundURL(v); u != "" {
			cs.MaskImage = u
		} else if !cs.ensureRare().MaskGradient.Empty() || !cs.ensureRare().MaskRadialGradient.Empty() {
			cs.MaskImage = ""
		}
	case "background-repeat":
		cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(value)
		cs.ensureRare().BackgroundRepeatRaw = strings.ToLower(strings.TrimSpace(value))
	case "background-attachment":
		cs.BackgroundAttachment = strings.ToLower(strings.TrimSpace(value))
	case "background-origin":
		cs.BackgroundOrigin = parseBackgroundBox(value, false)
		cs.ensureRare().BackgroundOriginRaw = strings.TrimSpace(value)
	case "background-clip", "-webkit-background-clip":
		cs.BackgroundClip = parseBackgroundBox(value, true)
		cs.ensureRare().BackgroundClipRaw = strings.TrimSpace(value)
	case "background-blend-mode":
		if modes, ok := parseBackgroundBlendModes(value); ok {
			cs.BackgroundBlendModes = modes
		}
	case "will-change":
		if isValidWillChange(value) {
			cs.WillChange = strings.TrimSpace(strings.ToLower(value))
		}
	case "background-size":
		parseBackgroundSize(cs, value)
		cs.ensureRare().BackgroundSizeRaw = strings.TrimSpace(value)
	case "background-position":
		parseBackgroundPosition(cs, value)
		cs.ensureRare().BackgroundPositionRaw = strings.TrimSpace(value)
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionXRaw = ""
		}
		if cs.Rare != nil {
			cs.Rare.BackgroundPositionYRaw = ""
		}
	case "background-position-x":
		cs.ensureRare().BackgroundPositionXRaw = strings.TrimSpace(value)
	case "background-position-y":
		cs.ensureRare().BackgroundPositionYRaw = strings.TrimSpace(value)

	case "font-family":
		cs.FontFamily, cs.CustomFamily = parseFontFamily(value, fonts)
		cs.FontFamilyRaw = strings.TrimSpace(value)
		cs.fontFallbacks = fontSlotFallbacks(cs.FontFamilyRaw)
		cs.fontFallbacksReady = true
		if author && strings.TrimSpace(value) != "" && !hasMixedCSSWideKeyword(parsed) {
			cs.firstLineSpecified |= firstLineFontFamily
		}
	case "font-size":
		if strings.EqualFold(strings.TrimSpace(value), "math") {
			cs.FontSize = clampFontSize(parentFontSize)
			cs.MathFontSize = true
			break
		}
		sizeValue := parsed
		if resolved, changed := resolveLineHeightUnits(value, cs.LineHeight); changed {
			sizeValue = css.ParseValue(resolved)
		}
		cs.FontSize = clampFontSize(resolveFontSize(sizeValue, parentFontSize, cs.rootFontSize))
		if author && acceptedFirstLineFontSize(parsed) {
			cs.firstLineSpecified |= firstLineFontSize
		}
	case "font-weight":
		switch parsed.Type {
		case css.ValueNumber:
			cs.FontWeight = FontWeight(parsed.Num)
		case css.ValueFunc:
			if v, ok := css.EvalFuncWithRem(parsed.Func, parsed.Str, cs.FontSize, 16, 1440, 900); ok {
				if v < 1 {
					v = 1
				}
				if v > 1000 {
					v = 1000
				}
				cs.FontWeight = FontWeight(v)
			} else {
				cs.FontWeight = parseFontWeight(value)
			}
		case css.ValueKeyword:
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "bolder":
				cs.FontWeight = relativeFontWeight(cs.FontWeight, true)
			case "lighter":
				cs.FontWeight = relativeFontWeight(cs.FontWeight, false)
			default:
				cs.FontWeight = parseFontWeight(value)
			}
		default:
			cs.FontWeight = parseFontWeight(value)
		}
		if author && acceptedFirstLineFontWeight(parsed) {
			cs.firstLineSpecified |= firstLineFontWeight
		}
	case "font-style":
		cs.FontStyle = parseFontStyle(value)
		cs.FontStyleRaw = strings.ToLower(strings.Join(strings.Fields(value), " "))
		if author && acceptedFirstLineFontStyle(parsed) {
			cs.firstLineSpecified |= firstLineFontStyle
		}
	case "font":
		mask, ok := parseFontShorthand(cs, value, parentFontSize, cs.rootFontSize, fonts)
		if ok && author {
			cs.firstLineSpecified |= mask
		}
	case "line-height":
		cs.LineHeight = resolveLineHeight(parsed, cs.FontSize)
		cs.LineHeightRatio = lineHeightRatio(parsed)
		cs.LineHeightEm = lineHeightEm(parsed)
		if author && acceptedFirstLineLineHeight(parsed) {
			cs.firstLineSpecified |= firstLineLineHeight
		}
	case "direction":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "rtl" || v == "ltr" {
			cs.Direction = v
		}
	case "unicode-bidi":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "embed", "isolate", "bidi-override", "plaintext":
			cs.UnicodeBidi = v
		}
	case "text-align":
		cs.TextAlign = parseTextAlign(value, cs.Direction)
	case "text-indent":
		cs.TextIndent = resolveLength(parsed, 0)
	case "text-transform":
		cs.TextTransform = strings.ToLower(strings.TrimSpace(value))
	case "text-decoration":
		line, decoStyle, colour, thickness, ok := parseTextDecoration(value, cs.scheme(), cs.FontSize, cs.rootFontSize)
		if !ok {
			break
		}
		cs.TextDecoration = line
		cs.TextDecorationStyle = decoStyle
		cs.TextDecorationColor = colour
		cs.TextDecorationThickness = thickness
	case "text-decoration-line":
		if line, ok := parseTextDecorationLine(value); ok {
			cs.TextDecoration = line
		}
	case "text-decoration-style":
		if decoStyle, ok := parseTextDecorationStyle(value); ok {
			cs.TextDecorationStyle = decoStyle
		}
	case "text-decoration-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.TextDecorationColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.TextDecorationColor = c
		}
	case "text-underline-offset":
		if strings.TrimSpace(strings.ToLower(value)) == "auto" {
			cs.TextUnderlineOffset = 0
		} else {
			cs.TextUnderlineOffset = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
	case "text-decoration-thickness":
		if thickness, ok := parseTextDecorationThickness(value, parsed, cs.FontSize, cs.rootFontSize); ok {
			cs.TextDecorationThickness = thickness
		}
	case "white-space":
		cs.WhiteSpace = parseWhiteSpace(value)
	case "word-spacing":
		if strings.TrimSpace(strings.ToLower(value)) == "normal" {
			cs.WordSpacing = 0
		} else {
			cs.WordSpacing = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
		if author && acceptedFirstLineSpacing(parsed) {
			cs.firstLineSpecified |= firstLineWordSpacing
		}
	case "letter-spacing":
		if strings.TrimSpace(strings.ToLower(value)) == "normal" {
			cs.LetterSpacing = 0
		} else {
			cs.LetterSpacing = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		}
		if author && acceptedFirstLineSpacing(parsed) {
			cs.firstLineSpecified |= firstLineLetterSpacing
		}

	case "pointer-events":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "none", "visiblepainted", "visiblefill", "visiblestroke", "visible", "painted", "fill", "stroke", "all":
			cs.PointerEvents = v
		case "initial", "unset":
			cs.PointerEvents = "auto"
		}
	case "user-select", "-webkit-user-select":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "text", "none", "contain", "all":
			cs.UserSelect = v
		case "initial", "unset":
			cs.UserSelect = "auto"
		}

	case "caret-color":
		v := strings.TrimSpace(strings.ToLower(value))
		if v == "auto" {
			cs.CaretColor = css.Color{}
		} else if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.CaretColor = c
		}

	case "column-rule-color":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.ColumnRuleColor = c
		}
	case "fill":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.FillColor = c
		}
	case "stroke":
		if c, ok := css.ParseColorWithScheme(value, cs.scheme()); ok {
			cs.StrokeColor = c
		}

	case "touch-action":
		tokens := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
		valid := len(tokens) > 0
		for _, token := range tokens {
			switch token {
			case "auto", "none", "manipulation", "pan-x", "pan-y", "pan-left", "pan-right", "pan-up", "pan-down", "pinch-zoom":
			default:
				valid = false
			}
		}
		if valid {
			cs.ensureRare().TouchAction = strings.Join(tokens, " ")
		}

	case "overscroll-behavior":
		parts := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
		if len(parts) == 1 {
			switch parts[0] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorX = parts[0]
				cs.OverscrollBehaviorY = parts[0]
			}
		} else if len(parts) >= 2 {
			switch parts[0] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorX = parts[0]
			}
			switch parts[1] {
			case "auto", "contain", "none":
				cs.OverscrollBehaviorY = parts[1]
			}
		}
	case "overscroll-behavior-x", "overscroll-behavior-inline":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "contain", "none":
			cs.OverscrollBehaviorX = v
		}
	case "overscroll-behavior-y", "overscroll-behavior-block":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "contain", "none":
			cs.OverscrollBehaviorY = v
		}

	case "overflow-wrap", "word-wrap":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "break-word", "anywhere":
			cs.OverflowWrap = v
		case "initial", "unset":
			cs.OverflowWrap = "normal"
		}

	case "word-break":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "normal", "break-all", "keep-all", "break-word":
			cs.WordBreak = v
		case "initial", "unset":
			cs.WordBreak = "normal"
		}

	case "hyphens", "-webkit-hyphens":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "none", "manual", "auto":
			cs.Hyphens = v
		case "initial", "unset":
			cs.Hyphens = "manual"
		}

	case "tab-size":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "initial" || v == "unset" {
			cs.TabSize = 8
		} else if parsed.Type == css.ValueNumber && parsed.Num >= 0 {
			cs.TabSize = float32(parsed.Num)
		} else if parsed.Type == css.ValueLength {
			cs.TabSize = resolveLengthEm(parsed, 8, cs.FontSize, cs.rootFontSize)
		}

	case "writing-mode":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
			cs.WritingMode = v
		case "initial", "unset":
			cs.WritingMode = "horizontal-tb"
		}

	case "text-orientation":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "mixed", "upright", "sideways":
			cs.TextOrientation = v
		case "initial", "unset":
			cs.TextOrientation = "mixed"
		}

	case "font-variant-numeric":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "initial" || v == "unset" {
			cs.FontVariantNumeric = "normal"
		} else if v != "" {
			cs.FontVariantNumeric = v
		}

	case "font-variant-caps", "font-variant-ligatures", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-feature-settings", "font-variation-settings", "font-kerning",
		"font-optical-sizing", "font-size-adjust", "font-synthesis",
		"font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps",
		"font-synthesis-position", "font-stretch", "font-width", "font-language-override":
		v := strings.TrimSpace(value)
		if strings.EqualFold(v, "initial") || strings.EqualFold(v, "unset") {
			v = fontLonghandInitial(prop)
		}
		if v == "" || strings.EqualFold(v, "inherit") {
			break
		}
		switch prop {
		case "font-variant-caps":
			cs.ensureRare().FontVariantCaps = strings.ToLower(v)
		case "font-variant-ligatures":
			cs.ensureRare().FontVariantLigatures = strings.ToLower(v)
		case "font-variant-east-asian":
			cs.ensureRare().FontVariantEastAsian = strings.ToLower(v)
		case "font-variant-alternates":
			cs.ensureRare().FontVariantAlternates = strings.ToLower(v)
		case "font-variant-position":
			cs.ensureRare().FontVariantPosition = strings.ToLower(v)
		case "font-variant-emoji":
			cs.ensureRare().FontVariantEmoji = strings.ToLower(v)
		case "font-feature-settings":
			cs.ensureRare().FontFeatureSettings = v
		case "font-variation-settings":
			cs.ensureRare().FontVariationSettings = v
		case "font-kerning":
			cs.ensureRare().FontKerning = strings.ToLower(v)
		case "font-optical-sizing":
			cs.ensureRare().FontOpticalSizing = strings.ToLower(v)
		case "font-size-adjust":
			cs.ensureRare().FontSizeAdjust = v
		case "font-synthesis":
			cs.ensureRare().FontSynthesis = strings.ToLower(v)
		case "font-synthesis-weight":
			cs.ensureRare().FontSynthesisWeight = strings.ToLower(v)
		case "font-synthesis-style":
			cs.ensureRare().FontSynthesisStyle = strings.ToLower(v)
		case "font-synthesis-small-caps":
			cs.ensureRare().FontSynthesisSmallCaps = strings.ToLower(v)
		case "font-synthesis-position":
			cs.ensureRare().FontSynthesisPosition = strings.ToLower(v)
		case "font-stretch":
			cs.ensureRare().FontStretch = strings.ToLower(v)
			cs.ensureRare().FontWidth = strings.ToLower(v)
			cs.FontStretchSpecified = true
		case "font-width":
			cs.ensureRare().FontWidth = strings.ToLower(v)
			cs.ensureRare().FontStretch = strings.ToLower(v)
		case "font-language-override":
			cs.ensureRare().FontLanguageOverride = v
		}
	case "font-variant":
		parseFontVariantShorthand(cs, value)

	case "vertical-align":
		cs.VerticalAlign = value

	case "list-style-type":
		raw := strings.TrimSpace(value)
		cs.ListStyleType = parseListStyleType(strings.ToLower(raw))
		cs.ListStyleTypeRaw = CanonicalListStyleType(raw)
	case "list-style-position":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "inside" || v == "outside" {
			cs.ensureRare().ListStylePosition = v
		} else if v == "initial" || v == "unset" {
			cs.ensureRare().ListStylePosition = "outside"
		}
	case "list-style-image":
		cs.ListStyleImage = strings.TrimSpace(value)
	case "list-style":
		parseListStyleShorthand(cs, value)

	case "flex-direction":
		cs.FlexDirection = parseFlexDirection(value)
	case "flex-wrap":
		cs.FlexWrap = parseFlexWrap(value)
	case "flex-flow":
		parseFlexFlow(cs, value)
	case "justify-content":
		if validAlignKeyword(value) {
			cs.JustifyContent = strings.ToLower(strings.TrimSpace(value))
		}
	case "justify-self":
		if validAlignKeyword(value) {
			cs.JustifySelf = strings.ToLower(strings.TrimSpace(value))
		}
	case "align-items":
		if validAlignKeyword(value) {
			cs.AlignItems = strings.ToLower(strings.TrimSpace(value))
		}
	case "align-self":
		if validAlignKeyword(value) {
			cs.AlignSelf = strings.ToLower(strings.TrimSpace(value))
		}
	case "place-self":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 {
			cs.AlignSelf = parts[0]
			cs.JustifySelf = parts[0]
		}
		if len(parts) > 1 {
			cs.JustifySelf = parts[1]
		}
	case "place-content":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 && validAlignKeyword(parts[0]) {
			cs.AlignContent = strings.ToLower(strings.TrimSpace(parts[0]))
			cs.JustifyContent = cs.AlignContent
		}
		if len(parts) > 1 && validAlignKeyword(parts[1]) {
			cs.JustifyContent = strings.ToLower(strings.TrimSpace(parts[1]))
		}
	case "place-items":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 && validAlignKeyword(parts[0]) {
			cs.AlignItems = strings.ToLower(strings.TrimSpace(parts[0]))
			cs.JustifyItems = cs.AlignItems
		}
		if len(parts) > 1 && validAlignKeyword(parts[1]) {
			cs.JustifyItems = strings.ToLower(strings.TrimSpace(parts[1]))
		}
	case "flex-grow":
		if f, ok := flexFactor(value); ok {
			cs.FlexGrow = f
		}
	case "flex-shrink":
		if f, ok := flexFactor(value); ok {
			cs.FlexShrink = f
		}
	case "flex-basis":
		if kw := parseIntrinsicSizeKeyword(value); kw != IntrinsicSizeNone {
			cs.FlexBasisIntrinsic = kw
			cs.FlexBasis = -1
		} else {
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasis = resolveLength(parsed, -1)
		}
		cs.FlexBasisRaw = strings.TrimSpace(value)
	case "flex-line-count":
		if n, ok := ParseFlexLineCount(value); ok {
			cs.FlexLineCount = n
		}
	case "order":
		if parsed.Type == css.ValueNumber && parsed.Num == math.Trunc(parsed.Num) {
			cs.Order = int(parsed.Num)
		}
	case "object-fit":
		cs.ObjectFit = value
	case "image-rendering":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "auto", "crisp-edges", "pixelated", "optimizequality", "optimizespeed", "high-quality", "smooth":
			cs.ImageRendering = v
		}
	case "gap", "grid-gap":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) == 1 {
			g := resolveLengthEm(css.ParseValue(parts[0]), 0, cs.FontSize, cs.rootFontSize)
			cs.RowGap, cs.ColumnGap = g, g
			cs.ColumnGapNormal = parts[0] == "normal"
		} else if len(parts) >= 2 {
			cs.RowGap = resolveLengthEm(css.ParseValue(parts[0]), 0, cs.FontSize, cs.rootFontSize)
			cs.ColumnGap = resolveLengthEm(css.ParseValue(parts[1]), 0, cs.FontSize, cs.rootFontSize)
			cs.ColumnGapNormal = parts[1] == "normal"
		}
	case "row-gap", "grid-row-gap":
		cs.RowGap = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
	case "column-gap", "grid-column-gap":
		cs.ColumnGap = resolveLengthEm(parsed, 0, cs.FontSize, cs.rootFontSize)
		cs.ColumnGapNormal = value == "normal"
	case "column-count":
		if value == "auto" {
			cs.ColumnCount = 0
		} else if parsed.Type == css.ValueNumber && parsed.Num >= 1 && parsed.Num <= 2147483647 && math.Trunc(parsed.Num) == parsed.Num {
			cs.ColumnCount = int(parsed.Num)
		}
	case "columns":
		cs.ColumnCount = 0
		for _, tok := range strings.Fields(value) {
			if n := css.ParseValue(tok); n.Type == css.ValueNumber && n.Num >= 1 && n.Num <= 2147483647 && math.Trunc(n.Num) == n.Num {
				cs.ColumnCount = int(n.Num)
			}
		}
	case "column-span":
		cs.ColumnSpanAll = value == "all"
	case "break-inside":
		switch value {
		case "avoid", "avoid-column":
			cs.BreakInsideAvoid = true
		case "auto", "avoid-page", "avoid-region":
			cs.BreakInsideAvoid = false
		}
	case "grid-template-columns":
		cs.GridTemplateColumns = value
	case "grid-template-rows":
		cs.GridTemplateRows = value
	case "grid-template-areas":
		cs.GridTemplateAreas = value
	case "grid-auto-flow":
		switch v := strings.ToLower(strings.TrimSpace(value)); v {
		case "row", "column", "row dense", "column dense", "dense":
			cs.GridAutoFlow = v
		}
	case "grid-auto-columns":
		cs.GridAutoColumns = strings.TrimSpace(value)
	case "grid-auto-rows":
		cs.GridAutoRows = strings.TrimSpace(value)
	case "grid-template":
		parseGridTemplateShorthand(cs, value)
	case "grid-area":
		parseGridAreaShorthand(cs, value)
	case "grid-column":
		cs.GridColumn = strings.TrimSpace(value)
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-column-start":
		cs.GridColumn = buildGridPlacement(strings.TrimSpace(value), extractGridEnd(cs.GridColumn))
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-column-end":
		cs.GridColumn = buildGridPlacement(extractGridStart(cs.GridColumn), strings.TrimSpace(value))
		cs.GridColumnSpan = parseGridSpan(cs.GridColumn)
	case "grid-row":
		cs.GridRow = strings.TrimSpace(value)
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "grid-row-start":
		cs.GridRow = buildGridPlacement(strings.TrimSpace(value), extractGridEnd(cs.GridRow))
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "grid-row-end":
		cs.GridRow = buildGridPlacement(extractGridStart(cs.GridRow), strings.TrimSpace(value))
		cs.GridRowSpan = parseGridSpan(cs.GridRow)
	case "justify-items":
		if validAlignKeyword(value) {
			cs.JustifyItems = strings.ToLower(strings.TrimSpace(value))
		}
	case "align-content":
		if validAlignKeyword(value) {
			cs.AlignContent = strings.ToLower(strings.TrimSpace(value))
		}
	case "flex":
		parseFlexShorthand(cs, value)

	case "table-layout":
		cs.TableLayout = value
	case "caption-side":
		v := strings.ToLower(strings.TrimSpace(value))
		switch v {
		case "top", "bottom", "block-start", "block-end", "inline-start", "inline-end":
			cs.CaptionSide = v
		}
	case "empty-cells":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "show" || v == "hide" {
			cs.EmptyCells = v
		}
	case "overlay":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "auto" || v == "none" {
			cs.Overlay = v
		}
	case "border-collapse":
		cs.BorderCollapse = value == "collapse"
	case "border-spacing":
		var partsBuf [8]string
		parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
		if len(parts) > 0 {
			h := resolveBorderSpacingLength(parts[0], cs.FontSize)
			v := h
			if len(parts) > 1 {
				v = resolveBorderSpacingLength(parts[1], cs.FontSize)
			}
			if h < 0 {
				h = 0
			}
			if v < 0 {
				v = 0
			}
			cs.BorderSpacingH = h
			cs.BorderSpacingV = v
		}

	case "box-shadow":
		cs.BoxShadow = css.ParseBoxShadowWithEmAndScheme(value, cs.FontSize, cs.scheme())
	case "text-shadow":
		cs.TextShadow = css.ParseTextShadowWithEmAndScheme(value, cs.FontSize, cs.scheme())

	case "transition":
		cs.Transitions = css.ParseTransitionShorthand(value)
	case "transition-property":
		applyTransitionProperty(cs, value)
	case "transition-duration":
		applyTransitionDuration(cs, value)
	case "transition-timing-function":
		applyTransitionTimingFunction(cs, value)
	case "transition-delay":
		applyTransitionDelay(cs, value)
	case "transition-behavior":
		applyTransitionBehavior(cs, value)

	case "transform":
		cs.Transform = css.ParseTransform(value)
	case "transform-origin":
		cs.TransformOrigin = css.ParseTransformOrigin(value)
	case "backface-visibility":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "visible", "hidden":
			cs.ensureRare().BackfaceVisibility = strings.ToLower(strings.TrimSpace(value))
		}
	case "transform-style":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "flat", "preserve-3d":
			cs.ensureRare().TransformStyle = strings.ToLower(strings.TrimSpace(value))
		}
	case "perspective":
		v := strings.TrimSpace(value)
		lower := strings.ToLower(v)
		if lower == "none" {
			cs.ensureRare().Perspective = "none"
		} else if lower == "0" {
			cs.ensureRare().Perspective = "0px"
		} else if p := css.ParseValue(v); p.Type == css.ValueLength && p.Num >= 0 {
			cs.ensureRare().Perspective = v
		}
	case "scale":
		if canonical, ok := css.ParseScaleProperty(value); ok {
			cs.ensureRare().Scale = canonical
		}
	case "rotate":
		if _, computed, ok := css.ParseRotateProperty(value); ok {
			cs.ensureRare().Rotate = computed
		}
	case "filter":
		cs.Filter = css.ParseFilter(value)

	case "animation":
		cs.Animations = css.ParseAnimationShorthandList(value)
		cs.syncAnimationScalars()
	case "animation-name":
		cs.Animations.Names = css.ParseAnimationNameList(value)
		cs.syncAnimationScalars()
	case "animation-duration":
		cs.Animations.Durations = css.ParseAnimationDurationList(value)
		cs.syncAnimationScalars()
	case "animation-timing-function":
		cs.Animations.Timings = css.ParseAnimationTimingList(value)
		cs.syncAnimationScalars()
	case "animation-delay":
		cs.Animations.Delays = css.ParseAnimationDelayList(value)
		cs.syncAnimationScalars()
	case "animation-iteration-count":
		cs.Animations.IterCounts = css.ParseAnimationIterationList(value)
		cs.syncAnimationScalars()
	case "animation-direction":
		cs.Animations.Directions = css.ParseAnimationDirectionList(value)
		cs.syncAnimationScalars()
	case "animation-fill-mode":
		cs.Animations.FillModes = css.ParseAnimationFillModeList(value)
		cs.syncAnimationScalars()
	case "animation-play-state":
		cs.Animations.PlayStates = css.ParseAnimationPlayStateList(value)
		cs.syncAnimationScalars()
	case "backdrop-filter", "-webkit-backdrop-filter":
		cs.BackdropFilter = css.ParseFilter(value)
	case "quotes":
		cs.Quotes = parseQuotes(value)
	case "aspect-ratio":
		cs.AspectRatio = parseAspectRatio(value)
	}
}

func parseAspectRatio(v string) float32 {
	v = strings.TrimSpace(v)
	if v == "" || v == "none" || v == "auto" {
		return 0
	}
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "auto ") {
		v = strings.TrimSpace(v[5:])
	}
	parts := strings.Split(v, "/")
	if len(parts) == 2 {
		w, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 32)
		h, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 32)
		if err1 == nil && err2 == nil && w > 0 && h > 0 {
			return float32(w / h)
		}
		return 0
	}
	if len(parts) == 1 {
		w, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 32)
		if err == nil && w > 0 {
			return float32(w)
		}
	}
	return 0
}

func parseQuotes(value string) []string {
	v := strings.TrimSpace(value)
	lower := strings.ToLower(v)
	if lower == "none" {
		return []string{}
	}
	if lower == "auto" {
		return []string{"“", "”", "‘", "’"}
	}
	var quotes []string
	i := 0
	for i < len(v) {
		for i < len(v) && (v[i] == ' ' || v[i] == '\t' || v[i] == '\n' || v[i] == '\r') {
			i++
		}
		if i >= len(v) {
			break
		}
		if v[i] == '"' || v[i] == '\'' {
			quoteChar := v[i]
			i++
			var sb strings.Builder
			for i < len(v) {
				if v[i] == '\\' && i+1 < len(v) {
					sb.WriteByte(v[i])
					i++
					sb.WriteByte(v[i])
					i++
					continue
				}
				if v[i] == quoteChar {
					break
				}
				sb.WriteByte(v[i])
				i++
			}
			str := css.DecodeEscapes(sb.String())
			quotes = append(quotes, str)
			if i < len(v) && v[i] == quoteChar {
				i++
			}
		} else {
			i++
		}
	}
	if len(quotes)%2 != 0 {
		quotes = quotes[:len(quotes)-1]
	}
	if len(quotes) == 0 {
		return []string{}
	}
	return quotes
}

const MarginAuto float32 = -1

type marginGroup struct {
	Top, Right, Bottom, Left       float32
	TopAuto, RightAuto, BottomAuto bool
	LeftAuto                       bool
}

type paddingGroup struct {
	Top, Right, Bottom, Left float32
}

type insetGroup struct {
	Top, Right, Bottom, Left float32
	HasTop, HasRight         bool
	HasBottom, HasLeft       bool
}

func readMarginGroup(cs *ComputedStyle) marginGroup {
	return marginGroup{
		Top: cs.MarginTop, Right: cs.MarginRight, Bottom: cs.MarginBottom, Left: cs.MarginLeft,
		TopAuto: cs.MarginTopAuto, RightAuto: cs.MarginRightAuto,
		BottomAuto: cs.MarginBottomAuto, LeftAuto: cs.MarginLeftAuto,
	}
}

func (cs *ComputedStyle) writeMarginGroup(g marginGroup) {
	cs.MarginTop, cs.MarginRight, cs.MarginBottom, cs.MarginLeft = g.Top, g.Right, g.Bottom, g.Left
	cs.MarginTopAuto, cs.MarginRightAuto = g.TopAuto, g.RightAuto
	cs.MarginBottomAuto, cs.MarginLeftAuto = g.BottomAuto, g.LeftAuto
}

func readPaddingGroup(cs *ComputedStyle) paddingGroup {
	return paddingGroup{cs.PaddingTop, cs.PaddingRight, cs.PaddingBottom, cs.PaddingLeft}
}

func (cs *ComputedStyle) writePaddingGroup(g paddingGroup) {
	cs.PaddingTop, cs.PaddingRight, cs.PaddingBottom, cs.PaddingLeft = g.Top, g.Right, g.Bottom, g.Left
}

func readInsetGroup(cs *ComputedStyle) insetGroup {
	return insetGroup{cs.Top, cs.Right, cs.Bottom, cs.Left, cs.HasTop, cs.HasRight, cs.HasBottom, cs.HasLeft}
}

func (cs *ComputedStyle) writeInsetGroup(g insetGroup) {
	cs.Top, cs.Right, cs.Bottom, cs.Left = g.Top, g.Right, g.Bottom, g.Left
	cs.HasTop, cs.HasRight, cs.HasBottom, cs.HasLeft = g.HasTop, g.HasRight, g.HasBottom, g.HasLeft
}

func valueIsAuto(v css.Value) bool {
	return v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "")
}

func strIsAuto(s string) bool {
	return valueIsAuto(css.ParseValue(s))
}

func logicalPair(v string, auto, fontSize float32, rootFontSize ...float32) (float32, float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return auto, auto
	}
	a := resolveLengthEm(css.ParseValue(parts[0]), auto, fontSize, rootFontSize...)
	if len(parts) < 2 {
		return a, a
	}
	return a, resolveLengthEm(css.ParseValue(parts[1]), auto, fontSize, rootFontSize...)
}

func splitTopLevelSpace(v string) []string {
	return splitTopLevelSpaceBuf(v, nil)
}

func splitTopLevelSpaceBuf(v string, out []string) []string {
	depth, start := 0, -1
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r', '\f':
			if depth == 0 {
				if start >= 0 {
					out = append(out, v[start:i])
					start = -1
				}
				continue
			}
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, v[start:])
	}
	return out
}

func againstOwnFont(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"margin-block", "margin-block-start", "margin-block-end",
		"margin-inline", "margin-inline-start", "margin-inline-end",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"padding-block", "padding-block-start", "padding-block-end",
		"padding-inline", "padding-inline-start", "padding-inline-end",
		"top", "right", "bottom", "left",
		"inset", "inset-block", "inset-block-start", "inset-block-end",
		"inset-inline", "inset-inline-start", "inset-inline-end":
		return true
	}
	return false
}

type deferredLengthExpr struct {
	fn, str    string
	em, rem    float32
	hasPercent bool
}

type DeferredLength struct {
	expr *deferredLengthExpr
	Set  bool
}

func deferPercentFunc(v css.Value, fontSize float32, rootFontSize ...float32) (DeferredLength, bool) {
	if v.Type == css.ValueFunc && v.FuncHasPercent() {
		rem := float32(16)
		if len(rootFontSize) > 0 && rootFontSize[0] > 0 {
			rem = rootFontSize[0]
		}
		return DeferredLength{
			expr: &deferredLengthExpr{fn: v.Func, str: v.Str, em: fontSize, rem: rem, hasPercent: true},
			Set:  true,
		}, true
	}
	return DeferredLength{}, false
}

func (d DeferredLength) Equal(other DeferredLength) bool {
	if d.Set != other.Set {
		return false
	}
	if d.expr == other.expr {
		return true
	}
	if d.expr == nil || other.expr == nil {
		return false
	}
	return *d.expr == *other.expr
}

func (d DeferredLength) FuncHasPercent() bool {
	return d.Set && d.expr != nil && d.expr.hasPercent
}

func (d DeferredLength) Resolve(base, vw, vh float32) (float32, bool) {
	if !d.Set || d.expr == nil {
		return 0, false
	}
	return css.EvalFuncWithBaseAndRem(d.expr.fn, d.expr.str, d.expr.em, d.expr.rem, vw, vh, base)
}

func resolveMaxLength(v css.Value, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValueKeyword && v.Str == "none" {
		return -1
	}
	return resolveLengthEm(v, -1, fontSize, rootFontSize...)
}

func resolveLength(v css.Value, auto float32) float32 {
	if v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "") {
		return auto
	}
	return clampStyleGeometry(v.ToLength())
}

func clampStyleGeometry(v float32) float32 {
	const maxStyleGeometry = 1 << 19
	if v > maxStyleGeometry {
		return maxStyleGeometry
	}
	if v < -maxStyleGeometry {
		return -maxStyleGeometry
	}
	return v
}

func insetCalcString(parsed css.Value, value string) string {
	if parsed.Type == css.ValueFunc && parsed.FuncHasPercent() {
		return strings.TrimSpace(value)
	}
	return ""
}

func resolveMarginLengthEm(v css.Value, auto, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValuePercentage {
		return -10000 - float32(v.Num)
	}
	return resolveLengthEm(v, auto, fontSize, rootFontSize...)
}

func logicalMarginPair(v string, auto, fontSize float32, rootFontSize ...float32) (float32, float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return auto, auto
	}
	a := resolveMarginLengthEm(css.ParseValue(parts[0]), auto, fontSize, rootFontSize...)
	if len(parts) < 2 {
		return a, a
	}
	return a, resolveMarginLengthEm(css.ParseValue(parts[1]), auto, fontSize, rootFontSize...)
}

func resolveLengthEm(v css.Value, auto, fontSize float32, rootFontSize ...float32) float32 {
	if v.Type == css.ValueKeyword && (v.Str == "auto" || v.Str == "") {
		return auto
	}
	rem := float32(16)
	if len(rootFontSize) > 0 && rootFontSize[0] > 0 {
		rem = rootFontSize[0]
	}
	return clampStyleGeometry(v.ToLengthWithEmAndRem(fontSize, rem))
}

func lengthSpecified(v css.Value) bool {
	switch v.Type {
	case css.ValueLength, css.ValuePercentage, css.ValueFunc:
		return true
	case css.ValueNumber:
		return v.Num == 0
	}
	return false
}

func resolveLineHeightUnits(expr string, lineHeight float32) (string, bool) {
	if lineHeight <= 0 || !strings.Contains(expr, "lh") {
		return expr, false
	}
	var b strings.Builder
	found := false
	for i := 0; i < len(expr); {
		start := i
		for i < len(expr) && (expr[i] >= '0' && expr[i] <= '9' || expr[i] == '.') {
			i++
		}
		if i > start && i+1 < len(expr) && expr[i] == 'l' && expr[i+1] == 'h' {
			next := byte(0)
			if i+2 < len(expr) {
				next = expr[i+2]
			}
			if next == 0 || !(next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z') {
				if n, err := strconv.ParseFloat(expr[start:i], 32); err == nil {
					b.WriteString(strconv.FormatFloat(n*float64(lineHeight), 'f', -1, 32))
					b.WriteString("px")
					found = true
					i += 2
					continue
				}
			}
		}
		if i == start {
			i++
		}
		b.WriteString(expr[start:i])
	}
	if !found {
		return expr, false
	}
	return b.String(), true
}

func resolveFontSize(v css.Value, parent, root float32) float32 {
	switch v.Type {
	case css.ValueKeyword:
		switch v.Str {
		case "xx-small":
			return 9
		case "x-small":
			return 10
		case "small":
			return 13
		case "medium":
			return 16
		case "large":
			return 18
		case "x-large":
			return 24
		case "xx-large":
			return 32
		case "xxx-large":
			return 48
		case "smaller":
			return parent / 1.2
		case "larger":
			return parent * 1.2
		}
	case css.ValuePercentage:
		return parent * float32(v.Num) / 100
	case css.ValueLength:
		if v.Unit == "rem" {
			if root <= 0 {
				root = 16
			}
			return float32(v.Num) * root
		}
		if v.Unit == "em" || v.Unit == "ex" {
			return parent * float32(v.Num)
		}
		return v.ToLength()
	case css.ValueFunc:
		if v.FuncHasPercent() {
			if f, ok := css.EvalFuncWithBase(v.Func, v.Str, parent, 0, 0, parent); ok {
				return f
			}
			return parent
		}
		if f := v.ToLengthWithEm(parent); f >= -1e6 {
			return f
		}
		return parent
	}
	return float32(v.Num)
}

func lineHeightRatio(v css.Value) float32 {
	switch v.Type {
	case css.ValueNumber:
		if v.Num <= 0 {
			return 0
		}
		return float32(v.Num)
	case css.ValuePercentage:
		if v.Num <= 0 {
			return 0
		}
		return float32(v.Num) / 100
	}
	return 0
}

func lineHeightEm(v css.Value) float32 {
	if v.Type == css.ValueLength && v.Unit == "em" && v.Num > 0 {
		return float32(v.Num)
	}
	return 0
}

func resolveLineHeight(v css.Value, fontSize float32) float32 {
	switch v.Type {
	case css.ValueNumber:
		return fontSize * float32(v.Num)
	case css.ValuePercentage:
		return fontSize * float32(v.Num) / 100
	case css.ValueLength:
		return v.ToLengthWithEm(fontSize)
	case css.ValueKeyword:
		if v.Str == "normal" {
			return -1
		}
	}
	return fontSize * 1.2
}

func applyDisplay(cs *ComputedStyle, value string) {
	cs.FlowRoot = value == "flow-root"
	d, ok := parseDisplay(value)
	if !ok {
		return
	}
	cs.Display = d
	if cs.FlowRoot {
		cs.Display = DisplayBlock
	}
}

func parseDisplay(v string) (Display, bool) {
	switch v {
	case "none":
		return DisplayNone, true
	case "block":
		return DisplayBlock, true
	case "inline":
		return DisplayInline, true
	case "inline-block":
		return DisplayInlineBlock, true
	case "flex", "-webkit-flex":
		return DisplayFlex, true
	case "inline-flex", "-webkit-inline-flex":
		return DisplayInlineFlex, true
	case "grid":
		return DisplayGrid, true
	case "inline-grid":
		return DisplayInlineGrid, true
	case "contents":
		return DisplayContents, true
	case "list-item", "block list-item":
		return DisplayListItem, true
	case "inline list-item":
		return DisplayInlineListItem, true
	case "table":
		return DisplayTable, true
	case "inline-table":
		return DisplayInlineTable, true
	case "table-row":
		return DisplayTableRow, true
	case "table-cell":
		return DisplayTableCell, true
	case "table-row-group":
		return DisplayTableRowGroup, true
	case "table-header-group":
		return DisplayTableHeaderGroup, true
	case "table-footer-group":
		return DisplayTableFooterGroup, true
	case "table-column":
		return DisplayTableColumn, true
	case "table-column-group":
		return DisplayTableColumnGroup, true
	case "table-caption":
		return DisplayTableCaption, true
	case "flow-root":
		return DisplayBlock, true
	}
	return DisplayInline, false
}

func parsePosition(v string) Position {
	switch v {
	case "relative":
		return PositionRelative
	case "absolute":
		return PositionAbsolute
	case "fixed":
		return PositionFixed
	case "sticky":
		return PositionSticky
	}
	return PositionStatic
}

func parseFloatProp(v string) Float {
	switch v {
	case "left":
		return FloatLeft
	case "right":
		return FloatRight
	}
	return FloatNone
}

func parseClear(v string) Clear {
	switch v {
	case "left":
		return ClearLeft
	case "right":
		return ClearRight
	case "both":
		return ClearBoth
	}
	return ClearNone
}

func parseOverflowProp(v string) Overflow {
	switch v {
	case "hidden":
		return OverflowHidden
	case "scroll":
		return OverflowScroll
	case "auto":
		return OverflowAuto
	case "clip":
		return OverflowClip
	}
	return OverflowVisible
}

func parseTextAlign(v, dir string) TextAlign {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "left":
		return TextAlignLeft
	case "right":
		return TextAlignRight
	case "center":
		return TextAlignCenter
	case "justify":
		return TextAlignJustify
	case "start":
		return TextAlignStart
	case "end":
		if dir == "rtl" {
			return TextAlignLeft
		}
		return TextAlignRight
	}
	return TextAlignStart
}

func parseWhiteSpace(v string) WhiteSpace {
	switch v {
	case "nowrap":
		return WhiteSpaceNowrap
	case "pre":
		return WhiteSpacePre
	case "pre-wrap":
		return WhiteSpacePrewrite
	case "pre-line":
		return WhiteSpacePreline
	}
	return WhiteSpaceNormal
}

func relativeFontWeight(current FontWeight, bolder bool) FontWeight {
	w := float32(current)
	if bolder {
		switch {
		case w < 350:
			return 400
		case w < 550:
			return 700
		case w < 900:
			return 900
		default:
			return current
		}
	}
	switch {
	case w <= 100:
		return current
	case w < 550:
		return 100
	case w < 750:
		return 400
	default:
		return 700
	}
}

func parseFontWeight(v string) FontWeight {
	switch v {
	case "bold":
		return WeightBold
	case "bolder":
		return WeightBold
	case "lighter":
		return 100
	case "normal":
		return WeightNormal
	}
	if parsed := css.ParseValue(v); parsed.Type == css.ValueNumber {
		return FontWeight(parsed.Num)
	}
	return WeightNormal
}

func parseFontStyle(v string) FontStyle {
	switch v {
	case "italic":
		return FontStyleItalic
	case "oblique":
		return FontStyleOblique
	}
	return FontStyleNormal
}

var fontFamilies = map[string]frame.FontFamily{
	"serif":                  frame.FontTimes,
	"times":                  frame.FontTimes,
	"times new roman":        frame.FontTimes,
	"liberation serif":       frame.FontTimes,
	"sans-serif":             frame.FontArial,
	"arial":                  frame.FontArial,
	"helvetica":              frame.FontHelvetica,
	"helvetica neue":         frame.FontHelvetica,
	"liberation sans":        frame.FontArial,
	"dejavu sans":            frame.FontArial,
	"system-ui":              frame.FontArial,
	"-apple-system":          frame.FontArial,
	"ui-serif":               frame.FontGeorgia,
	"ui-sans-serif":          frame.FontArial,
	"ui-monospace":           frame.FontCourier,
	"ui-rounded":             frame.FontGeorgia,
	"applesystemuiserif":     frame.FontGeorgia,
	"applesystemuisansserif": frame.FontArial,
	"applesystemuimonospace": frame.FontCourier,
	"applesystemuirounded":   frame.FontGeorgia,
	"segoe ui":               frame.FontArial,
	"monospace":              frame.FontCourier,
	"courier":                frame.FontCourier,
	"courier new":            frame.FontCourier,
	"menlo":                  frame.FontCourier,
	"consolas":               frame.FontCourier,
	"georgia":                frame.FontGeorgia,
	"cursive":                frame.FontGeorgia,
	"fantasy":                frame.FontGeorgia,
	"verdana":                frame.FontVerdana,
	"tahoma":                 frame.FontVerdana,
	"go":                     frame.FontGo,
	"go regular":             frame.FontGo,
}

type RuneRange struct {
	Lo rune
	Hi rune
}

func ParseUnicodeRange(value string) []RuneRange {
	var ranges []RuneRange
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if len(part) < 3 || (part[0] != 'U' && part[0] != 'u') || part[1] != '+' {
			continue
		}
		body := part[2:]
		if dash := strings.IndexByte(body, '-'); dash >= 0 {
			lo, errLo := strconv.ParseInt(strings.TrimSpace(body[:dash]), 16, 32)
			hi, errHi := strconv.ParseInt(strings.TrimSpace(body[dash+1:]), 16, 32)
			if errLo != nil || errHi != nil || hi < lo {
				continue
			}
			ranges = append(ranges, RuneRange{Lo: rune(lo), Hi: rune(hi)})
			continue
		}
		wildcards := 0
		for wildcards < len(body) && body[len(body)-1-wildcards] == '?' {
			wildcards++
		}
		digits := body[:len(body)-wildcards]
		if digits == "" {
			continue
		}
		base, err := strconv.ParseInt(digits, 16, 32)
		if err != nil {
			continue
		}
		span := int64(1)
		for i := 0; i < wildcards; i++ {
			span *= 16
		}
		ranges = append(ranges, RuneRange{Lo: rune(base * span), Hi: rune(base*span + span - 1)})
	}
	return ranges
}

func (r RuneRange) Contains(ch rune) bool {
	return ch >= r.Lo && ch <= r.Hi
}

type FontSizeAdjustMetrics struct {
	ExHeight  float32
	CapHeight float32
	ChWidth   float32
	IcWidth   float32
	IcHeight  float32
}

type MathScriptScales struct {
	Script       float32
	ScriptScript float32
}

type CustomFonts struct {
	mu         sync.RWMutex
	families   map[string]uint16
	variants   map[CustomFontKey]uint16
	ranges     map[uint16][]RuneRange
	sizeAdjust map[uint16]FontSizeAdjustMetrics
	descriptor map[uint16]float32
	mathScales map[uint16]MathScriptScales
	entries    []customFontEntry
}

func (f *CustomFonts) SetMathScriptScales(idx uint16, scales MathScriptScales) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mathScales == nil {
		f.mathScales = map[uint16]MathScriptScales{}
	}
	f.mathScales[idx] = scales
}

func (f *CustomFonts) MathScriptScalesFor(idx uint16) (MathScriptScales, bool) {
	if f == nil || idx == 0 {
		return MathScriptScales{}, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	scales, ok := f.mathScales[idx]
	return scales, ok
}

func (f *CustomFonts) SetSizeAdjustMetrics(idx uint16, m FontSizeAdjustMetrics) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sizeAdjust == nil {
		f.sizeAdjust = map[uint16]FontSizeAdjustMetrics{}
	}
	f.sizeAdjust[idx] = m
}

func (f *CustomFonts) SetDescriptorSizeAdjust(idx uint16, scale float32) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.descriptor == nil {
		f.descriptor = map[uint16]float32{}
	}
	f.descriptor[idx] = scale
}

func (f *CustomFonts) DescriptorSizeAdjustFor(idx uint16) (float32, bool) {
	if f == nil || idx == 0 {
		return 0, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	v, ok := f.descriptor[idx]
	return v, ok
}

func (f *CustomFonts) SizeAdjustMetricsFor(idx uint16) (FontSizeAdjustMetrics, bool) {
	if f == nil || idx == 0 {
		return FontSizeAdjustMetrics{}, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	m, ok := f.sizeAdjust[idx]
	return m, ok
}

type customFontEntry struct {
	family    string
	idx       uint16
	lo        float32
	hi        float32
	italic    bool
	styleKind FontStyle
	angleLo   float32
	angleHi   float32
	stretchLo float32
	stretchHi float32
}

func ParseStretchPercent(s string) float32 {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "normal":
		return 100
	case "ultra-condensed":
		return 50
	case "extra-condensed":
		return 62.5
	case "condensed":
		return 75
	case "semi-condensed":
		return 87.5
	case "semi-expanded":
		return 112.5
	case "expanded":
		return 125
	case "extra-expanded":
		return 150
	case "ultra-expanded":
		return 200
	}
	v = strings.TrimSuffix(v, "%")
	n, err := strconv.ParseFloat(v, 32)
	if err != nil || n < 0 {
		return 100
	}
	return float32(n)
}

func ParseStretchRange(s string) (float32, float32) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(fields) == 0 {
		return 100, 100
	}
	lo := ParseStretchPercent(fields[0])
	hi := lo
	if len(fields) >= 2 {
		hi = ParseStretchPercent(fields[1])
	}
	if hi < lo {
		lo, hi = hi, lo
	}
	return lo, hi
}

func (f *CustomFonts) Register(family string, idx uint16, bold, italic, light bool) {
	weight := float32(400)
	if bold {
		weight = 700
	} else if light {
		weight = 300
	}
	f.RegisterWeighted(family, idx, weight, weight, italic)
	if f == nil {
		return
	}
	name := strings.ToLower(family)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.families == nil {
		f.families = map[string]uint16{}
	}
	if f.variants == nil {
		f.variants = map[CustomFontKey]uint16{}
	}
	f.families[name] = idx
	f.variants[CustomFontKey{Family: name, Bold: bold, Italic: italic, Light: light}] = idx
}

func (f *CustomFonts) RegisterWeighted(family string, idx uint16, lo, hi float32, italic bool) {
	kind := FontStyleNormal
	if italic {
		kind = FontStyleItalic
	}
	f.RegisterStyled(family, idx, lo, hi, kind, 0, 0, 100, 100)
}

func (f *CustomFonts) RegisterStyled(family string, idx uint16, lo, hi float32, styleKind FontStyle, angleLo, angleHi, stretchLo, stretchHi float32) {
	if f == nil {
		return
	}
	name := strings.ToLower(strings.TrimSpace(family))
	if name == "" || idx == 0 {
		return
	}
	if hi < lo {
		hi = lo
	}
	if stretchHi < stretchLo {
		stretchHi = stretchLo
	}
	if stretchLo <= 0 {
		stretchLo = 100
		stretchHi = 100
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.families == nil {
		f.families = map[string]uint16{}
	}
	f.families[name] = idx
	f.entries = append(f.entries, customFontEntry{family: name, idx: idx, lo: lo, hi: hi, italic: styleKind != FontStyleNormal, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi})
}

func (f *CustomFonts) SetUnicodeRange(idx uint16, ranges []RuneRange) {
	if f == nil || idx == 0 || len(ranges) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ranges == nil {
		f.ranges = map[uint16][]RuneRange{}
	}
	f.ranges[idx] = append([]RuneRange(nil), ranges...)
}

func (f *CustomFonts) UnicodeRangeFor(idx uint16) []RuneRange {
	if f == nil || idx == 0 {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ranges[idx]
}

func (f *CustomFonts) Families() []string {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]string, 0, len(f.families))
	for name := range f.families {
		out = append(out, name)
	}
	return out
}

func (f *CustomFonts) has(name string) bool {
	if f == nil {
		return false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	_, ok := f.families[name]
	return ok
}

func (f *CustomFonts) index(family string, weight FontWeight, style FontStyle, stretch float32) uint16 {
	if f == nil || family == "" {
		return 0
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	var matched []customFontEntry
	for _, e := range f.entries {
		if e.family == family {
			matched = append(matched, e)
		}
	}
	if len(matched) == 0 {
		if idx, ok := f.variants[CustomFontKey{Family: family}]; ok {
			return idx
		}
		return 0
	}
	if stretch <= 0 {
		stretch = 100
	}
	w := float32(weight)
	if w <= 0 {
		w = 400
	}
	best := matched[0]
	for _, e := range matched[1:] {
		if customFontEntryLess(e, best, w, style, stretch) {
			best = e
		}
	}
	return best.idx
}

func customFontEntryLess(a, b customFontEntry, w float32, style FontStyle, stretch float32) bool {
	if c := customStretchCompare(a, b, stretch); c != 0 {
		return c < 0
	}
	if c := customStyleCompare(a, b, style); c != 0 {
		return c < 0
	}
	ka := customFontMatchKey(a, w)
	kb := customFontMatchKey(b, w)
	if customFontKeyLess(ka, kb) {
		return true
	}
	if customFontKeyLess(kb, ka) {
		return false
	}
	return false
}

func customStretchCompare(a, b customFontEntry, s float32) int {
	ka := customStretchKey(a, s)
	kb := customStretchKey(b, s)
	if ka.category != kb.category {
		if ka.category < kb.category {
			return -1
		}
		return 1
	}
	if ka.rep < kb.rep {
		return -1
	}
	if ka.rep > kb.rep {
		return 1
	}
	return 0
}

func customStretchKey(e customFontEntry, s float32) customFontMatchRank {
	lo, hi := e.stretchLo, e.stretchHi
	if lo <= 0 {
		lo, hi = 100, 100
	}
	rep := s
	if s < lo {
		rep = lo
	} else if s > hi {
		rep = hi
	}
	if rep == s {
		return customFontMatchRank{category: -1, rep: rep, exact: true}
	}
	if s >= 100 {
		if rep > s {
			return customFontMatchRank{category: 0, rep: rep}
		}
		return customFontMatchRank{category: 1, rep: -rep}
	}
	if rep < s {
		return customFontMatchRank{category: 0, rep: -rep}
	}
	return customFontMatchRank{category: 1, rep: rep}
}

func customStyleCategory(e customFontEntry, desired FontStyle) int {
	switch desired {
	case FontStyleItalic:
		switch e.styleKind {
		case FontStyleItalic:
			return 0
		case FontStyleOblique:
			if e.angleHi < 0 {
				return 3
			}
			return 1
		default:
			return 2
		}
	case FontStyleOblique:
		switch e.styleKind {
		case FontStyleOblique:
			return 0
		case FontStyleItalic:
			return 1
		default:
			return 2
		}
	default:
		switch e.styleKind {
		case FontStyleNormal:
			return 0
		case FontStyleOblique:
			return 1
		default:
			return 2
		}
	}
}

func customStyleCompare(a, b customFontEntry, desired FontStyle) int {
	ca := customStyleCategory(a, desired)
	cb := customStyleCategory(b, desired)
	if ca < cb {
		return -1
	}
	if ca > cb {
		return 1
	}
	return 0
}

type customFontMatchRank struct {
	category int
	rep      float32
	exact    bool
}

func customFontMatchKey(e customFontEntry, w float32) customFontMatchRank {
	rep := w
	if w < e.lo {
		rep = e.lo
	} else if w > e.hi {
		rep = e.hi
	}
	if rep == w {
		return customFontMatchRank{category: -1, rep: rep, exact: true}
	}
	switch {
	case w < 400:
		if rep < w {
			return customFontMatchRank{category: 0, rep: -rep}
		}
		return customFontMatchRank{category: 1, rep: rep}
	case w <= 500:
		if rep >= w && rep <= 500 {
			return customFontMatchRank{category: 0, rep: rep}
		}
		if rep < w {
			return customFontMatchRank{category: 1, rep: -rep}
		}
		return customFontMatchRank{category: 2, rep: rep}
	default:
		if rep > w {
			return customFontMatchRank{category: 0, rep: rep}
		}
		return customFontMatchRank{category: 1, rep: -rep}
	}
}

func customFontKeyLess(a, b customFontMatchRank) bool {
	if a.exact != b.exact {
		return a.exact
	}
	if a.category != b.category {
		return a.category < b.category
	}
	return a.rep < b.rep
}

type CustomFontKey struct {
	Family string
	Bold   bool
	Italic bool
	Light  bool
}

func parseFontFamily(v string, fonts *CustomFonts) (frame.FontFamily, string) {
	fallback := ""
	for _, part := range strings.Split(v, ",") {
		trimmed := strings.TrimSpace(part)
		quoted := len(trimmed) >= 2 && (trimmed[0] == '"' || trimmed[0] == '\'')
		name := normalizeFontName(part)
		if quoted {
			if fonts.has(name) {
				return frame.FontGo, name
			}
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
		} else if isGenericFontFamily(name) {
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
			return frame.FontTimes, ""
		} else {
			if fonts.has(name) {
				return frame.FontGo, name
			}
			if fam, ok := fontFamilies[name]; ok {
				return fam, ""
			}
		}
		if fallback == "" && name != "" {
			fallback = name
		}
	}
	return frame.FontTimes, fallback
}

func isGenericFontFamily(name string) bool {
	switch name {
	case "serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui", "math",
		"ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded":
		return true
	}
	return strings.HasPrefix(name, "generic(")
}

func normalizeFontName(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.Trim(v, "\"'")
	v = strings.TrimSpace(v)
	for strings.Contains(v, "  ") {
		v = strings.ReplaceAll(v, "  ", " ")
	}
	return v
}

func parseTextDecorationLine(v string) (TextDecoration, bool) {
	parts := strings.Fields(strings.ToLower(v))
	if len(parts) == 0 {
		return TextDecorationNone, false
	}
	if len(parts) == 1 && parts[0] == "none" {
		return TextDecorationNone, true
	}
	var line TextDecoration
	for _, part := range parts {
		var bit TextDecoration
		switch part {
		case "underline":
			bit = TextDecorationUnderline
		case "overline":
			bit = TextDecorationOverline
		case "line-through":
			bit = TextDecorationLineThrough
		default:
			return TextDecorationNone, false
		}
		if line&bit != 0 {
			return TextDecorationNone, false
		}
		line |= bit
	}
	return line, true
}

func parseTextDecorationStyle(v string) (TextDecorationStyle, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "solid":
		return TextDecorationStyleSolid, true
	case "double":
		return TextDecorationStyleDouble, true
	case "dotted":
		return TextDecorationStyleDotted, true
	case "dashed":
		return TextDecorationStyleDashed, true
	case "wavy":
		return TextDecorationStyleWavy, true
	default:
		return TextDecorationStyleSolid, false
	}
}

func parseTextDecorationThickness(v string, parsed css.Value, fontSize, rootFontSize float32) (float32, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "auto", "from-font":
		return 0, true
	}
	if !lengthSpecified(parsed) && parsed.Type != css.ValueFunc {
		return 0, false
	}
	thickness := resolveLengthEm(parsed, 0, fontSize, rootFontSize)
	if thickness < 0 || math.IsNaN(float64(thickness)) || math.IsInf(float64(thickness), 0) {
		return 0, false
	}
	return thickness, true
}

func parseTextDecoration(v, scheme string, fontSize, rootFontSize float32) (TextDecoration, TextDecorationStyle, css.Color, float32, bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
	}
	line := TextDecorationNone
	decoStyle := TextDecorationStyleSolid
	colour := css.Color{}
	thickness := float32(0)
	seenStyle, seenColour, seenThickness := false, false, false
	components := 0
	for _, part := range parts {
		lower := strings.ToLower(part)
		if lower == "none" {
			if len(parts) != 1 {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			line = TextDecorationNone
			components++
			continue
		}
		if bit, ok := textDecorationLineBit(lower); ok {
			if line&bit != 0 {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			line |= bit
			components++
			continue
		}
		if candidate, ok := parseTextDecorationStyle(part); ok {
			if seenStyle {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			decoStyle = candidate
			seenStyle = true
			components++
			continue
		}
		if lower == "auto" {
			if seenColour {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			colour = css.Color{}
			seenColour = true
			components++
			continue
		}
		if c, ok := css.ParseColorWithScheme(part, scheme); ok {
			if seenColour {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			colour = c
			seenColour = true
			components++
			continue
		}
		parsed := css.ParseValue(part)
		if candidate, ok := parseTextDecorationThickness(part, parsed, fontSize, rootFontSize); ok {
			if seenThickness {
				return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
			}
			thickness = candidate
			seenThickness = true
			components++
			continue
		}
		return TextDecorationNone, TextDecorationStyleSolid, css.Color{}, 0, false
	}
	return line, decoStyle, colour, thickness, components > 0
}

func textDecorationLineBit(v string) (TextDecoration, bool) {
	switch v {
	case "underline":
		return TextDecorationUnderline, true
	case "overline":
		return TextDecorationOverline, true
	case "line-through":
		return TextDecorationLineThrough, true
	default:
		return TextDecorationNone, false
	}
}

func splitListTokens(value string) []string {
	var out []string
	var quote rune
	depth, start := 0, -1
	runes := []rune(value)
	for i, r := range runes {
		if quote != 0 {
			if r == quote && (i == 0 || runes[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			if start < 0 {
				start = i
			}
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n':
			if depth == 0 {
				if start >= 0 {
					out = append(out, string(runes[start:i]))
					start = -1
				}
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out = append(out, string(runes[start:]))
	}
	return out
}

func ValidListStyleShorthand(value string) bool {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return false
	}
	typeSet, positionSet, imageSet := false, false, false
	position := "outside"
	tokens := splitListTokens(raw)
	hasType, hasImage := false, false
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if lower == "inside" || lower == "outside" || lower == "none" {
			continue
		}
		if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
			strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
			strings.HasPrefix(lower, "conic-gradient(") {
			hasImage = true
			continue
		}
		hasType = true
	}
	noneIsImage := hasType && !hasImage
	for _, token := range tokens {
		lower := strings.ToLower(token)
		switch lower {
		case "inside", "outside":
			if positionSet {
				if lower == position && !typeSet {
					typeSet = true
					continue
				}
				return false
			}
			position, positionSet = lower, true
		case "none":
			if noneIsImage && !imageSet {
				imageSet = true
			} else if !typeSet {
				typeSet = true
			} else if !imageSet {
				imageSet = true
			} else {
				return false
			}
		default:
			if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
				strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") ||
				strings.HasPrefix(lower, "conic-gradient(") {
				if imageSet {
					return false
				}
				imageSet = true
				continue
			}
			if typeSet || !ValidListStyleType(token) {
				return false
			}
			typeSet = true
		}
	}
	return true
}

func ValidListStyleType(value string) bool {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return false
	}
	if strings.EqualFold(raw, "none") {
		return true
	}
	fields := splitListTokens(raw)
	if len(fields) != 1 {
		return false
	}
	field := fields[0]
	if isQuotedCSSString(field) || isCSSIdentToken(field) {
		return true
	}
	lower := strings.ToLower(field)
	if !strings.HasPrefix(lower, "symbols(") || !strings.HasSuffix(field, ")") {
		return false
	}
	inner := strings.TrimSpace(field[len("symbols(") : len(field)-1])
	parts := splitListTokens(inner)
	if len(parts) == 0 {
		return false
	}
	system := "symbolic"
	start := 0
	switch strings.ToLower(parts[0]) {
	case "cyclic", "numeric", "alphabetic", "symbolic", "fixed":
		system = strings.ToLower(parts[0])
		start = 1
	}
	count := 0
	for _, part := range parts[start:] {
		if isQuotedCSSString(part) {
			count++
			continue
		}
		return false
	}
	if system == "alphabetic" || system == "numeric" {
		return count >= 2
	}
	return count >= 1
}

func isQuotedCSSString(value string) bool {
	if len(value) < 2 {
		return false
	}
	return value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\''
}

func isCSSIdentToken(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if r == '(' || r == ')' || r == '"' || r == '\'' || unicode.IsSpace(r) {
			return false
		}
		if i == 0 && (r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func CanonicalListStyleType(value string) string {
	raw := strings.TrimSpace(value)
	lower := strings.ToLower(raw)
	switch lower {
	case "none", "disc", "circle", "square", "decimal", "decimal-leading-zero",
		"upper-roman", "lower-roman", "upper-alpha", "lower-alpha", "upper-latin", "lower-latin",
		"georgian", "armenian", "upper-armenian", "lower-armenian", "inherit", "initial", "unset", "revert", "revert-layer":
		return lower
	}
	if strings.HasPrefix(lower, "symbols(") && strings.HasSuffix(raw, ")") {
		inner := strings.TrimSpace(raw[len("symbols(") : len(raw)-1])
		if strings.HasPrefix(strings.ToLower(inner), "symbolic ") {
			inner = strings.TrimSpace(inner[len("symbolic "):])
		}
		return "symbols(" + inner + ")"
	}
	return raw
}

func ParseListStyleType(v string) ListStyleType {
	return parseListStyleType(v)
}

func parseListStyleType(v string) ListStyleType {
	switch v {
	case "none":
		return ListStyleNone
	case "disc":
		return ListStyleDisc
	case "circle":
		return ListStyleCircle
	case "square":
		return ListStyleSquare
	case "decimal":
		return ListStyleDecimal
	case "decimal-leading-zero":
		return ListStyleDecimalLeadingZero
	case "upper-roman":
		return ListStyleUpperRoman
	case "lower-roman":
		return ListStyleLowerRoman
	case "upper-alpha", "upper-latin":
		return ListStyleUpperAlpha
	case "lower-alpha", "lower-latin":
		return ListStyleLowerAlpha
	case "georgian":
		return ListStyleGeorgian
	case "armenian", "upper-armenian", "lower-armenian":
		return ListStyleArmenian
	}
	return ListStyleDisc
}

func parseFlexDirection(v string) FlexDirection {
	switch v {
	case "row-reverse":
		return FlexRowReverse
	case "column":
		return FlexColumn
	case "column-reverse":
		return FlexColumnReverse
	}
	return FlexRow
}

func parseFlexWrap(v string) FlexWrap {
	s := strings.ToLower(strings.TrimSpace(v))
	parts := strings.Fields(s)
	wrap := -1
	balance := false
	for _, p := range parts {
		switch p {
		case "nowrap":
			if wrap >= 0 || balance || len(parts) != 1 {
				return FlexNowrap
			}
			wrap = int(FlexNowrap)
		case "wrap":
			if wrap >= 0 {
				return FlexNowrap
			}
			wrap = int(FlexWrapValue)
		case "wrap-reverse":
			if wrap >= 0 {
				return FlexNowrap
			}
			wrap = int(FlexWrapReverse)
		case "balance":
			if balance {
				return FlexNowrap
			}
			balance = true
		default:
			return FlexNowrap
		}
	}
	if balance {
		if wrap == int(FlexWrapReverse) {
			return FlexWrapReverseBalance
		}
		if wrap < 0 || wrap == int(FlexWrapValue) {
			return FlexWrapBalance
		}
	}
	if wrap >= 0 {
		return FlexWrap(wrap)
	}
	return FlexNowrap
}

func parseFlexFlow(cs *ComputedStyle, v string) {
	wrap := -1
	balance := false
	dirSet := false
	for _, part := range splitTopLevelSpace(v) {
		switch lower := strings.ToLower(strings.TrimSpace(part)); lower {
		case "row", "row-reverse", "column", "column-reverse":
			cs.FlexDirection = parseFlexDirection(lower)
			dirSet = true
		case "nowrap":
			if wrap >= 0 || balance {
				return
			}
			wrap = int(FlexNowrap)
		case "wrap":
			if wrap >= 0 {
				return
			}
			wrap = int(FlexWrapValue)
		case "wrap-reverse":
			if wrap >= 0 {
				return
			}
			wrap = int(FlexWrapReverse)
		case "balance":
			if balance {
				return
			}
			balance = true
		}
	}
	if balance {
		if wrap == int(FlexWrapReverse) {
			cs.FlexWrap = FlexWrapReverseBalance
		} else {
			cs.FlexWrap = FlexWrapBalance
		}
		_ = dirSet
		return
	}
	if wrap >= 0 {
		cs.FlexWrap = FlexWrap(wrap)
	}
	_ = dirSet
}

func parseColorValue(v string) css.Color {
	return parseColorValueWithScheme(v, "")
}

func parseColorValueWithScheme(v, scheme string) css.Color {
	c, _ := css.ParseColorWithScheme(v, scheme)
	return c
}

func isCurrentColor(v string) bool {
	v = strings.TrimSpace(v)
	const want = "currentcolor"
	if len(v) != len(want) {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != want[i] {
			return false
		}
	}
	return true
}

func resolveCurrentColor(cs *ComputedStyle, matched []*indexedSelector, inline, hints []css.Declaration) {
	var bg bool
	visit := func(prop, value string) {
		if prop != "background-color" || bg {
			return
		}
		bg = true
		if isCurrentColor(value) {
			cs.BackgroundColor = cs.Color
		}
	}
	for i := len(hints) - 1; i >= 0; i-- {
		visit(hints[i].Property, hints[i].Value)
	}
	for i := len(inline) - 1; i >= 0; i-- {
		visit(inline[i].Property, inline[i].Value)
	}
	for i := len(matched) - 1; i >= 0; i-- {
		decls := matched[i].rule.Declarations
		for j := len(decls) - 1; j >= 0; j-- {
			visit(decls[j].Property, decls[j].Value)
		}
	}
	if strings.Contains(strings.ToLower(cs.BackgroundColorRaw), "currentcolor") {
		cur := "rgba(" + strconv.Itoa(int(cs.Color.R)) + "," + strconv.Itoa(int(cs.Color.G)) + "," + strconv.Itoa(int(cs.Color.B)) + "," + strconv.FormatFloat(float64(cs.Color.A)/255.0, 'f', -1, 64) + ")"
		resolved := strings.ReplaceAll(strings.ToLower(cs.BackgroundColorRaw), "currentcolor", cur)
		if c, ok := css.ParseColorWithScheme(resolved, cs.scheme()); ok {
			cs.BackgroundColor = c
		}
	}
}

func parseBackgroundColor(v string) css.Color {
	return parseBackgroundColorWithScheme(v, "")
}

func parseBackgroundColorWithScheme(v, scheme string) css.Color {
	if c, ok := css.ParseColorWithScheme(v, scheme); ok {
		return c
	}
	s := v
	for {
		urlIdx := strings.Index(strings.ToLower(s), "url(")
		if urlIdx < 0 {
			break
		}
		depth := 0
		end := urlIdx
		for end < len(s) {
			if s[end] == '(' {
				depth++
			} else if s[end] == ')' {
				depth--
				if depth == 0 {
					end++
					break
				}
			}
			end++
		}
		s = strings.TrimSpace(s[end:])
	}
	for _, tok := range splitOutsideParens(s) {
		if c, ok := css.ParseColorWithScheme(tok, scheme); ok {
			return c
		}
	}
	return css.Color{}
}

func extractBackgroundURL(v string) string {
	if target := extractImageSetURL(v); target != "" {
		return target
	}
	t, ok := css.ScanURL(v)
	if !ok {
		return ""
	}
	target := css.URLPayload(t)
	if target == "" || target == "none" {
		return ""
	}
	return target
}

func extractImageSetURL(v string) string {
	lower := strings.ToLower(v)
	start := -1
	for _, fn := range []string{"-webkit-image-set(", "image-set("} {
		if idx := strings.Index(lower, fn); idx >= 0 {
			start = idx + len(fn)
			break
		}
	}
	if start < 0 {
		return ""
	}
	depth := 1
	end := start
	for end < len(v) && depth > 0 {
		switch v[end] {
		case '(':
			depth++
		case ')':
			depth--
		}
		end++
	}
	if depth != 0 || end <= start {
		return ""
	}
	body := v[start : end-1]
	for _, cand := range splitTopLevelCommaCSS(body) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if t, ok := css.ScanURL(cand); ok {
			if target := css.URLPayload(t); target != "" && target != "none" {
				return target
			}
		}
		if len(cand) >= 2 && (cand[0] == '"' || cand[0] == '\'') {
			q := cand[0]
			if closeIdx := strings.IndexByte(cand[1:], q); closeIdx >= 0 {
				if target := strings.TrimSpace(cand[1 : 1+closeIdx]); target != "" && target != "none" {
					return target
				}
			}
		}
	}
	return ""
}

func splitTopLevelCommaCSS(s string) []string {
	var parts []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseBackgroundRepeat(v string) (BgRepeat, BgRepeat) {
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return BgRepeatRepeat, BgRepeatRepeat
	}
	one := func(tok string) BgRepeat {
		switch strings.ToLower(tok) {
		case "repeat-x":
			return BgRepeatRepeatX
		case "repeat-y":
			return BgRepeatRepeatY
		case "no-repeat":
			return BgRepeatNoRepeat
		case "round":
			return BgRepeatRound
		case "space":
			return BgRepeatSpace
		default:
			return BgRepeatRepeat
		}
	}
	x := one(fields[0])
	if len(fields) < 2 {
		return x, x
	}
	y := one(fields[1])
	if y == BgRepeatRepeatX {
		y = BgRepeatRepeat
	}
	if y == BgRepeatRepeatY {
		y = BgRepeatNoRepeat
	}
	return x, y
}

func ParseBackgroundBox(v string, allowText bool) BgBox { return parseBackgroundBox(v, allowText) }

func parseBackgroundBlendModes(v string) ([]string, bool) {
	parts := strings.Split(v, ",")
	modes := make([]string, 0, len(parts))
	for _, p := range parts {
		m := strings.ToLower(strings.TrimSpace(p))
		switch m {
		case "normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity":
			modes = append(modes, m)
		default:
			return nil, false
		}
	}
	if len(modes) == 0 {
		return nil, false
	}
	return modes, true
}

func parseBackgroundBox(v string, allowText bool) BgBox {
	fields := strings.Fields(strings.ToLower(v))
	hasText, hasBorderArea := false, false
	for _, f := range fields {
		if f == "text" {
			hasText = true
		}
		if f == "border-area" {
			hasBorderArea = true
		}
	}
	if hasText && hasBorderArea && allowText {
		return BgBoxBorderArea
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "padding-box":
		return BgBoxPadding
	case "content-box":
		return BgBoxContent
	case "border-area":
		return BgBoxBorderArea
	case "text":
		if allowText {
			return BgBoxText
		}
	case "border-box":
		return BgBoxBorder
	}
	if allowText {
		return BgBoxBorder
	}
	return BgBoxPadding
}

func isRepeatTok(t string) bool {
	switch strings.ToLower(t) {
	case "repeat", "repeat-x", "repeat-y", "no-repeat", "round", "space":
		return true
	}
	return false
}

func parseBackgroundShorthandExtras(cs *ComputedStyle, v string) {
	toks := firstBackgroundLayer(tokenizeBackground(v))
	var pos []string
	var boxes []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "/" {
			var size []string
			for j := i + 1; j < len(toks) && toks[j] != "/"; j++ {
				if !isSizeTok(cs, toks[j]) {
					break
				}
				size = append(size, toks[j])
				i = j
			}
			if len(size) > 0 {
				joined := strings.Join(size, " ")
				parseBackgroundSize(cs, joined)
				cs.ensureRare().BackgroundSizeRaw = joined
			}
			continue
		}
		if isRepeatTok(t) {
			if i+1 < len(toks) && isRepeatTok(toks[i+1]) {
				cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(t + " " + toks[i+1])
				i++
			} else {
				cs.BackgroundRepeat, cs.BackgroundRepeatY = parseBackgroundRepeat(t)
			}
			continue
		}
		switch strings.ToLower(t) {
		case "scroll", "fixed", "local":
			cs.BackgroundAttachment = strings.ToLower(t)
		case "border-box", "padding-box", "content-box", "text", "border-area":
			boxes = append(boxes, strings.ToLower(t))
		default:
			if isPositionTok(cs, t) {
				pos = append(pos, t)
			}
		}
	}
	if len(pos) > 0 {
		joined := strings.Join(pos, " ")
		parseBackgroundPosition(cs, joined)
		cs.ensureRare().BackgroundPositionRaw = joined
	}
	switch len(boxes) {
	case 1:
		b := boxes[0]
		if b == "text" || b == "border-area" {
			cs.BackgroundOrigin = BgBoxBorder
			cs.BackgroundClip = parseBackgroundBox(b, true)
			cs.ensureRare().BackgroundOriginRaw = "border-box"
			cs.ensureRare().BackgroundClipRaw = b
		} else {
			box := parseBackgroundBox(b, false)
			cs.BackgroundOrigin = box
			cs.BackgroundClip = box
			cs.ensureRare().BackgroundOriginRaw = b
			cs.ensureRare().BackgroundClipRaw = b
		}
	case 2:
		b0, b1 := boxes[0], boxes[1]
		clipOnly0 := b0 == "text" || b0 == "border-area"
		clipOnly1 := b1 == "text" || b1 == "border-area"
		switch {
		case clipOnly0 && clipOnly1:
			sorted := []string{b0, b1}
			if sorted[0] > sorted[1] {
				sorted[0], sorted[1] = sorted[1], sorted[0]
			}
			cs.BackgroundOrigin = BgBoxBorder
			cs.BackgroundClip = parseBackgroundBox(sorted[0], true)
			cs.ensureRare().BackgroundOriginRaw = "border-box"
			cs.ensureRare().BackgroundClipRaw = strings.Join(sorted, " ")
		case clipOnly0:
			cs.BackgroundOrigin = parseBackgroundBox(b1, false)
			cs.BackgroundClip = parseBackgroundBox(b0, true)
			cs.ensureRare().BackgroundOriginRaw = b1
			cs.ensureRare().BackgroundClipRaw = b0
		case clipOnly1:
			cs.BackgroundOrigin = parseBackgroundBox(b0, false)
			cs.BackgroundClip = parseBackgroundBox(b1, true)
			cs.ensureRare().BackgroundOriginRaw = b0
			cs.ensureRare().BackgroundClipRaw = b1
		default:
			cs.BackgroundOrigin = parseBackgroundBox(b0, false)
			cs.BackgroundClip = parseBackgroundBox(b1, true)
			cs.ensureRare().BackgroundOriginRaw = b0
			cs.ensureRare().BackgroundClipRaw = b1
		}
	}
}

func tokenizeBackground(v string) []string {
	var (
		toks  []string
		cur   strings.Builder
		depth int
	)
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '(':
			depth++
			cur.WriteByte(c)
		case c == ')':
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
		case depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			flush()
		case depth == 0 && c == '/':
			flush()
			toks = append(toks, "/")
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return toks
}

func firstBackgroundLayer(toks []string) []string {
	for i, t := range toks {
		depth := 0
		for j := 0; j < len(t); j++ {
			switch t[j] {
			case '(':
				depth++
			case ')':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 {
					head := strings.TrimSpace(t[:j])
					out := make([]string, 0, i+1)
					out = append(out, toks[:i]...)
					if head != "" {
						out = append(out, head)
					}
					return out
				}
			}
		}
	}
	return toks
}

func isPositionTok(cs *ComputedStyle, t string) bool {
	switch strings.ToLower(t) {
	case "top", "bottom", "left", "right", "center":
		return true
	}
	_, _, ok := parseBgLen(cs, t)
	return ok
}

func isSizeTok(cs *ComputedStyle, t string) bool {
	switch strings.ToLower(t) {
	case "auto", "contain", "cover":
		return true
	}
	_, _, ok := parseBgLen(cs, t)
	return ok
}

func parseBackgroundSize(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	switch strings.ToLower(parts[0]) {
	case "auto":
		if len(parts) > 1 && strings.ToLower(parts[1]) != "auto" {
			if h, hPct, okH := parseBgLen(cs, parts[1]); okH {
				cs.BackgroundSize = BgSizeLength
				cs.BgSizeW, cs.BgSizeWPct = -1, false
				cs.BgSizeH, cs.BgSizeHPct = h, hPct
				return
			}
		}
		cs.BackgroundSize = BgSizeAuto
		return
	case "contain":
		cs.BackgroundSize = BgSizeContain
		return
	case "cover":
		cs.BackgroundSize = BgSizeCover
		return
	}
	w, wPct, okW := parseBgLen(cs, parts[0])
	if !okW {
		cs.BackgroundSize = BgSizeAuto
		return
	}
	cs.BackgroundSize = BgSizeLength
	cs.BgSizeW, cs.BgSizeWPct = w, wPct
	cs.BgSizeH = -1
	if len(parts) > 1 && strings.ToLower(parts[1]) != "auto" {
		if h, hPct, okH := parseBgLen(cs, parts[1]); okH {
			cs.BgSizeH, cs.BgSizeHPct = h, hPct
		}
	}
}

func parseBackgroundPosition(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	setX := func(tok string) {
		setPosX(cs, tok)
	}
	setY := func(tok string) {
		setPosY(cs, tok)
	}
	if len(parts) == 1 {
		lower := strings.ToLower(parts[0])
		switch lower {
		case "top", "bottom":
			setY(parts[0])
		default:
			setX(parts[0])
			cs.BackgroundPosYMode = BgPosCenter
		}
		return
	}
	if len(parts) >= 3 {
		if parsePositionRun(cs, parts) {
			return
		}
	}
	if isVerticalKeyword(parts[0]) {
		setY(parts[0])
		setX(parts[1])
	} else {
		setX(parts[0])
		setY(parts[1])
	}
}

func setPosX(cs *ComputedStyle, tok string) {
	switch strings.ToLower(tok) {
	case "left":
		cs.BackgroundPosXMode = BgPosStart
	case "center":
		cs.BackgroundPosXMode = BgPosCenter
	case "right":
		cs.BackgroundPosXMode = BgPosEnd
	default:
		if v, pct, ok := parseBgLen(cs, tok); ok {
			cs.BackgroundPosXMode = BgPosLength
			cs.BackgroundPosX, cs.BgPosXPct = v, pct
		}
	}
}

func setPosY(cs *ComputedStyle, tok string) {
	switch strings.ToLower(tok) {
	case "top":
		cs.BackgroundPosYMode = BgPosStart
	case "center":
		cs.BackgroundPosYMode = BgPosCenter
	case "bottom":
		cs.BackgroundPosYMode = BgPosEnd
	default:
		if v, pct, ok := parseBgLen(cs, tok); ok {
			cs.BackgroundPosYMode = BgPosLength
			cs.BackgroundPosY, cs.BgPosYPct = v, pct
		}
	}
}

func parsePositionRun(cs *ComputedStyle, parts []string) bool {
	type run struct {
		key, off string
		isX      bool
	}
	isOff := func(s string) bool {
		_, _, ok := parseBgLen(cs, s)
		return ok
	}
	var runs []run
	i := 0
	for i < len(parts) && len(runs) < 2 {
		k := parts[i]
		lk := strings.ToLower(k)
		var isX bool
		switch lk {
		case "left", "right":
			isX = true
		case "top", "bottom":
			isX = false
		case "center":
			isX = len(runs) == 0
		default:
			return false
		}
		r := run{key: k, isX: isX}
		if i+1 < len(parts) && isOff(parts[i+1]) {
			if lk == "center" {
				return false
			}
			r.off = parts[i+1]
			i++
		}
		runs = append(runs, r)
		i++
	}
	if i != len(parts) || len(runs) != 2 || runs[0].isX == runs[1].isX {
		return false
	}
	apply := func(r run) {
		lk := strings.ToLower(r.key)
		var start string
		if r.isX {
			start = "left"
		} else {
			start = "top"
		}
		if r.off == "" {
			if r.isX {
				setPosX(cs, r.key)
			} else {
				setPosY(cs, r.key)
			}
			return
		}
		v, isPct, ok := parseBgLen(cs, r.off)
		if !ok {
			if r.isX {
				setPosX(cs, r.key)
			} else {
				setPosY(cs, r.key)
			}
			return
		}
		if r.isX {
			cs.BackgroundPosX, cs.BgPosXPct = v, isPct
			if lk == start {
				cs.BackgroundPosXMode = BgPosStartOffset
			} else {
				cs.BackgroundPosXMode = BgPosEndOffset
			}
		} else {
			cs.BackgroundPosY, cs.BgPosYPct = v, isPct
			if lk == start {
				cs.BackgroundPosYMode = BgPosStartOffset
			} else {
				cs.BackgroundPosYMode = BgPosEndOffset
			}
		}
	}
	apply(runs[0])
	apply(runs[1])
	return true
}

func isVerticalKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case "top", "bottom":
		return true
	}
	return false
}

func parseBgLen(cs *ComputedStyle, tok string) (float32, bool, bool) {
	tok = strings.ToLower(strings.TrimSpace(tok))
	if tok == "0" {
		return 0, false, true
	}
	if strings.HasSuffix(tok, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-1]), 32)
		if err != nil {
			return 0, false, false
		}
		return float32(f) / 100, true, true
	}
	if strings.HasSuffix(tok, "px") {
		f, err := strconv.ParseFloat(strings.TrimSpace(tok[:len(tok)-2]), 32)
		if err != nil {
			return 0, false, false
		}
		return float32(f), false, true
	}
	if v := css.ParseValue(tok); v.Type == css.ValueFunc && v.Str != "" && !strings.Contains(v.Str, "%") {
		return resolveLengthEm(v, 0, cs.FontSize), false, true
	}
	if v := css.ParseValue(tok); v.Type == css.ValueLength {
		return resolveLengthEm(v, 0, cs.FontSize), false, true
	}
	return 0, false, false
}

func parseMarginShorthand(v string, fontSize float32, rootFontSize ...float32) (top, right, bottom, left float32, topAuto, rightAuto, bottomAuto, leftAuto bool) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		auto := strIsAuto(parts[0])
		val := resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		return val, val, val, val, auto, auto, auto, auto
	case 2:
		tb := resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		rl := resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		tbAuto := strIsAuto(parts[0])
		rlAuto := strIsAuto(parts[1])
		return tb, rl, tb, rl, tbAuto, rlAuto, tbAuto, rlAuto
	case 3:
		top = resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		rl := resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		bottom = resolveMarginLengthEm(css.ParseValue(parts[2]), MarginAuto, fontSize, rootFontSize...)
		rlAuto := strIsAuto(parts[1])
		return top, rl, bottom, rl, strIsAuto(parts[0]), rlAuto, strIsAuto(parts[2]), rlAuto
	case 4:
		top = resolveMarginLengthEm(css.ParseValue(parts[0]), MarginAuto, fontSize, rootFontSize...)
		right = resolveMarginLengthEm(css.ParseValue(parts[1]), MarginAuto, fontSize, rootFontSize...)
		bottom = resolveMarginLengthEm(css.ParseValue(parts[2]), MarginAuto, fontSize, rootFontSize...)
		left = resolveMarginLengthEm(css.ParseValue(parts[3]), MarginAuto, fontSize, rootFontSize...)
		return top, right, bottom, left, strIsAuto(parts[0]), strIsAuto(parts[1]), strIsAuto(parts[2]), strIsAuto(parts[3])
	}
	return
}

func parsePaddingShorthand(v string, fontSize float32, rootFontSize ...float32) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		return val, val, val, val
	case 2:
		tb := resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		rl := resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		return tb, rl, tb, rl
	case 3:
		top = resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		rl := resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		bottom = resolveLengthEm(css.ParseValue(parts[2]), 0, fontSize, rootFontSize...)
		return top, rl, bottom, rl
	case 4:
		top = resolveLengthEm(css.ParseValue(parts[0]), 0, fontSize, rootFontSize...)
		right = resolveLengthEm(css.ParseValue(parts[1]), 0, fontSize, rootFontSize...)
		bottom = resolveLengthEm(css.ParseValue(parts[2]), 0, fontSize, rootFontSize...)
		left = resolveLengthEm(css.ParseValue(parts[3]), 0, fontSize, rootFontSize...)
		return
	}
	return
}

func borderWidthLength(v css.Value, fontSize float32) float32 {
	if v.Type == css.ValueKeyword {
		switch v.Str {
		case "thin":
			return 1
		case "medium":
			return 3
		case "thick":
			return 5
		}
	}
	return resolveLengthEm(v, 0, fontSize)
}

func parseBorderWidthShorthand(value string, fontSize float32) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := borderWidthLength(css.ParseValue(parts[0]), fontSize)
		return val, val, val, val
	case 2:
		tb := borderWidthLength(css.ParseValue(parts[0]), fontSize)
		rl := borderWidthLength(css.ParseValue(parts[1]), fontSize)
		return tb, rl, tb, rl
	case 3:
		top = borderWidthLength(css.ParseValue(parts[0]), fontSize)
		rl := borderWidthLength(css.ParseValue(parts[1]), fontSize)
		bottom = borderWidthLength(css.ParseValue(parts[2]), fontSize)
		return top, rl, bottom, rl
	case 4:
		top = borderWidthLength(css.ParseValue(parts[0]), fontSize)
		right = borderWidthLength(css.ParseValue(parts[1]), fontSize)
		bottom = borderWidthLength(css.ParseValue(parts[2]), fontSize)
		left = borderWidthLength(css.ParseValue(parts[3]), fontSize)
		return
	}
	return
}

func parseBoxShorthand(v string) (top, right, bottom, left float32) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		val := resolveLength(css.ParseValue(parts[0]), 0)
		return val, val, val, val
	case 2:
		tb := resolveLength(css.ParseValue(parts[0]), 0)
		rl := resolveLength(css.ParseValue(parts[1]), 0)
		return tb, rl, tb, rl
	case 3:
		top = resolveLength(css.ParseValue(parts[0]), 0)
		rl := resolveLength(css.ParseValue(parts[1]), 0)
		bottom = resolveLength(css.ParseValue(parts[2]), 0)
		return top, rl, bottom, rl
	case 4:
		top = resolveLength(css.ParseValue(parts[0]), 0)
		right = resolveLength(css.ParseValue(parts[1]), 0)
		bottom = resolveLength(css.ParseValue(parts[2]), 0)
		left = resolveLength(css.ParseValue(parts[3]), 0)
		return
	}
	return
}

func parseBorderShorthand(v string) (width float32, style string, color css.Color) {
	widthSpecified := false
	for _, p := range splitColorTokens(v) {
		lower := strings.ToLower(p)
		if isBorderStyle(lower) {
			style = lower
		} else if c, ok := css.ParseColor(lower); ok {
			color = c
		} else {
			switch lower {
			case "thin":
				width = 1
				widthSpecified = true
				continue
			case "medium":
				width = 3
				widthSpecified = true
				continue
			case "thick":
				width = 5
				widthSpecified = true
				continue
			}
			parsed := css.ParseValue(p)
			if parsed.Type == css.ValueNumber || parsed.Type == css.ValueLength || parsed.Type == css.ValueFunc {
				width = resolveLength(parsed, 0)
				widthSpecified = true
			}
		}
	}
	if !widthSpecified && style != "" && style != "none" && style != "hidden" {
		width = 3
	}
	return
}

func isBorderStyle(v string) bool {
	switch v {
	case "none", "hidden", "dotted", "dashed", "solid",
		"double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func parseBorderStyles(v string) (top, right, bottom, left string) {
	parts := strings.Fields(v)
	switch len(parts) {
	case 1:
		return parts[0], parts[0], parts[0], parts[0]
	case 2:
		return parts[0], parts[1], parts[0], parts[1]
	case 3:
		return parts[0], parts[1], parts[2], parts[1]
	case 4:
		return parts[0], parts[1], parts[2], parts[3]
	}
	return
}

func splitColorTokens(v string) []string {
	var tokens []string
	depth := 0
	start := -1
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
			if start < 0 {
				start = i
			}
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t':
			if depth == 0 {
				if start >= 0 {
					tokens = append(tokens, strings.TrimSpace(v[start:i]))
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		tokens = append(tokens, strings.TrimSpace(v[start:]))
	}
	return tokens
}

func CanonicalBorderColorList(value string) (string, bool) {
	tokens := splitColorTokens(value)
	if len(tokens) == 0 || len(tokens) > 4 {
		return "", false
	}
	for i, token := range tokens {
		switch strings.ToLower(token) {
		case "currentcolor":
			tokens[i] = "currentcolor"
			continue
		case "transparent":
			continue
		}
		if _, ok := css.ParseColor(token); !ok {
			return "", false
		}
	}
	return strings.Join(tokens, " "), true
}

func parseBorderColors(v string) [4]css.Color {
	return parseBorderColorsWithScheme(v, "")
}

func parseBorderColorsWithScheme(v, scheme string) [4]css.Color {
	parts := splitColorTokens(v)
	var colors [4]css.Color
	switch len(parts) {
	case 1:
		c, _ := css.ParseColorWithScheme(parts[0], scheme)
		return [4]css.Color{c, c, c, c}
	case 2:
		t, _ := css.ParseColorWithScheme(parts[0], scheme)
		r, _ := css.ParseColorWithScheme(parts[1], scheme)
		return [4]css.Color{t, r, t, r}
	case 3:
		colors[0], _ = css.ParseColorWithScheme(parts[0], scheme)
		colors[1], _ = css.ParseColorWithScheme(parts[1], scheme)
		colors[2], _ = css.ParseColorWithScheme(parts[2], scheme)
		colors[3] = colors[1]
	case 4:
		colors[0], _ = css.ParseColorWithScheme(parts[0], scheme)
		colors[1], _ = css.ParseColorWithScheme(parts[1], scheme)
		colors[2], _ = css.ParseColorWithScheme(parts[2], scheme)
		colors[3], _ = css.ParseColorWithScheme(parts[3], scheme)
	}
	return colors
}

type fontGroup struct {
	Size      float32
	Family    frame.FontFamily
	Custom    string
	Weight    FontWeight
	Style     FontStyle
	Line      float32
	LineRatio float32
	LineEm    float32
}

func readFontGroup(cs *ComputedStyle) fontGroup {
	return fontGroup{Size: cs.FontSize, Family: cs.FontFamily, Custom: cs.CustomFamily,
		Weight: cs.FontWeight, Style: cs.FontStyle, Line: cs.LineHeight,
		LineRatio: cs.LineHeightRatio, LineEm: cs.LineHeightEm}
}

func (cs *ComputedStyle) writeFontGroup(g fontGroup) {
	cs.FontSize, cs.FontFamily, cs.CustomFamily = g.Size, g.Family, g.Custom
	cs.FontWeight, cs.FontStyle = g.Weight, g.Style
	cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = g.Line, g.LineRatio, g.LineEm
}

func fontGroupInitial() fontGroup {
	d := DefaultStyle()
	return readFontGroup(&d)
}

func cssWideKeywordValue(v css.Value) (string, bool) {
	switch v.Type {
	case css.ValueInherit:
		return "inherit", true
	case css.ValueInitial:
		return "initial", true
	case css.ValueUnset:
		return "unset", true
	case css.ValueKeyword:
		switch strings.ToLower(strings.TrimSpace(v.Str)) {
		case "revert":
			return "revert", true
		case "revert-layer":
			return "revert-layer", true
		}
	}
	return "", false
}

func hasMixedCSSWideKeyword(v css.Value) bool {
	if v.Type != css.ValueList {
		return false
	}
	for _, part := range v.Parts {
		if _, ok := cssWideKeywordValue(part); ok {
			return true
		}
	}
	return false
}

func isBareCSSWideKeyword(tok string) bool {
	switch strings.ToLower(tok) {
	case "inherit", "initial", "unset":
		return true
	}
	return false
}

func cssWideKeyword(parts []string) (string, bool) {
	if len(parts) != 1 || !isBareCSSWideKeyword(parts[0]) {
		return "", false
	}
	return strings.ToLower(parts[0]), true
}

func cssWideKeywordAheadOfTheSize(parts []string, sizeIdx int) bool {
	for _, p := range parts[:sizeIdx] {
		if isBareCSSWideKeyword(p) {
			return true
		}
	}
	return false
}

func parseFontShorthand(cs *ComputedStyle, v string, parentFontSize, rootFontSize float32, fonts *CustomFonts) (uint8, bool) {
	rawParts := strings.Fields(v)
	if kw, wide := cssWideKeyword(rawParts); wide {
		if kw == "initial" {
			cs.writeFontGroup(fontGroupInitial())
			resetFontLonghands(cs)
			return firstLineFontShorthandMask, true
		}
		cs.writeFontGroup(cs.inheritedFont)
		return 0, true
	}
	canonical, ok := css.FontShorthandValue(v)
	if !ok {
		return 0, false
	}
	switch strings.ToLower(canonical) {
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar":
		cs.FontStyle = FontStyleNormal
		cs.FontStyleRaw = "normal"
		cs.FontWeight = WeightNormal
		rare := cs.ensureRare()
		rare.FontStretch = "normal"
		rare.FontWidth = "normal"
		cs.FontStretchSpecified = false
		cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
		resetFontLonghands(cs)
		cs.FontSize = 13
		cs.FontFamily, cs.CustomFamily = parseFontFamily("sans-serif", fonts)
		cs.FontFamilyRaw = "sans-serif"
		cs.fontFallbacks = "sans-serif"
		cs.fontFallbacksReady = true
		return firstLineFontShorthandMask, true
	}
	parts := css.SplitFontTokens(canonical)
	sizeIdx := -1
	for i, p := range parts {
		if isFontShorthandSize(p) {
			sizeIdx = i
			break
		}
	}
	if sizeIdx < 0 {
		return 0, false
	}
	cs.FontStyle = FontStyleNormal
	cs.FontStyleRaw = "normal"
	parentWeight := cs.FontWeight
	cs.FontWeight = WeightNormal
	rare := cs.ensureRare()
	rare.FontStretch = "normal"
	rare.FontWidth = "normal"
	cs.FontStretchSpecified = false
	cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
	resetFontLonghands(cs)
	for i := 0; i < sizeIdx; i++ {
		p := parts[i]
		switch strings.ToLower(p) {
		case "italic", "oblique":
			raw := p
			if strings.EqualFold(p, "oblique") && i+1 < sizeIdx {
				if _, ok := css.FontStyleValue("oblique "+parts[i+1], false, false); ok {
					i++
					raw += " " + parts[i]
				}
			}
			if canonical, ok := css.FontStyleValue(raw, false, false); ok {
				cs.FontStyleRaw = canonical
				if strings.HasPrefix(canonical, "oblique") {
					cs.FontStyle = FontStyleOblique
				} else if canonical == "italic" {
					cs.FontStyle = FontStyleItalic
				}
			}
		case "small-caps":
			rare.FontVariant = "small-caps"
		case "bold":
			cs.FontWeight = WeightBold
		case "bolder":
			cs.FontWeight = relativeFontWeight(parentWeight, true)
		case "lighter":
			cs.FontWeight = relativeFontWeight(parentWeight, false)
		default:
			if canonical, ok := css.FontWeightValue(p, false, false); ok {
				if strings.HasPrefix(canonical, "calc(") {
					if v, ok := css.EvalCalc(canonical, 16, 0, 0); ok {
						if v < 1 {
							v = 1
						}
						if v > 1000 {
							v = 1000
						}
						cs.FontWeight = FontWeight(v)
					}
				} else {
					cs.FontWeight = parseFontWeight(canonical)
				}
			} else if stretch, ok := css.FontStretchValue(p, false, false); ok {
				rare.FontStretch = stretch
				rare.FontWidth = stretch
				cs.FontStretchSpecified = true
			}
		}
	}
	sizeTok, line := parts[sizeIdx], ""
	if j := strings.Index(sizeTok, "/"); j >= 0 {
		sizeTok, line = sizeTok[:j], sizeTok[j+1:]
	}
	if line == "" && sizeIdx+2 < len(parts) && parts[sizeIdx+1] == "/" {
		line = parts[sizeIdx+2]
		sizeIdx += 2
	}
	sizeValue := css.ParseValue(sizeTok)
	if !acceptedFirstLineFontSize(sizeValue) {
		return 0, false
	}
	cs.FontSize = clampFontSize(resolveFontSize(sizeValue, parentFontSize, rootFontSize))
	if line != "" {
		parsed := css.ParseValue(line)
		if !acceptedFirstLineLineHeight(parsed) {
			return 0, false
		}
		lh := resolveLineHeight(parsed, cs.FontSize)
		if lh <= 0 {
			lh = -2
		}
		cs.LineHeight = lh
		cs.LineHeightRatio = lineHeightRatio(parsed)
		cs.LineHeightEm = lineHeightEm(parsed)
	} else {
		cs.LineHeight, cs.LineHeightRatio, cs.LineHeightEm = -1, 0, 0
	}
	fam := strings.TrimSpace(strings.Join(parts[sizeIdx+1:], " "))
	if fam == "" {
		return 0, false
	}
	cs.FontFamily, cs.CustomFamily = parseFontFamily(fam, fonts)
	cs.FontFamilyRaw = fam
	cs.fontFallbacks = fontSlotFallbacks(fam)
	cs.fontFallbacksReady = true
	return firstLineFontShorthandMask, true
}

func resetFontLonghands(cs *ComputedStyle) {
	rare := cs.ensureRare()
	rare.FontVariant = ""
	rare.FontVariantCaps = ""
	rare.FontVariantLigatures = ""
	rare.FontVariantEastAsian = ""
	rare.FontVariantAlternates = ""
	rare.FontVariantPosition = ""
	rare.FontVariantEmoji = ""
	rare.FontFeatureSettings = ""
	rare.FontVariationSettings = ""
	rare.FontKerning = ""
	rare.FontOpticalSizing = ""
	rare.FontSizeAdjust = ""
	rare.FontLanguageOverride = ""
	cs.FontVariantNumeric = ""
}

func isFontShorthandSize(tok string) bool {
	if j := strings.Index(tok, "/"); j >= 0 {
		tok = tok[:j]
	}
	return css.IsFontSizeValue(tok)
}

func parseBorderRadius(cs *ComputedStyle, v string) {
	horizontal, vertical := v, ""
	if i := strings.Index(v, "/"); i >= 0 {
		horizontal, vertical = v[:i], v[i+1:]
	}
	hs, hp := radiusGroup(cs, horizontal)
	vs, vp := hs, hp
	if strings.TrimSpace(vertical) != "" {
		vs, vp = radiusGroup(cs, vertical)
	}
	for c := 0; c < 4; c++ {
		cs.BorderRadius[c][0] = hs[c]
		cs.BorderRadius[c][1] = vs[c]
		cs.BorderRadiusPct[c][0] = hp[c]
		cs.BorderRadiusPct[c][1] = vp[c]
	}
}

func radiusGroup(cs *ComputedStyle, v string) ([4]float32, [4]bool) {
	vals := make([]float32, 0, 4)
	pcts := make([]bool, 0, 4)
	for _, p := range splitTopLevelSpace(v) {
		parsed := css.ParseValue(p)
		vals = append(vals, resolveLengthEm(parsed, 0, cs.FontSize))
		pcts = append(pcts, parsed.Type == css.ValuePercentage)
	}
	var out [4]float32
	var outp [4]bool
	if len(vals) == 0 {
		return out, outp
	}
	at := func(i int) float32 {
		if i >= len(vals) {
			i = len(vals) - 1
		}
		return vals[i]
	}
	atp := func(i int) bool {
		if i >= len(pcts) {
			i = len(pcts) - 1
		}
		return pcts[i]
	}
	switch len(vals) {
	case 1:
		out = [4]float32{vals[0], vals[0], vals[0], vals[0]}
		outp = [4]bool{pcts[0], pcts[0], pcts[0], pcts[0]}
	case 2:
		out = [4]float32{vals[0], vals[1], vals[0], vals[1]}
		outp = [4]bool{pcts[0], pcts[1], pcts[0], pcts[1]}
	case 3:
		out = [4]float32{vals[0], vals[1], vals[2], vals[1]}
		outp = [4]bool{pcts[0], pcts[1], pcts[2], pcts[1]}
	default:
		out = [4]float32{at(0), at(1), at(2), at(3)}
		outp = [4]bool{atp(0), atp(1), atp(2), atp(3)}
	}
	return out, outp
}

func parseCornerRadius(cs *ComputedStyle, corner *[2]float32, pct *[2]bool, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	if len(parts) == 0 {
		return
	}
	first := css.ParseValue(parts[0])
	corner[0] = resolveLengthEm(first, 0, cs.FontSize)
	corner[1] = corner[0]
	pct[0] = first.Type == css.ValuePercentage
	pct[1] = pct[0]
	if len(parts) > 1 {
		second := css.ParseValue(parts[1])
		corner[1] = resolveLengthEm(second, 0, cs.FontSize)
		pct[1] = second.Type == css.ValuePercentage
	}
}

const maxFlexFactor = float32(1e9)

func clampFloat32(v float64, lo, hi float32) float32 {
	if math.IsNaN(v) || math.IsInf(v, 1) {
		return hi
	}
	if math.IsInf(v, -1) {
		return lo
	}
	f := float32(v)
	if f < lo {
		return lo
	}
	if f > hi {
		return hi
	}
	return f
}

func flexFactor(v string) (float32, bool) {
	if p := css.ParseValue(v); p.Type == css.ValueNumber {
		if p.Num < 0 {
			return 0, false
		}
		return clampFloat32(p.Num, 0, maxFlexFactor), true
	}
	raw := strings.TrimSpace(v)
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "calc(") || !strings.HasSuffix(lower, ")") {
		return 0, false
	}
	if strings.Contains(lower, "sign(") {
		if computedHasLengthUnitOutsideSign(raw) {
			return 0, false
		}
		inner := lower[len("calc(") : len(lower)-1]
		if f, ok := css.EvalCalc(inner, 16, 1440, 900); ok {
			return clampFloat32(float64(f), 0, maxFlexFactor), true
		}
		if f, ok := resolveSignLengthExpression(raw, 16); ok {
			return clampFloat32(float64(f), 0, maxFlexFactor), true
		}
		return 0, false
	}
	inner := lower[len("calc(") : len(lower)-1]
	for _, r := range inner {
		if (r >= 'a' && r <= 'z') || r == '%' {
			return 0, false
		}
	}
	f, ok := css.EvalCalc(inner, 16, 1440, 900)
	if !ok {
		return 0, false
	}
	return clampFloat32(float64(f), 0, maxFlexFactor), true
}

func ParseFlexLineCount(value string) (int, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		if n < 1 {
			return 0, false
		}
		return n, true
	}
	parsed := css.ParseValue(trimmed)
	if parsed.Type != css.ValueFunc {
		return 0, false
	}
	lower := strings.ToLower(parsed.Func)
	if lower != "calc" && lower != "round" && lower != "min" && lower != "max" && lower != "clamp" {
		return 0, false
	}
	v, ok := css.EvalFunc(parsed.Func, parsed.Str, 16, 1440, 900)
	if !ok {
		return 0, false
	}
	if math.IsNaN(float64(v)) {
		return 1, true
	}
	if math.IsInf(float64(v), 1) {
		return 1 << 30, true
	}
	if math.IsInf(float64(v), -1) {
		return 1, true
	}
	n := int(math.Floor(float64(v) + 0.5))
	if n < 1 {
		return 1, true
	}
	return n, true
}

func parseFlexShorthand(cs *ComputedStyle, v string) {
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(v, partsBuf[:0])
	switch len(parts) {
	case 1:
		if parts[0] == "none" {
			cs.FlexGrow = 0
			cs.FlexShrink = 0
			cs.FlexBasis = -1
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "auto"
		} else if parts[0] == "auto" {
			cs.FlexGrow = 1
			cs.FlexShrink = 1
			cs.FlexBasis = -1
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "auto"
		} else if f, ok := flexFactor(parts[0]); ok {
			cs.FlexGrow = f
			cs.FlexShrink = 1
			cs.FlexBasis = 0
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "0%"
		} else {
			cs.FlexGrow = 1
			cs.FlexShrink = 1
			cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[0])
			cs.FlexBasis = resolveLength(css.ParseValue(parts[0]), -1)
			cs.FlexBasisRaw = strings.TrimSpace(parts[0])
		}
	case 2:
		if first, ok := flexFactor(parts[0]); ok {
			cs.FlexGrow = first
		}
		if second := css.ParseValue(parts[1]); second.Type == css.ValueNumber {
			cs.FlexShrink = clampFloat32(second.Num, 0, maxFlexFactor)
			cs.FlexBasis = 0
			cs.FlexBasisIntrinsic = IntrinsicSizeNone
			cs.FlexBasisRaw = "0%"
		} else {
			cs.FlexShrink = 1
			cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[1])
			cs.FlexBasis = resolveLength(second, -1)
			cs.FlexBasisRaw = strings.TrimSpace(parts[1])
		}
	case 3:
		basis := css.ParseValue(parts[2])
		if basis.Type == css.ValueNumber && basis.Num != 0 {
			return
		}
		first, firstOK := flexFactor(parts[0])
		second, secondOK := flexFactor(parts[1])
		if firstOK {
			cs.FlexGrow = first
		}
		if secondOK {
			cs.FlexShrink = second
		}
		cs.FlexBasisIntrinsic = parseIntrinsicSizeKeyword(parts[2])
		if basis.Type != css.ValueList {
			cs.FlexBasis = resolveLength(basis, -1)
		}
		cs.FlexBasisRaw = strings.TrimSpace(parts[2])
	}
}

func parseGridTemplateShorthand(cs *ComputedStyle, v string) {
	rows, cols := strings.TrimSpace(v), ""
	if i := strings.Index(v, "/"); i >= 0 {
		rows = strings.TrimSpace(v[:i])
		cols = strings.TrimSpace(v[i+1:])
	}
	cs.GridTemplateAreas = ""
	if strings.Contains(rows, "\"") {
		var areas, sizes []string
		for i := 0; i < len(rows); {
			if rows[i] != '"' {
				j := i
				for j < len(rows) && rows[j] != '"' {
					j++
				}
				sizes = append(sizes, strings.Fields(rows[i:j])...)
				i = j
				continue
			}
			j := strings.IndexByte(rows[i+1:], '"')
			if j < 0 {
				break
			}
			areas = append(areas, rows[i:i+j+2])
			i += j + 2
		}
		cs.GridTemplateAreas = strings.Join(areas, " ")
		rows = strings.Join(sizes, " ")
	}
	if rows == "none" {
		rows = ""
	}
	if cols == "none" {
		cols = ""
	}
	cs.GridTemplateRows = rows
	cs.GridTemplateColumns = cols
}

func parseGridAreaShorthand(cs *ComputedStyle, value string) {
	cs.GridArea = strings.TrimSpace(value)
	parts := strings.Split(cs.GridArea, "/")
	if len(parts) != 2 && len(parts) != 4 {
		return
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	var rowStart, rowEnd, colStart, colEnd string
	if len(parts) == 2 {
		rowStart, colStart = parts[0], parts[1]
	} else {
		rowStart, colStart, rowEnd, colEnd = parts[0], parts[1], parts[2], parts[3]
	}
	setGridPlacement := func(target *string, span *int, start, end string) {
		if end == "" || strings.EqualFold(end, "auto") {
			*target = start
		} else {
			*target = buildGridPlacement(start, end)
		}
		*span = parseGridSpan(*target)
	}
	setGridPlacement(&cs.GridRow, &cs.GridRowSpan, rowStart, rowEnd)
	setGridPlacement(&cs.GridColumn, &cs.GridColumnSpan, colStart, colEnd)
}

func parseGridSpan(v string) int {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" || v == "auto" {
		return 1
	}
	if i := strings.Index(v, "/"); i >= 0 {
		left := strings.TrimSpace(v[:i])
		right := strings.TrimSpace(v[i+1:])
		if strings.HasPrefix(left, "span") {
			if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(left, "span"))); n > 0 {
				return n
			}
		}
		if strings.HasPrefix(right, "span") {
			if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(right, "span"))); n > 0 {
				return n
			}
		}
		a, b := gridSpanNum(left), gridSpanNum(right)
		if a > 0 && b > a {
			return b - a
		}
		return 1
	}
	if strings.HasPrefix(v, "span") {
		if n := gridSpanNum(strings.TrimSpace(strings.TrimPrefix(v, "span"))); n > 0 {
			return n
		}
		return 1
	}
	return 1
}

func buildGridPlacement(start, end string) string {
	start = strings.TrimSpace(start)
	end = strings.TrimSpace(end)
	if start == "" && end == "" {
		return ""
	}
	if start != "" && end != "" {
		return start + " / " + end
	}
	if start != "" {
		return start
	}
	return "auto / " + end
}

func extractGridStart(combined string) string {
	combined = strings.TrimSpace(combined)
	if i := strings.Index(combined, "/"); i >= 0 {
		return strings.TrimSpace(combined[:i])
	}
	return combined
}

func extractGridEnd(combined string) string {
	combined = strings.TrimSpace(combined)
	if i := strings.Index(combined, "/"); i >= 0 {
		return strings.TrimSpace(combined[i+1:])
	}
	return ""
}

func gridSpanNum(s string) int {
	p := css.ParseValue(s)
	if p.Type != css.ValueNumber || p.Num <= 0 {
		return 0
	}
	return int(p.Num)
}

func applyTransitionProperty(cs *ComputedStyle, value string) {
	props := css.ParseTransitionProperty(value)
	if len(cs.Transitions) == 0 {
		if len(props) == 0 {
			cs.Transitions = nil
			return
		}
		for _, p := range props {
			cs.Transitions = append(cs.Transitions, css.Transition{
				Property: p,
				Timing:   css.TimingEase,
			})
		}
		return
	}
	for i := range cs.Transitions {
		if i < len(props) {
			cs.Transitions[i].Property = props[i]
		}
	}
}

func applyTransitionDuration(cs *ComputedStyle, value string) {
	durations := css.ParseTransitionDuration(value)
	if len(cs.Transitions) == 0 && len(durations) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(durations) {
			cs.Transitions[i].Duration = durations[i]
		}
	}
}

func applyTransitionTimingFunction(cs *ComputedStyle, value string) {
	funcs := css.ParseTransitionTimingFunction(value)
	if len(cs.Transitions) == 0 && len(funcs) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(funcs) {
			cs.Transitions[i].Timing = funcs[i]
		}
	}
}

func applyTransitionDelay(cs *ComputedStyle, value string) {
	delays := css.ParseTransitionDelay(value)
	if len(cs.Transitions) == 0 && len(delays) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(delays) {
			cs.Transitions[i].Delay = delays[i]
		}
	}
}

func applyTransitionBehavior(cs *ComputedStyle, value string) {
	behaviors := css.ParseTransitionBehavior(value)
	if len(cs.Transitions) == 0 && len(behaviors) > 0 {
		cs.Transitions = append(cs.Transitions, css.Transition{
			Property: "all",
			Timing:   css.TimingEase,
		})
	}
	for i := range cs.Transitions {
		if i < len(behaviors) {
			cs.Transitions[i].AllowDiscrete = behaviors[i]
		}
	}
}

func isAnchorFunc(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return strings.HasPrefix(s, "anchor(") && strings.HasSuffix(s, ")")
}

func isAnchorSizeFunc(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return strings.HasPrefix(s, "anchor-size(") && strings.HasSuffix(s, ")")
}

func extractAnchorArgs(s string) string {
	s = strings.TrimSpace(s)
	idx := strings.IndexByte(s, '(')
	if idx >= 0 && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(s[idx+1 : len(s)-1])
	}
	return s
}

func fontLonghandInitial(prop string) string {
	switch prop {
	case "font-variant-caps", "font-variant-ligatures", "font-variant-east-asian",
		"font-variant-alternates", "font-variant-position", "font-variant-emoji",
		"font-feature-settings", "font-variation-settings", "font-language-override":
		return "normal"
	case "font-kerning":
		return "auto"
	case "font-optical-sizing":
		return "auto"
	case "font-size-adjust":
		return "none"
	case "font-synthesis", "font-synthesis-weight", "font-synthesis-style",
		"font-synthesis-small-caps", "font-synthesis-position":
		return "auto"
	case "font-stretch", "font-width":
		return "100%"
	}
	return "normal"
}

func parseFontVariantShorthand(cs *ComputedStyle, value string) {
	cs.ensureRare().FontVariant = strings.ToLower(strings.TrimSpace(value))
	caps := map[string]bool{"small-caps": true, "all-small-caps": true, "petite-caps": true, "all-petite-caps": true, "unicase": true, "titling-caps": true}
	ligatures := map[string]bool{"none": true, "common-ligatures": true, "no-common-ligatures": true, "discretionary-ligatures": true, "no-discretionary-ligatures": true, "historical-ligatures": true, "no-historical-ligatures": true, "contextual": true, "no-contextual": true}
	eastAsian := map[string]bool{"jis78": true, "jis83": true, "jis90": true, "jis04": true, "simplified": true, "traditional": true, "full-width": true, "proportional-width": true, "ruby": true}
	position := map[string]bool{"sub": true, "super": true}
	emoji := map[string]bool{"text": true, "emoji": true, "unicode": true}
	for _, token := range splitTopLevelSpace(strings.ToLower(strings.TrimSpace(value))) {
		switch {
		case caps[token]:
			cs.ensureRare().FontVariantCaps = token
		case ligatures[token]:
			cs.ensureRare().FontVariantLigatures = token
		case eastAsian[token]:
			cs.ensureRare().FontVariantEastAsian = token
		case position[token]:
			cs.ensureRare().FontVariantPosition = token
		case emoji[token]:
			cs.ensureRare().FontVariantEmoji = token
		case strings.HasPrefix(token, "historical-forms"), strings.HasPrefix(token, "styleset("),
			strings.HasPrefix(token, "stylistic("), strings.HasPrefix(token, "character-variant("),
			strings.HasPrefix(token, "swash("), strings.HasPrefix(token, "ornaments("),
			strings.HasPrefix(token, "annotation("):
			cs.ensureRare().FontVariantAlternates = token
		default:
			if strings.HasPrefix(token, "lining-nums") || strings.HasPrefix(token, "oldstyle-nums") ||
				strings.HasPrefix(token, "proportional-nums") || strings.HasPrefix(token, "tabular-nums") ||
				strings.HasPrefix(token, "diagonal-fractions") || strings.HasPrefix(token, "stacked-fractions") ||
				token == "ordinal" || token == "slashed-zero" {
				cs.FontVariantNumeric = token
			}
		}
	}
}

func parseListStyleShorthand(cs *ComputedStyle, value string) {
	value = strings.TrimSpace(value)
	var partsBuf [8]string
	parts := splitTopLevelSpaceBuf(value, partsBuf[:0])
	typeSet, imageSet, positionSet := false, false, false
	typeLower, typeRaw, imageRaw, position := "disc", "disc", "none", "outside"
	noneCount := 0
	for _, part := range parts {
		lower := strings.ToLower(part)
		switch lower {
		case "inside", "outside":
			position, positionSet = lower, true
		case "none":
			noneCount++
		default:
			if strings.HasPrefix(lower, "url(") || strings.HasPrefix(lower, "image(") ||
				strings.HasPrefix(lower, "linear-gradient(") || strings.HasPrefix(lower, "radial-gradient(") {
				imageRaw, imageSet = part, true
				continue
			}
			typeLower, typeRaw, typeSet = lower, CanonicalListStyleType(part), true
		}
	}
	if noneCount > 0 {
		if !typeSet {
			typeLower, typeRaw = "none", "none"
		}
		if !imageSet {
			imageRaw = "none"
		}
	}
	if !positionSet {
		position = "outside"
	}
	cs.ListStyleTypeRaw = typeRaw
	cs.ListStyleType = parseListStyleType(typeLower)
	cs.ListStyleImage = imageRaw
	cs.ensureRare().ListStylePosition = position
}

func validAlignKeyword(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "normal", "auto", "stretch", "center", "start", "end", "self-start", "self-end",
		"flex-start", "flex-end", "left", "right", "baseline", "first baseline", "last baseline",
		"space-between", "space-around", "space-evenly", "safe center", "unsafe center",
		"safe flex-start", "unsafe flex-start", "safe flex-end", "unsafe flex-end":
		return true
	}
	return false
}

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
	case "animation":
		cs.Animations = src.Animations
		cs.syncAnimationScalars()
	case "transition":
		if len(src.Transitions) > 0 {
			cs.Transitions = append([]css.Transition(nil), src.Transitions...)
		} else {
			cs.Transitions = nil
		}
	case "animation-name":
		cs.Animations.Names = src.Animations.Names
		cs.syncAnimationScalars()
	case "animation-duration":
		cs.Animations.Durations = src.Animations.Durations
		cs.syncAnimationScalars()
	case "animation-timing-function":
		cs.Animations.Timings = src.Animations.Timings
		cs.syncAnimationScalars()
	case "animation-delay":
		cs.Animations.Delays = src.Animations.Delays
		cs.syncAnimationScalars()
	case "animation-iteration-count":
		cs.Animations.IterCounts = src.Animations.IterCounts
		cs.syncAnimationScalars()
	case "animation-direction":
		cs.Animations.Directions = src.Animations.Directions
		cs.syncAnimationScalars()
	case "animation-fill-mode":
		cs.Animations.FillModes = src.Animations.FillModes
		cs.syncAnimationScalars()
	case "animation-play-state":
		cs.Animations.PlayStates = src.Animations.PlayStates
		cs.syncAnimationScalars()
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
			cs.BackgroundGradient = src.BackgroundGradient
			cs.BackgroundRadialGradient = src.BackgroundRadialGradient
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
		cs.BackgroundGradient = src.BackgroundGradient
		cs.BackgroundRadialGradient = src.BackgroundRadialGradient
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
		cs.BorderImage = src.BorderImage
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

func resolveBorderSpacingLength(token string, fontSize float32) float32 {
	parsed := css.ParseValue(token)
	if parsed.Type == css.ValueFunc {
		if v, ok := css.EvalCalc(token, fontSize, 0, 0); ok && v > 0 {
			return v
		}
		return 0
	}
	v := resolveLengthEm(parsed, 0, fontSize)
	if v < 0 {
		return 0
	}
	return v
}

func isValidWillChange(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	if s == "auto" {
		return true
	}
	for _, part := range strings.Split(s, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			return false
		}
		switch tok {
		case "will-change", "none", "all", "auto", "default", "initial", "inherit", "unset", "revert", "revert-layer":
			return false
		}
		if tok == "scroll-position" || tok == "contents" {
			continue
		}
		for i := 0; i < len(tok); i++ {
			c := tok[i]
			if i == 0 && c >= '0' && c <= '9' {
				return false
			}
			isIdent := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
			if !isIdent {
				return false
			}
		}
	}
	return true
}
