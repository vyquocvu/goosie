package dom

import (
	"sync"
	"sync/atomic"
)

type NodeType uint8

const (
	NodeDocument NodeType = iota
	NodeElement
	NodeText
	NodeComment
	NodeDoctype
	NodeDocumentFragment
	NodeCDATASection
	NodeProcessingInstruction
)

type NodeID uint32

type Namespace uint8

const (
	NSHTML Namespace = iota
	NSSVG
	NSMathML
	NSOther
	NSXML
)

type Attribute struct {
	Namespace    Namespace
	NamespaceURI string
	Name         string
	NameAtom     AttrAtom
	Value        string
}

type Node struct {
	Attr                          []Attribute
	PIAttributes                  []Attribute
	DataUTF16                     []uint16
	classNames                    []string
	NamespaceURI                  string
	Prefix                        string
	Data                          string
	DataContent                   string
	DoctypeName                   string
	PublicID                      string
	SystemID                      string
	ReturnValue                   string
	InputValue                    string
	InputValueType                string
	InputUserEditValue            string
	OutputDefaultValueOverride    string
	CustomValidityMessage         string
	Parent                        *Node
	FirstChild                    *Node
	LastChild                     *Node
	NextSibling                   *Node
	PrevSibling                   *Node
	ShadowRoot                    *ShadowRoot
	TemplateContentNode           *Node
	TemplateHost                  *Node
	FormOwner                     *Node
	CustomStates                  map[string]bool
	Doc                           *Document
	CreationDoc                   *Document
	InputFileCount                int
	ID                            NodeID
	DataAtom                      Atom
	Type                          NodeType
	Namespace                     Namespace
	SVGScriptReady                bool
	ScriptAlreadyStarted          bool
	BrowsingContextCreated        bool
	IsModal                       bool
	IsPopoverOpen                 bool
	PickerOpen                    bool
	IsScopeRoot                   bool
	FormAssociatedCustomElement   bool
	CustomElementValid            bool
	CustomSubmitBehavior          bool
	CustomElementUndefined        bool
	ValueChangedByUser            bool
	InputValueMultiple            bool
	InputValueInitialized         bool
	InputValueDirty               bool
	InputUserEditValueActive      bool
	InputBadInput                 bool
	InputCheckedness              bool
	InputCheckednessInitialized   bool
	InputCheckednessDirty         bool
	InputIndeterminate            bool
	OptionSelectedness            bool
	OptionSelectednessInitialized bool
	OptionSelectednessDirty       bool
	SelectNoSelection             bool
	OutputDefaultValueOverrideSet bool
	UserInteracted                bool
	PatternMismatch               bool
	TypeMismatch                  bool
	RangeUnderflow                bool
	RangeOverflow                 bool
	StepMismatch                  bool
	RangeLimited                  bool
	classValid                    bool
	StyleDirty                    bool
	ChildStyleDirty               bool
}

type ShadowRoot struct {
	Host                                 *Node
	FirstChild                           *Node
	LastChild                            *Node
	Mode                                 string
	Declarative                          bool
	DelegatesFocus                       bool
	SlotAssignment                       string
	Clonable                             bool
	CustomElementRegistryNull            bool
	CustomElementRegistryNullDeclarative bool
	AdoptedStyleSheetTexts               []string
	ManualSlots                          map[*Node][]*Node
}

func (n *Node) Element() bool { return n.Type == NodeElement }

func (n *Node) IsTopLayerElement() bool {
	if n == nil || !n.Element() {
		return false
	}
	if n.IsPopoverOpen {
		return true
	}
	return n.Data == "dialog" && n.IsModal && n.HasAttribute("open")
}

type Document struct {
	Node                          Node
	nextID                        NodeID
	removalCallbacksMu            sync.RWMutex
	beforeNodeRemoval             map[uint64]func(parent, child *Node)
	nextRemovalCallbackID         uint64
	templateContentsDocument      *Document
	templateContentsOwner         bool
	ContentLanguage               string
	CharacterSet                  string
	ContentType                   string
	FinalURL                      string
	ParserInput                   string
	HTML                          *Node
	Head                          *Node
	Body                          *Node
	DocType                       *Node
	QuirksMode                    bool
	LimitedQuirksMode             bool
	TargetID                      string
	DesignMode                    bool
	IsXML                         bool
	IsDOMParserDocument           bool
	FullscreenElement             *Node
	idIdx                         map[string]*Node
	tagIdx                        map[Atom][]*Node
	tagStrIdx                     map[string][]*Node
	classIdx                      map[string][]*Node
	qValid                        bool
	propertiesMu                  sync.RWMutex
	properties                    map[string]PropertyDefinition
	pointerCaptureMu              sync.Mutex
	pointerPressActive            bool
	pendingPointerCapture         *Node
	activePointerCapture          *Node
	releasedPointerCapture        *Node
	baseSeq                       atomic.Uint64
	sheetSeq                      atomic.Uint64
	atomicMoveSeq                 atomic.Int32
	sheetCandidatesInit           bool
	sheetCandidatesSorted         bool
	sheetCandidates               []*Node
	sheetCandidateSet             map[*Node]struct{}
	treeSeq                       atomic.Uint64
	iframeSeq                     atomic.Uint64
	FullStyleDirty                bool
	nodeSlab                      []Node
	nodeSlabIdx                   int
	PreferredStyleSheetSet        string
	PreferredStyleSheetSetDefined bool
	ReferrerPolicy                string
}
