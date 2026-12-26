package dom

import (
	"strconv"
	"strings"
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

func InputValueMode(typ string) bool {
	switch strings.ToLower(typ) {
	case "hidden", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return false
	default:
		return true
	}
}

func (n *Node) inputTypeAttributeChanged(oldType, newType, oldValue string) {
	if n == nil || n.Data != "input" {
		return
	}
	wasValueMode := InputValueMode(oldType)
	isValueMode := InputValueMode(newType)
	switch {
	case wasValueMode && !isValueMode && !strings.EqualFold(newType, "file") && oldValue != "":
		n.SetAttribute("value", oldValue)
	case !wasValueMode && isValueMode:
		n.InputValueDirty = false
		n.SyncInputControlValueFromAttribute()
	case !strings.EqualFold(oldType, "file") && strings.EqualFold(newType, "file"):
		n.InputValue = ""
	}
}

func (n *Node) InputControlValue() string {
	if n == nil {
		return ""
	}
	if n.Data == "textarea" {
		if n.InputValueInitialized {
			return n.InputValue
		}
		return normalizeTextareaValue(n.TextContent())
	}
	if n.Data != "input" {
		value, _ := n.NullAttribute("value")
		return value
	}
	typeValue, _ := n.NullAttribute("type")
	typ := strings.ToLower(typeValue)
	if !InputValueMode(typ) {
		if value, ok := n.NullAttribute("value"); ok {
			return value
		}
		if typ == "checkbox" || typ == "radio" {
			return "on"
		}
		return ""
	}
	if n.InputValueInitialized {
		return n.InputValue
	}
	value, _ := n.NullAttribute("value")
	return value
}

func (n *Node) InputChecked() bool {
	if n == nil || n.Data != "input" {
		return false
	}
	if !n.InputCheckednessInitialized {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
	return n.InputCheckedness
}

func (n *Node) SetInputChecked(checked, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || n.Data != "input" {
		return
	}
	if !n.InputCheckednessInitialized {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
	n.InputCheckedness = checked
	if dirty {
		n.InputCheckednessDirty = true
	}
}

func (n *Node) ResetInputChecked() {
	if n == nil || n.Data != "input" {
		return
	}
	n.InputCheckedness = n.HasAttribute("checked")
	n.InputCheckednessInitialized = true
	n.InputCheckednessDirty = false
}

func (n *Node) syncInputCheckednessFromAttribute() {
	if n != nil && n.Data == "input" && !n.InputCheckednessDirty {
		n.InputCheckedness = n.HasAttribute("checked")
		n.InputCheckednessInitialized = true
	}
}

func (n *Node) OptionSelected() bool {
	if n == nil || n.Data != "option" {
		return false
	}
	if !n.OptionSelectednessInitialized {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
	}
	return n.OptionSelectedness
}

func (n *Node) SetOptionSelected(selected, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || n.Data != "option" {
		return
	}
	if !n.OptionSelectednessInitialized {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
	}
	n.OptionSelectedness = selected
	if dirty {
		n.OptionSelectednessDirty = true
	}
	if selected {
		if owner := NearestSelect(n); owner != nil {
			owner.SelectNoSelection = false
		}
		if owner := NearestSelect(n); owner != nil && !owner.HasAttribute("multiple") {
			for _, option := range SelectOptions(owner) {
				if option != n {
					option.setOptionSelectedness(false)
				}
			}
		}
	} else if dirty {
		if owner := NearestSelect(n); owner != nil {
			anySelected := false
			for _, option := range SelectOptions(owner) {
				anySelected = anySelected || option.OptionSelected()
			}
			owner.SelectNoSelection = !anySelected
		}
	}
}

func (n *Node) setOptionSelectedness(selected bool) {
	if n != nil && n.Data == "option" {
		n.OptionSelectedness = selected
		n.OptionSelectednessInitialized = true
	}
}

func (n *Node) ResetOptionSelectedness() {
	if n == nil || n.Data != "option" {
		return
	}
	n.OptionSelectedness = n.HasAttribute("selected")
	n.OptionSelectednessInitialized = true
	n.OptionSelectednessDirty = false
}

func (n *Node) syncOptionSelectednessFromAttribute() {
	if n != nil && n.Data == "option" && !n.OptionSelectednessDirty {
		n.OptionSelectedness = n.HasAttribute("selected")
		n.OptionSelectednessInitialized = true
		if owner := NearestSelect(n); owner != nil {
			if n.OptionSelectedness {
				owner.SelectNoSelection = false
			}
			NormalizeSelectSelectedness(owner)
		}
	}
}

func (n *Node) OptionDisabled() bool {
	if n == nil || n.Data != "option" {
		return false
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "optgroup" && parent.HasAttribute("disabled") {
			return true
		}
		if parent.Data == "select" {
			break
		}
	}
	return n.HasAttribute("disabled")
}

func IsDisabledByFieldset(node *Node) bool {
	if node == nil || !node.Element() || node.Namespace != NSHTML {
		return false
	}
	if !node.FormAssociatedCustomElement {
		switch node.Data {
		case "button", "fieldset", "input", "select", "textarea":
		default:
			return false
		}
	}
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Namespace != NSHTML || parent.Data != "fieldset" || !parent.HasAttribute("disabled") {
			continue
		}
		var firstLegend *Node
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Namespace == NSHTML && child.Data == "legend" {
				firstLegend = child
				break
			}
		}
		insideFirstLegend := false
		for current := node; current != nil && current != parent; current = current.Parent {
			if current == firstLegend {
				insideFirstLegend = true
				break
			}
		}
		if !insideFirstLegend {
			return true
		}
	}
	return false
}

func IsFormControlDisabled(node *Node) bool {
	return node != nil && (node.HasAttribute("disabled") || IsDisabledByFieldset(node))
}

func IsDisableableFormControl(node *Node) bool {
	if node == nil || !node.Element() || node.Namespace != NSHTML {
		return false
	}
	if node.FormAssociatedCustomElement {
		return true
	}
	switch node.Data {
	case "button", "input", "select", "textarea":
		return true
	}
	return false
}

func (n *Node) selectAttributeChanged(name string) {
	if n == nil {
		return
	}
	if n.Data == "select" {
		switch strings.ToLower(name) {
		case "multiple":
			if !n.HasAttribute("multiple") {
				keptOne := false
				for _, option := range SelectOptions(n) {
					if option.OptionSelected() {
						if keptOne {
							option.setOptionSelectedness(false)
						} else {
							keptOne = true
						}
					}
				}
			}
			NormalizeSelectSelectedness(n)
		case "size":
			NormalizeSelectSelectedness(n)
		}
	}
	if n.Data == "option" && strings.EqualFold(name, "disabled") {
		if owner := NearestSelect(n); owner != nil {
			NormalizeSelectSelectedness(owner)
		}
	}
}

func NearestSelect(option *Node) *Node {
	for parent := optionParent(option); parent != nil; parent = parent.Parent {
		if parent.Data == "select" {
			return parent
		}
	}
	return nil
}

func optionParent(option *Node) *Node {
	if option == nil {
		return nil
	}
	return option.Parent
}

func SelectOptions(selectNode *Node) []*Node {
	if selectNode == nil || selectNode.Data != "select" {
		return nil
	}
	var options []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Data == "select" {
				continue
			}
			if child.Data == "option" {
				options = append(options, child)
			}
			walk(child)
		}
	}
	walk(selectNode)
	return options
}

func normalizeSelectsAfterTreeMutation(changed, owner *Node) {
	seen := make(map[*Node]bool)
	if owner != nil {
		seen[owner] = true
	}
	if changed != nil {
		visited := make(map[*Node]bool)
		var selectedOptions []*Node
		var walk func(*Node)
		walk = func(node *Node) {
			if node == nil || visited[node] {
				return
			}
			visited[node] = true
			if node.Data == "select" {
				seen[node] = true
			}
			if node.Data == "option" {
				if node.OptionSelected() {
					selectedOptions = append(selectedOptions, node)
				}
				if selectNode := NearestSelect(node); selectNode != nil {
					seen[selectNode] = true
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(changed)
		for _, option := range selectedOptions {
			if selectNode := NearestSelect(option); selectNode != nil && !selectNode.HasAttribute("multiple") {
				option.SetOptionSelected(true, false)
				seen[selectNode] = true
			}
		}
	}
	for selectNode := range seen {
		NormalizeSelectSelectedness(selectNode)
	}
}

func NormalizeSelectSelectedness(selectNode *Node) {
	if selectNode == nil || selectNode.Data != "select" || selectNode.HasAttribute("multiple") {
		return
	}
	options := SelectOptions(selectNode)
	last := -1
	firstEnabled := -1
	for i, option := range options {
		if firstEnabled < 0 && !option.OptionDisabled() {
			firstEnabled = i
		}
		if option.OptionSelected() {
			last = i
		}
	}
	if last < 0 && !selectNode.SelectNoSelection && selectDisplaySize(selectNode) == 1 {
		last = firstEnabled
	}
	for i, option := range options {
		option.setOptionSelectedness(i == last && last >= 0)
	}
}

func (n *Node) SelectedOption() *Node {
	if n == nil || n.Data != "select" {
		return nil
	}
	NormalizeSelectSelectedness(n)
	for _, option := range SelectOptions(n) {
		if option.OptionSelected() {
			return option
		}
	}
	return nil
}

func (n *Node) OptionLabel() string {
	if n == nil {
		return ""
	}
	if label := n.GetAttribute("label"); label != "" {
		return NormalizeOptionText(label)
	}
	return NormalizeOptionText(n.TextContent())
}

func NormalizeOptionText(text string) string {
	var result strings.Builder
	result.Grow(len(text))
	pendingSpace := false
	for i := 0; i < len(text); i++ {
		if isOptionSpace(text[i]) {
			pendingSpace = true
			continue
		}
		if pendingSpace && result.Len() > 0 {
			result.WriteByte(' ')
		}
		pendingSpace = false
		result.WriteByte(text[i])
	}
	return result.String()
}

func isOptionSpace(b byte) bool {
	switch b {
	case '\t', '\n', '\f', '\r', ' ':
		return true
	}
	return false
}

func SelectValueMissing(selectNode *Node) bool {
	if selectNode == nil || selectNode.Data != "select" || !selectNode.HasAttribute("required") {
		return false
	}
	options := SelectOptions(selectNode)
	var selected *Node
	selectedCount := 0
	for _, option := range options {
		if option.OptionSelected() {
			selected = option
			selectedCount++
		}
	}
	if selectedCount == 0 {
		return true
	}
	if selectedCount != 1 || selectNode.HasAttribute("multiple") || selectDisplaySize(selectNode) != 1 {
		return false
	}
	placeholder := selectPlaceholderLabelOption(selectNode, options)
	return placeholder != nil && selected == placeholder
}

func selectPlaceholderLabelOption(selectNode *Node, options []*Node) *Node {
	if len(options) == 0 || selectOptionValue(options[0]) != "" {
		return nil
	}
	for parent := options[0].Parent; parent != nil && parent != selectNode; parent = parent.Parent {
		if parent.Data == "optgroup" {
			return nil
		}
	}
	return options[0]
}

func selectOptionValue(option *Node) string {
	if option == nil {
		return ""
	}
	if option.HasAttribute("value") {
		return option.GetAttribute("value")
	}
	return NormalizeOptionText(option.TextContent())
}

func selectDisplaySize(selectNode *Node) int {
	defaultSize := 1
	if selectNode.HasAttribute("multiple") {
		defaultSize = 4
	}
	raw := strings.TrimSpace(selectNode.GetAttribute("size"))
	if raw == "" {
		return defaultSize
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return defaultSize
	}
	return value
}

func SelectIsPopupStyle(selectNode *Node) bool {
	if selectNode == nil || selectNode.Data != "select" {
		return false
	}
	return !selectNode.HasAttribute("multiple") && selectDisplaySize(selectNode) == 1
}

func SelectAnnouncesListbox(selectNode *Node) bool {
	if selectNode == nil || selectNode.Data != "select" {
		return false
	}
	return selectDisplaySize(selectNode) > 1
}

func (n *Node) OptionAccessibleName() string {
	if n == nil {
		return ""
	}
	if label := n.GetAttribute("label"); label != "" {
		return collapseOptionNameWhitespace(label)
	}
	return NormalizeOptionText(n.TextContent())
}

func (n *Node) OptionDisplayStyle() string {
	if n == nil {
		return ""
	}
	if label := n.GetAttribute("label"); label != "" {
		return trimOptionDisplayEdges(label)
	}
	return trimOptionDisplayEdges(NormalizeOptionText(n.TextContent()))
}

func collapseOptionNameWhitespace(text string) string {
	lead := len(text) > 0 && isOptionSpace(text[0])
	trail := len(text) > 0 && isOptionSpace(text[len(text)-1])
	core := text
	if lead {
		for len(core) > 0 && isOptionSpace(core[0]) {
			core = core[1:]
		}
	}
	if trail {
		for len(core) > 0 && isOptionSpace(core[len(core)-1]) {
			core = core[:len(core)-1]
		}
	}
	var out strings.Builder
	out.Grow(len(text))
	if lead {
		out.WriteByte(' ')
	}
	pending := false
	for i := 0; i < len(core); i++ {
		if isOptionSpace(core[i]) {
			pending = true
			continue
		}
		if pending {
			out.WriteByte(' ')
			pending = false
		}
		out.WriteByte(core[i])
	}
	if trail {
		out.WriteByte(' ')
	}
	return out.String()
}

func trimOptionDisplayEdges(text string) string {
	isEdge := func(b byte) bool { return isOptionSpace(b) || b == '\v' }
	start, end := 0, len(text)
	for start < end && isEdge(text[start]) {
		start++
	}
	for end > start && isEdge(text[end-1]) {
		end--
	}
	return text[start:end]
}

func (n *Node) TextareaSubmissionValue() string {
	if n == nil || n.Data != "textarea" {
		return ""
	}
	value := n.InputControlValue()
	if !strings.EqualFold(n.GetAttribute("wrap"), "hard") {
		return value
	}
	runes := []rune(value)
	width := parseTextareaPositiveAttribute(n.GetAttribute("cols"), 20, len(runes)+1)
	var out strings.Builder
	out.Grow(len(value) + len(runes)/width)
	column := 0
	for i, r := range runes {
		out.WriteRune(r)
		if r == '\n' {
			column = 0
			continue
		}
		column++
		if column == width && i+1 < len(runes) && runes[i+1] != '\n' {
			out.WriteByte('\n')
			column = 0
		}
	}
	return out.String()
}

func (n *Node) TextareaCols() int {
	if n == nil || n.Data != "textarea" {
		return 20
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("cols"), 20, 4096)
}

func (n *Node) TextareaRows() int {
	if n == nil || n.Data != "textarea" {
		return 2
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("rows"), 2, 4096)
}

func (n *Node) InputSize() int {
	if n == nil || !n.Element() || n.Namespace != NSHTML || n.Data != "input" {
		return 20
	}
	return parseTextareaPositiveAttribute(n.GetAttribute("size"), 20, 4096)
}

func parseTextareaPositiveAttribute(attribute string, fallback, ceiling int) int {
	input := strings.TrimLeft(attribute, " \t\n\r\f")
	if input == "" {
		return fallback
	}
	if input[0] == '+' {
		input = input[1:]
	}
	if input == "" || input[0] < '0' || input[0] > '9' {
		return fallback
	}
	value := 0
	for i := 0; i < len(input) && input[i] >= '0' && input[i] <= '9'; i++ {
		digit := int(input[i] - '0')
		if value > (ceiling-digit)/10 {
			return ceiling
		}
		value = value*10 + digit
	}
	if value == 0 {
		return fallback
	}
	if value > ceiling {
		return ceiling
	}
	return value
}

func (n *Node) SetInputControlValue(value string, dirty bool) {
	n.MarkStyleDirty()
	if n == nil || (n.Data != "input" && n.Data != "textarea") ||
		(n.Data == "input" && !InputValueMode(n.GetAttribute("type"))) {
		return
	}
	if n.Data == "textarea" {
		value = normalizeTextareaValue(value)
	}
	n.InputValue = value
	n.InputBadInput = false
	n.InputUserEditValue = ""
	n.InputUserEditValueActive = false
	n.InputValueType = strings.ToLower(n.GetAttribute("type"))
	n.InputValueMultiple = n.HasAttribute("multiple")
	n.InputValueInitialized = true
	if dirty {
		n.InputValueDirty = true
	}
}

func (n *Node) SyncInputControlValueFromAttribute() {
	if n == nil || n.InputValueDirty {
		return
	}
	if n.Data == "textarea" {
		n.InputValue = normalizeTextareaValue(n.TextContent())
		n.InputValueInitialized = true
		return
	}
	if n.Data != "input" {
		return
	}
	typ := strings.ToLower(n.GetAttribute("type"))
	value := n.GetAttribute("value")
	if !n.HasAttribute("value") && (typ == "checkbox" || typ == "radio") {
		value = "on"
	}
	n.InputValue = value
	n.InputValueType = typ
	n.InputValueMultiple = n.HasAttribute("multiple")
	n.InputValueInitialized = true
}

func (n *Node) ResetInputControlValue() {
	if n == nil || (n.Data != "input" && n.Data != "textarea") {
		return
	}
	n.InputValueDirty = false
	n.ValueChangedByUser = false
	n.SyncInputControlValueFromAttribute()
}

func (n *Node) OutputDefaultValue() string {
	if n == nil || n.Data != "output" {
		return ""
	}
	if n.OutputDefaultValueOverrideSet {
		return n.OutputDefaultValueOverride
	}
	return n.TextContent()
}

func (n *Node) ResetOutputControlValue() string {
	if n == nil || n.Data != "output" {
		return ""
	}
	value := n.OutputDefaultValue()
	n.OutputDefaultValueOverride = ""
	n.OutputDefaultValueOverrideSet = false
	return value
}

func normalizeTextareaValue(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
}

func (n *Node) SyncTextareaValueFromTextMutation() {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "textarea" {
			if !parent.InputValueDirty {
				parent.SyncInputControlValueFromAttribute()
			}
			return
		}
	}
}

func (n *Node) Text() bool { return n.Type == NodeText }

func (n *Node) DocumentFragment() bool { return n.Type == NodeDocumentFragment }

func (n *Node) IsHTMLTemplate() bool {
	return n != nil && n.Type == NodeElement && n.Namespace == NSHTML && n.Data == "template"
}

func (n *Node) CloneNode(deep bool) *Node {
	if n == nil {
		return nil
	}
	clone := &Node{
		Type:                   n.Type,
		Namespace:              n.Namespace,
		NamespaceURI:           n.NamespaceURI,
		Prefix:                 n.Prefix,
		DoctypeName:            n.DoctypeName,
		PublicID:               n.PublicID,
		SystemID:               n.SystemID,
		Data:                   n.Data,
		DataAtom:               n.DataAtom,
		DataContent:            n.DataContent,
		DataUTF16:              append([]uint16(nil), n.DataUTF16...),
		SVGScriptReady:         n.SVGScriptReady,
		ScriptAlreadyStarted:   n.ScriptAlreadyStarted,
		CustomElementUndefined: n.CustomElementUndefined,
		Doc:                    n.Doc,
		CreationDoc:            n.Doc,
		SelectNoSelection:      n.SelectNoSelection,
	}
	if n.Doc != nil {
		clone.ID = n.Doc.allocID()
	}
	if len(n.Attr) > 0 {
		clone.Attr = make([]Attribute, len(n.Attr))
		copy(clone.Attr, n.Attr)
	}
	if len(n.PIAttributes) > 0 {
		clone.PIAttributes = make([]Attribute, len(n.PIAttributes))
		copy(clone.PIAttributes, n.PIAttributes)
	}
	if n.Data == "input" {
		clone.InputValue = n.InputValue
		clone.InputValueType = n.InputValueType
		clone.InputValueMultiple = n.InputValueMultiple
		clone.InputValueInitialized = n.InputValueInitialized
		clone.InputValueDirty = n.InputValueDirty
		clone.ValueChangedByUser = n.ValueChangedByUser
		clone.InputIndeterminate = n.InputIndeterminate
		clone.InputCheckedness = n.InputChecked()
		clone.InputCheckednessInitialized = true
		clone.InputCheckednessDirty = n.InputCheckednessDirty
	}
	if n.Data == "textarea" {
		clone.InputValue = n.InputValue
		clone.InputValueInitialized = n.InputValueInitialized
		clone.InputValueDirty = n.InputValueDirty
		clone.ValueChangedByUser = n.ValueChangedByUser
	}
	if n.Data == "option" {
		clone.OptionSelectedness = n.OptionSelected()
		clone.OptionSelectednessInitialized = true
		clone.OptionSelectednessDirty = n.OptionSelectednessDirty
	}
	if deep {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			childClone := c.CloneNode(true)
			clone.AppendChild(childClone)
		}
		if n.ShadowRoot != nil && n.ShadowRoot.Clonable {
			shadowClone := &ShadowRoot{
				Host:                                 clone,
				Mode:                                 n.ShadowRoot.Mode,
				Declarative:                          n.ShadowRoot.Declarative,
				DelegatesFocus:                       n.ShadowRoot.DelegatesFocus,
				SlotAssignment:                       n.ShadowRoot.SlotAssignment,
				Clonable:                             true,
				CustomElementRegistryNull:            n.ShadowRoot.CustomElementRegistryNull,
				CustomElementRegistryNullDeclarative: n.ShadowRoot.CustomElementRegistryNullDeclarative,
			}
			clone.ShadowRoot = shadowClone
			for child := n.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				shadowClone.AppendChild(child.CloneNode(true))
			}
		}
		if n.TemplateContentNode != nil {
			contentDoc := clone.Doc
			if contentDoc != nil {
				contentDoc = contentDoc.TemplateContentsOwnerDocument()
			}
			content := &Node{Type: NodeDocumentFragment, Doc: contentDoc, CreationDoc: contentDoc, TemplateHost: clone}
			if contentDoc != nil {
				content.ID = contentDoc.allocID()
			}
			for c := n.TemplateContentNode.FirstChild; c != nil; c = c.NextSibling {
				content.AppendChild(c.CloneNode(true))
			}
			clone.TemplateContentNode = content
		}
	}
	return clone
}

func (n *Node) TemplateContent() *Node {
	if !n.IsHTMLTemplate() {
		return nil
	}
	if n.TemplateContentNode == nil {
		contentDoc := n.Doc
		if contentDoc != nil {
			contentDoc = contentDoc.TemplateContentsOwnerDocument()
		}
		frag := &Node{Type: NodeDocumentFragment, Doc: contentDoc, CreationDoc: contentDoc, TemplateHost: n}
		if contentDoc != nil {
			frag.ID = contentDoc.allocID()
		}
		n.TemplateContentNode = frag
	}
	return n.TemplateContentNode
}

func (d *Document) TemplateContentsOwnerDocument() *Document {
	if d == nil {
		return nil
	}
	d.propertiesMu.Lock()
	defer d.propertiesMu.Unlock()
	if d.templateContentsDocument == nil {
		d.templateContentsDocument = NewDocument()
		d.templateContentsDocument.templateContentsOwner = true
	}
	return d.templateContentsDocument
}

func (d *Document) IsTemplateContentsOwnerDocument() bool {
	return d != nil && d.templateContentsOwner
}

func (d *Document) ImportNode(n *Node, deep bool) *Node {
	if n == nil || d == nil {
		return nil
	}
	clone := n.CloneNode(deep)
	clone.adopt(d)
	var stampCreation func(curr *Node)
	stampCreation = func(curr *Node) {
		if curr == nil {
			return
		}
		curr.CreationDoc = d
		for k := curr.FirstChild; k != nil; k = k.NextSibling {
			stampCreation(k)
		}
		if curr.ShadowRoot != nil {
			for k := curr.ShadowRoot.FirstChild; k != nil; k = k.NextSibling {
				stampCreation(k)
			}
		}
		if curr.TemplateContentNode != nil {
			curr.TemplateContentNode.CreationDoc = d.TemplateContentsOwnerDocument()
			for k := curr.TemplateContentNode.FirstChild; k != nil; k = k.NextSibling {
				stampCreation(k)
			}
		}
	}
	stampCreation(clone)
	return clone
}

func (n *Node) adopt(targetDoc *Document) {
	if n == nil || targetDoc == nil {
		return
	}
	var walk func(curr *Node, owner *Document)
	walk = func(curr *Node, owner *Document) {
		if curr.Doc != owner || curr.ID == 0 {
			curr.Doc = owner
			curr.ID = owner.allocID()
		}
		for k := curr.FirstChild; k != nil; k = k.NextSibling {
			walk(k, owner)
		}
		if curr.ShadowRoot != nil {
			for k := curr.ShadowRoot.FirstChild; k != nil; k = k.NextSibling {
				walk(k, owner)
			}
		}
		if curr.TemplateContentNode != nil {
			walk(curr.TemplateContentNode, owner.TemplateContentsOwnerDocument())
		}
	}
	walk(n, targetDoc)
}

func (n *Node) AdoptInto(targetDoc *Document) { n.adopt(targetDoc) }

func (n *Node) AppendChild(c *Node) {
	if c.Parent != nil {
		if root := c.Parent.ShadowRoot; root == nil || !root.RemoveChild(c) {
			c.Parent.RemoveChild(c)
		}
	}
	c.Parent = n
	oldDoc := c.Doc
	if n.Doc != nil && (oldDoc != n.Doc || c.ID == 0) {
		c.adopt(n.Doc)
	} else {
		c.Doc = n.Doc
	}
	if n.LastChild != nil {
		n.LastChild.NextSibling = c
		c.PrevSibling = n.LastChild
		n.LastChild = c
	} else {
		n.FirstChild = c
		n.LastChild = c
	}
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, c)
	}
	c.MarkSiblingsAndSelfStyleDirty()
	n.MarkAutoDirectionAncestorsDirty()
	if oldDoc != nil && oldDoc != n.Doc {
		oldDoc.MarkQueryDirty()
		oldDoc.noteSubtreeMutation(nil, c)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	owner := NearestSelect(n)
	if n.Data == "select" {
		owner = n
	}
	normalizeSelectsAfterTreeMutation(c, owner)
}

func (n *Node) RemoveChild(c *Node) {
	if c.Parent != n {
		return
	}
	if n.Doc != nil {
		n.Doc.runBeforeNodeRemoval(n, c)
	}
	owner := NearestSelect(c)
	if c.Data == "select" {
		owner = c
	}
	prevSib, nextSib := c.PrevSibling, c.NextSibling
	if c.PrevSibling != nil {
		c.PrevSibling.NextSibling = c.NextSibling
	} else {
		n.FirstChild = c.NextSibling
	}
	if c.NextSibling != nil {
		c.NextSibling.PrevSibling = c.PrevSibling
	} else {
		n.LastChild = c.PrevSibling
	}
	c.Parent = nil
	c.PrevSibling = nil
	c.NextSibling = nil
	if c.Element() && c.Data == "dialog" {
		c.IsModal = false
	}
	for p := prevSib; p != nil; p = p.PrevSibling {
		if p.Element() {
			p.MarkStyleDirty()
			break
		}
	}
	for nx := nextSib; nx != nil; nx = nx.NextSibling {
		if nx.Element() {
			nx.MarkStyleDirty()
		}
	}
	if prevSib == nil && nextSib == nil && n.Element() {
		n.MarkStyleDirty()
	}
	n.MarkAutoDirectionAncestorsDirty()
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, c)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	normalizeSelectsAfterTreeMutation(nil, owner)
}

func (n *Node) InsertBefore(newChild, refChild *Node) {
	if refChild == nil {
		n.AppendChild(newChild)
		return
	}
	if newChild == refChild {
		return
	}
	if newChild.Parent != nil {
		if root := newChild.Parent.ShadowRoot; root == nil || !root.RemoveChild(newChild) {
			newChild.Parent.RemoveChild(newChild)
		}
	}
	newChild.Parent = n
	oldDoc := newChild.Doc
	if n.Doc != nil && (oldDoc != n.Doc || newChild.ID == 0) {
		newChild.adopt(n.Doc)
	} else {
		newChild.Doc = n.Doc
	}
	newChild.NextSibling = refChild
	newChild.PrevSibling = refChild.PrevSibling
	if refChild.PrevSibling != nil {
		refChild.PrevSibling.NextSibling = newChild
	} else {
		n.FirstChild = newChild
	}
	refChild.PrevSibling = newChild
	if n.Doc != nil {
		n.Doc.MarkQueryDirty()
		n.Doc.noteSubtreeMutation(n, newChild)
	}
	newChild.MarkSiblingsAndSelfStyleDirty()
	n.MarkAutoDirectionAncestorsDirty()
	if oldDoc != nil && oldDoc != n.Doc {
		oldDoc.MarkQueryDirty()
		oldDoc.noteSubtreeMutation(nil, newChild)
	}
	if n.Data == "textarea" && !n.InputValueDirty {
		n.SyncInputControlValueFromAttribute()
	}
	owner := NearestSelect(n)
	if n.Data == "select" {
		owner = n
	}
	normalizeSelectsAfterTreeMutation(newChild, owner)
}

func (n *Node) InsertNode(newChild, refChild *Node) {
	if newChild == nil {
		return
	}
	if newChild.DocumentFragment() {
		var kids []*Node
		for c := newChild.FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		for _, c := range kids {
			n.InsertBefore(c, refChild)
		}
		return
	}
	n.InsertBefore(newChild, refChild)
}

func (n *Node) ReplaceNode(newChild, oldChild *Node) {
	if newChild == nil || oldChild == nil {
		return
	}
	if newChild == oldChild {
		return
	}
	if newChild.DocumentFragment() {
		var kids []*Node
		for c := newChild.FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		if len(kids) == 0 {
			n.RemoveChild(oldChild)
			return
		}
		ref := oldChild.NextSibling
		for _, c := range kids {
			n.InsertBefore(c, ref)
		}
		n.RemoveChild(oldChild)
		return
	}
	if oldChild.Parent != n {
		return
	}
	next := oldChild.NextSibling
	n.InsertBefore(newChild, next)
	n.RemoveChild(oldChild)
}

func (n *Node) ChildNodes() []*Node {
	var out []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func (n *Node) Contains(other *Node) bool {
	if n == nil || other == nil {
		return false
	}
	seen := make(map[*Node]struct{})
	for o := other; o != nil; o = o.Parent {
		if o == n {
			return true
		}
		if _, exists := seen[o]; exists {
			return false
		}
		seen[o] = struct{}{}
	}
	return false
}

func (n *Node) IsConnected() bool {
	if n == nil {
		return false
	}
	slow := n
	fast := n
	for fast != nil {
		if fast.Type == NodeDocument {
			return true
		}
		fast = fast.Parent
		if fast == nil {
			return false
		}
		if fast.Type == NodeDocument {
			return true
		}
		fast = fast.Parent
		slow = slow.Parent
		if fast == slow {
			return false
		}
	}
	return false
}

func (sr *ShadowRoot) AppendChild(c *Node) {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if c.Parent != nil {
		c.Parent.RemoveChild(c)
	}
	c.Parent = sr.Host
	oldDoc := c.Doc
	if sr.Host != nil && sr.Host.Doc != nil && (oldDoc != sr.Host.Doc || c.ID == 0) {
		c.adopt(sr.Host.Doc)
	} else if sr.Host != nil {
		c.Doc = sr.Host.Doc
	}
	if sr.LastChild != nil {
		sr.LastChild.NextSibling = c
		c.PrevSibling = sr.LastChild
		sr.LastChild = c
	} else {
		sr.FirstChild = c
		sr.LastChild = c
	}
	if sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.MarkQueryDirty()
	}
	if oldDoc != nil && (sr.Host == nil || oldDoc != sr.Host.Doc) {
		oldDoc.MarkQueryDirty()
	}
}

func (sr *ShadowRoot) InsertBefore(c, ref *Node) {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if sr == nil || c == nil || c == ref {
		return
	}
	if c.Parent != nil {
		if c.Parent == sr.Host {
			if !sr.RemoveChild(c) {
				c.Parent.RemoveChild(c)
			}
		} else {
			c.Parent.RemoveChild(c)
		}
	}
	c.Parent = sr.Host
	if sr.Host != nil && sr.Host.Doc != nil {
		c.adopt(sr.Host.Doc)
		sr.Host.Doc.MarkQueryDirty()
	}
	if ref == nil {
		if sr.LastChild != nil {
			sr.LastChild.NextSibling = c
			c.PrevSibling = sr.LastChild
			sr.LastChild = c
		} else {
			sr.FirstChild = c
			sr.LastChild = c
		}
		return
	}
	c.NextSibling = ref
	c.PrevSibling = ref.PrevSibling
	if ref.PrevSibling != nil {
		ref.PrevSibling.NextSibling = c
	} else {
		sr.FirstChild = c
	}
	ref.PrevSibling = c
}

func (sr *ShadowRoot) RemoveChild(c *Node) bool {
	if sr != nil && sr.Host != nil && sr.Host.Doc != nil {
		sr.Host.Doc.FullStyleDirty = true
	}
	if sr == nil || c == nil || sr.Host == nil || c.Parent != sr.Host {
		return false
	}
	found := false
	for child := sr.FirstChild; child != nil; child = child.NextSibling {
		if child == c {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	if sr.Host.Doc != nil {
		sr.Host.Doc.runBeforeNodeRemoval(sr.Host, c)
	}
	if c.PrevSibling != nil {
		c.PrevSibling.NextSibling = c.NextSibling
	} else {
		sr.FirstChild = c.NextSibling
	}
	if c.NextSibling != nil {
		c.NextSibling.PrevSibling = c.PrevSibling
	} else {
		sr.LastChild = c.PrevSibling
	}
	c.Parent, c.PrevSibling, c.NextSibling = nil, nil, nil
	if sr.Host.Doc != nil {
		sr.Host.Doc.MarkQueryDirty()
	}
	return true
}

func (n *Node) lowercasesAttributeNames() bool {
	return n.Namespace == NSHTML && (n.Doc == nil || !n.Doc.IsXML)
}

func (n *Node) GetAttribute(name string) string {
	if len(n.Attr) == 0 {
		return ""
	}
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	for _, a := range n.Attr {
		if a.Name == name {
			return a.Value
		}
	}
	return ""
}

func (n *Node) NullAttribute(name string) (string, bool) {
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	for _, a := range n.Attr {
		if a.NamespaceURI == "" && a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

func (n *Node) GetAttributeNS(namespaceURI, qualifiedName string) (string, bool) {
	if len(n.Attr) == 0 {
		return "", false
	}
	for _, a := range n.Attr {
		if a.NamespaceURI != namespaceURI {
			continue
		}
		if namespaceURI == "" {
			if a.Name == qualifiedName {
				return a.Value, true
			}
			continue
		}
		if attributeLocalName(a.Name) == qualifiedName {
			return a.Value, true
		}
	}
	return "", false
}

func isQueryAttr(name string) bool {
	return name == "id" || name == "class" ||
		strings.EqualFold(name, "id") || strings.EqualFold(name, "class")
}

func (n *Node) SetAttributeNSNull(name, value string) {
	n.noteAttrMutation()
	switch strings.ToLower(name) {
	case "value", "checked", "selected", "type", "pattern", "multiple", "min", "max", "step":
		n.SetAttribute(name, value)
		return
	}
	for i := range n.Attr {
		a := &n.Attr[i]
		if a.NamespaceURI != "" || a.Name != name {
			continue
		}
		changed := a.Value != value
		a.Value = value
		if changed {
			n.selectAttributeChanged(name)
			if n.Doc != nil && isQueryAttr(name) {
				n.Doc.MarkQueryDirty()
			}
			n.markStylesheetAttrDirty(name)
		}
		return
	}
	n.Attr = append(n.Attr, Attribute{Name: name, Value: value})
	n.selectAttributeChanged(name)
	if n.Doc != nil && isQueryAttr(name) {
		n.Doc.MarkQueryDirty()
	}
	n.markStylesheetAttrDirty(name)
}

func (n *Node) SetAttributeQualified(name, value string) {
	n.noteAttrMutation()
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	for i := range n.Attr {
		if n.Attr[i].Name != name {
			continue
		}
		if n.Attr[i].Value == value {
			return
		}
		n.Attr[i].Value = value
		n.selectAttributeChanged(name)
		if n.Doc != nil && isQueryAttr(name) {
			n.Doc.MarkQueryDirty()
		}
		return
	}
	n.SetAttribute(name, value)
}

func (n *Node) SetAttribute(name, value string) {
	n.noteAttrMutation()
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	typeChanged := n.Data == "input" && strings.EqualFold(name, "type")
	oldType, oldValue := "", ""
	if typeChanged {
		oldType = n.GetAttribute("type")
		oldValue = n.InputControlValue()
	}
	if strings.EqualFold(name, "value") {
		n.ValueChangedByUser = false
	}
	switch strings.ToLower(name) {
	case "value", "pattern", "type", "multiple", "min", "max", "step":
		n.PatternMismatch = false
		n.TypeMismatch = false
		n.RangeUnderflow = false
		n.RangeOverflow = false
		n.StepMismatch = false
		n.RangeLimited = false
	}
	for i := range n.Attr {
		if n.Attr[i].NamespaceURI == "" && n.Attr[i].Name == name {
			attributeChanged := n.Attr[i].Value != value
			n.Attr[i].Value = value
			if strings.EqualFold(name, "value") {
				n.SyncInputControlValueFromAttribute()
			}
			if strings.EqualFold(name, "checked") {
				n.syncInputCheckednessFromAttribute()
			}
			if attributeChanged {
				n.selectAttributeChanged(name)
			}
			if typeChanged {
				n.inputTypeAttributeChanged(oldType, value, oldValue)
			}
			if n.Doc != nil && isQueryAttr(name) {
				n.Doc.MarkQueryDirty()
			}
			if attributeChanged {
				n.markStylesheetAttrDirty(name)
			}
			return
		}
	}
	n.Attr = append(n.Attr, Attribute{Name: name, Value: value})
	if strings.EqualFold(name, "value") {
		n.SyncInputControlValueFromAttribute()
	}
	if strings.EqualFold(name, "checked") {
		n.syncInputCheckednessFromAttribute()
	}
	if strings.EqualFold(name, "selected") {
		n.syncOptionSelectednessFromAttribute()
	}
	n.selectAttributeChanged(name)
	if typeChanged {
		n.inputTypeAttributeChanged(oldType, value, oldValue)
	}
	if n.Doc != nil && isQueryAttr(name) {
		n.Doc.MarkQueryDirty()
	}
	n.markStylesheetAttrDirty(name)
}

func (n *Node) markStylesheetAttrDirty(name string) {
	if n == nil || n.Doc == nil || (n.Data != "link" && n.Data != "style") {
		return
	}
	switch strings.ToLower(name) {
	case "disabled", "rel", "href", "media", "type":
		n.Doc.MarkStylesheetDirty()
	}
}

func (n *Node) SetAttributeNS(namespaceURI, qualifiedName, value string) bool {
	n.noteAttrMutation()
	if namespaceURI == "" {
		before, had := "", false
		for _, a := range n.Attr {
			if a.NamespaceURI == "" && a.Name == qualifiedName {
				before, had = a.Value, true
				break
			}
		}
		n.SetAttributeNSNull(qualifiedName, value)
		return !had || before != value
	}
	localName := qualifiedName
	if colon := strings.IndexByte(localName, ':'); colon >= 0 {
		localName = localName[colon+1:]
	}
	namespace := NSOther
	if namespaceURI == "http://www.w3.org/XML/1998/namespace" {
		namespace = NSXML
	}
	for i := range n.Attr {
		a := &n.Attr[i]
		if a.NamespaceURI == namespaceURI && attributeLocalName(a.Name) == localName {
			changed := a.Value != value
			a.Namespace = namespace
			a.NamespaceURI = namespaceURI
			a.Value = value
			if namespaceURI == "" && strings.EqualFold(localName, "value") {
				n.SyncInputControlValueFromAttribute()
			}
			if changed && n.Doc != nil && namespace == NSHTML && isQueryAttr(localName) {
				n.Doc.MarkQueryDirty()
			}
			return changed
		}
	}
	n.Attr = append(n.Attr, Attribute{Namespace: namespace, NamespaceURI: namespaceURI, Name: qualifiedName, Value: value})
	if namespaceURI == "" && strings.EqualFold(localName, "value") {
		n.SyncInputControlValueFromAttribute()
	}
	if n.Doc != nil && namespace == NSHTML && isQueryAttr(localName) {
		n.Doc.MarkQueryDirty()
	}
	return true
}

func (n *Node) ReplaceAttributeNodeNS(namespaceURI, qualifiedName, value string) {
	localName := qualifiedName
	if namespaceURI != "" {
		localName = attributeLocalName(qualifiedName)
	}
	for i := range n.Attr {
		a := &n.Attr[i]
		if a.NamespaceURI != namespaceURI {
			continue
		}
		if namespaceURI == "" {
			if a.Name != qualifiedName {
				continue
			}
		} else if attributeLocalName(a.Name) != localName {
			continue
		}
		namespace := NSOther
		switch namespaceURI {
		case "":
			namespace = NSHTML
		case "http://www.w3.org/XML/1998/namespace":
			namespace = NSXML
		}
		a.Namespace = namespace
		a.NamespaceURI = namespaceURI
		a.Name = qualifiedName
		a.NameAtom = LookupAttr(qualifiedName)
		a.Value = value
		n.selectAttributeChanged(qualifiedName)
		if n.Doc != nil && isQueryAttr(qualifiedName) {
			n.Doc.MarkQueryDirty()
		}
		return
	}
	n.SetAttributeNS(namespaceURI, qualifiedName, value)
}

func attributeLocalName(qualifiedName string) string {
	if colon := strings.IndexByte(qualifiedName, ':'); colon >= 0 {
		return qualifiedName[colon+1:]
	}
	return qualifiedName
}

func (n *Node) RemoveAttributeNS(namespaceURI, localName string) bool {
	n.noteAttrMutation()
	for i := range n.Attr {
		if n.Attr[i].NamespaceURI != namespaceURI {
			continue
		}
		if namespaceURI == "" {
			if n.Attr[i].Name != localName {
				continue
			}
		} else if attributeLocalName(n.Attr[i].Name) != localName {
			continue
		}
		{
			typeChanged := n.Data == "input" && namespaceURI == "" && strings.EqualFold(localName, "type")
			oldType, oldValue := "", ""
			if typeChanged {
				oldType = n.GetAttribute("type")
				oldValue = n.InputControlValue()
			}
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
			if namespaceURI == "" && strings.EqualFold(localName, "checked") {
				n.syncInputCheckednessFromAttribute()
			}
			if typeChanged {
				n.inputTypeAttributeChanged(oldType, "", oldValue)
			}
			if namespaceURI == "" && strings.EqualFold(localName, "value") {
				n.SyncInputControlValueFromAttribute()
			}
			if n.Doc != nil && namespaceURI == "" && isQueryAttr(localName) {
				n.Doc.MarkQueryDirty()
			}
			return true
		}
	}
	return false
}

func (n *Node) HasAttribute(name string) bool {
	if len(n.Attr) == 0 {
		return false
	}
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	for _, a := range n.Attr {
		if a.Name == name {
			return true
		}
	}
	return false
}

func (n *Node) RemoveAttribute(name string) {
	n.noteAttrMutation()
	if n.lowercasesAttributeNames() {
		name = asciiLower(name)
	}
	typeChanged := n.Data == "input" && strings.EqualFold(name, "type")
	oldType, oldValue := "", ""
	if typeChanged {
		oldType = n.GetAttribute("type")
		oldValue = n.InputControlValue()
	}
	if strings.EqualFold(name, "value") {
		n.ValueChangedByUser = false
	}
	switch strings.ToLower(name) {
	case "value", "pattern", "type", "multiple", "min", "max", "step":
		n.PatternMismatch = false
		n.TypeMismatch = false
		n.RangeUnderflow = false
		n.RangeOverflow = false
		n.StepMismatch = false
		n.RangeLimited = false
	}
	for i := range n.Attr {
		if n.Attr[i].Name == name {
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
			if strings.EqualFold(name, "checked") {
				n.syncInputCheckednessFromAttribute()
			}
			if strings.EqualFold(name, "selected") {
				n.syncOptionSelectednessFromAttribute()
			}
			n.selectAttributeChanged(name)
			if typeChanged {
				n.inputTypeAttributeChanged(oldType, "", oldValue)
			}
			if strings.EqualFold(name, "value") {
				n.SyncInputControlValueFromAttribute()
			}
			n.markStylesheetAttrDirty(name)
			if n.Doc != nil && isQueryAttr(name) {
				n.Doc.MarkQueryDirty()
			}
			return
		}
	}
}

func IsImageInput(n *Node) bool {
	return n != nil && n.Element() && n.Namespace == NSHTML && n.Data == "input" &&
		strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "image")
}

func IsDraggable(n *Node) bool {
	if n == nil || !n.Element() {
		return false
	}
	switch strings.ToLower(n.GetAttribute("draggable")) {
	case "true":
		return true
	case "false":
		return false
	}
	switch n.Data {
	case "img":
		return true
	case "a":
		return n.GetAttribute("href") != ""
	}
	return false
}

func SplitClassNames(s string) []string {
	var out []string
	var seen map[string]bool
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\t', '\n', '\f', '\r', ' ':
			if start >= 0 {
				out, seen = appendUniqueClass(out, seen, s[start:i])
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out, seen = appendUniqueClass(out, seen, s[start:])
	}
	return out
}

func appendUniqueClass(out []string, seen map[string]bool, token string) ([]string, map[string]bool) {
	if token == "" {
		return out, seen
	}
	if seen != nil {
		if seen[token] {
			return out, seen
		}
		seen[token] = true
		return append(out, token), seen
	}
	for _, existing := range out {
		if existing == token {
			return out, seen
		}
	}
	if len(out) >= 16 {
		seen = make(map[string]bool, len(out)+1)
		for _, existing := range out {
			seen[existing] = true
		}
		seen[token] = true
		return append(out, token), seen
	}
	return append(out, token), seen
}

func ClassNamesMatchFold(have, want []string) bool {
	for _, w := range want {
		wl := asciiLower(w)
		found := false
		for _, h := range have {
			if asciiLower(h) == wl {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func ClassNamesMatch(have, want []string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (n *Node) ClassList() []string {
	if n.classValid {
		return n.classNames
	}
	if len(n.Attr) == 0 {
		n.classNames = nil
		n.classValid = true
		return nil
	}
	value := ""
	for _, a := range n.Attr {
		if a.Name == "class" {
			value = a.Value
			break
		}
	}
	if value == "" {
		n.classNames = nil
		n.classValid = true
		return nil
	}
	names := SplitClassNames(value)
	n.classNames = names
	n.classValid = true
	return names
}

func (n *Node) ChildElements() []*Node {
	var els []*Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() {
			els = append(els, c)
		}
	}
	return els
}

func (n *Node) TextContent() string {
	if n == nil {
		return ""
	}
	if n.Type == NodeText || n.Type == NodeCDATASection {
		return n.DataContent
	}
	if n.FirstChild == nil {
		return ""
	}
	if n.FirstChild == n.LastChild && (n.FirstChild.Type == NodeText || n.FirstChild.Type == NodeCDATASection) {
		return n.FirstChild.DataContent
	}
	var sb strings.Builder
	n.collectText(&sb)
	return sb.String()
}

func (n *Node) collectText(sb *strings.Builder) {
	if n.Type == NodeText || n.Type == NodeCDATASection {
		sb.WriteString(n.DataContent)
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		c.collectText(sb)
	}
}

func (n *Node) Walk(fn func(*Node) bool) bool {
	if n == nil {
		return true
	}
	if !fn(n) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !c.Walk(fn) {
			return false
		}
	}
	return true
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

func (d *Document) ProcessMetaPostConnection(n *Node) {
	if d == nil || n == nil || !n.Element() || n.Data != "meta" {
		return
	}
	if strings.EqualFold(strings.TrimSpace(n.GetAttribute("name")), "referrer") {
		for _, token := range strings.Split(n.GetAttribute("content"), ",") {
			token = strings.ToLower(strings.TrimSpace(token))
			switch token {
			case "no-referrer", "no-referrer-when-downgrade", "origin", "origin-when-cross-origin", "same-origin", "strict-origin", "strict-origin-when-cross-origin", "unsafe-url":
				d.ReferrerPolicy = token
				return
			}
		}
		return
	}
	if strings.EqualFold(strings.TrimSpace(n.GetAttribute("http-equiv")), "default-style") && !d.PreferredStyleSheetSetDefined {
		d.PreferredStyleSheetSet = strings.TrimSpace(n.GetAttribute("content"))
		d.PreferredStyleSheetSetDefined = true
	}
}

func (d *Document) PreferredStyleSheetName() string {
	if d != nil {
		if d.PreferredStyleSheetSetDefined {
			return d.PreferredStyleSheetSet
		}
		for _, owner := range d.StyleSheetElements() {
			if owner.Data == "link" && linkedStyleSheetTokens(owner) && !hasAlternateToken(owner) {
				if title := owner.GetAttribute("title"); title != "" {
					return title
				}
			}
		}
	}
	return ""
}

func (d *Document) StyleSheetApplies(owner *Node) bool {
	if owner == nil || owner.Data != "link" {
		return false
	}
	if !linkedStyleSheetTokens(owner) {
		return false
	}
	title := owner.GetAttribute("title")
	if d != nil && d.PreferredStyleSheetSetDefined {
		if title == "" {
			return !hasAlternateToken(owner)
		}
		return title == d.PreferredStyleSheetSet
	}
	if hasAlternateToken(owner) {
		return title != "" && title == d.PreferredStyleSheetName()
	}
	return true
}

func linkedStyleSheetTokens(owner *Node) bool {
	for _, token := range strings.Fields(owner.GetAttribute("rel")) {
		if strings.EqualFold(token, "stylesheet") {
			return true
		}
	}
	return false
}

func hasAlternateToken(owner *Node) bool {
	for _, token := range strings.Fields(owner.GetAttribute("rel")) {
		if strings.EqualFold(token, "alternate") {
			return true
		}
	}
	return false
}

func (d *Document) BaseSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.baseSeq.Load()
}

func (d *Document) TreeSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.treeSeq.Load()
}

func (d *Document) IframeSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.iframeSeq.Load()
}

func (d *Document) MarkTreeDirty() {
	if d != nil {
		d.treeSeq.Add(1)
	}
}

func (d *Document) StylesheetSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.sheetSeq.Load()
}

func (d *Document) MarkBaseDirty() {
	if d != nil {
		d.baseSeq.Add(1)
	}
}

func (d *Document) MarkStylesheetDirty() {
	if d != nil {
		d.sheetSeq.Add(1)
	}
}

func (d *Document) StyleSheetElements() []*Node {
	if d == nil {
		return nil
	}
	if !d.sheetCandidatesInit {
		d.sheetCandidateSet = make(map[*Node]struct{})
		d.sheetCandidates = d.sheetCandidates[:0]
		var walk func(*Node)
		walk = func(parent *Node) {
			for node := parent.FirstChild; node != nil; node = node.NextSibling {
				if node.Element() && node.Namespace == NSHTML && (node.Data == "style" || node.Data == "link") {
					d.sheetCandidateSet[node] = struct{}{}
					d.sheetCandidates = append(d.sheetCandidates, node)
				}
				if node.IsHTMLTemplate() {
					continue
				}
				walk(node)
			}
		}
		walk(&d.Node)
		d.sheetCandidatesInit = true
		d.sheetCandidatesSorted = true
		return d.sheetCandidates
	}
	n := 0
	for _, node := range d.sheetCandidates {
		if node != nil && node.Doc == d && node.IsConnected() && !insideHTMLTemplate(node) {
			d.sheetCandidates[n] = node
			n++
		} else if node != nil {
			delete(d.sheetCandidateSet, node)
		}
	}
	for i := n; i < len(d.sheetCandidates); i++ {
		d.sheetCandidates[i] = nil
	}
	d.sheetCandidates = d.sheetCandidates[:n]
	if n > 1 && !d.sheetCandidatesSorted {
		// Insertion sort is O(n) when nearly sorted (typical for head.appendChild).
		for i := 1; i < n; i++ {
			cur := d.sheetCandidates[i]
			j := i - 1
			for j >= 0 && compareDocumentOrder(d.sheetCandidates[j], cur) > 0 {
				d.sheetCandidates[j+1] = d.sheetCandidates[j]
				j--
			}
			d.sheetCandidates[j+1] = cur
		}
		d.sheetCandidatesSorted = true
	}
	return d.sheetCandidates
}

func insideHTMLTemplate(n *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.IsHTMLTemplate() {
			return true
		}
	}
	return false
}

func compareDocumentOrder(a, b *Node) int {
	if a == b {
		return 0
	}
	var bufA, bufB [32]*Node
	ancA, ancB := bufA[:0], bufB[:0]
	for p := a; p != nil; p = p.Parent {
		ancA = append(ancA, p)
	}
	for p := b; p != nil; p = p.Parent {
		ancB = append(ancB, p)
	}
	// Reverse in place so index 0 is root.
	for i, j := 0, len(ancA)-1; i < j; i, j = i+1, j-1 {
		ancA[i], ancA[j] = ancA[j], ancA[i]
	}
	for i, j := 0, len(ancB)-1; i < j; i, j = i+1, j-1 {
		ancB[i], ancB[j] = ancB[j], ancB[i]
	}
	limit := len(ancA)
	if len(ancB) < limit {
		limit = len(ancB)
	}
	i := 0
	for i < limit && ancA[i] == ancB[i] {
		i++
	}
	if i == len(ancA) {
		return -1
	}
	if i == len(ancB) {
		return 1
	}
	sibA, sibB := ancA[i], ancB[i]
	for cur := sibA.NextSibling; cur != nil; cur = cur.NextSibling {
		if cur == sibB {
			return -1
		}
	}
	return 1
}

func (d *Document) noteSubtreeMutation(parent, child *Node) {
	if d == nil {
		return
	}
	d.treeSeq.Add(1)
	hitBase := false
	hitIframe := false
	hitSheet := parent != nil && parent.Element() && parent.Data == "style"
	if child != nil {
		for cur := child; cur != nil; {
			if cur.Element() {
				switch cur.Data {
				case "base":
					hitBase = true
				case "iframe":
					hitIframe = true
				case "style", "link":
					hitSheet = true
					if d.sheetCandidatesInit && cur.Namespace == NSHTML && parent != nil {
						if d.sheetCandidateSet == nil {
							d.sheetCandidateSet = make(map[*Node]struct{})
						}
						if _, ok := d.sheetCandidateSet[cur]; !ok {
							d.sheetCandidateSet[cur] = struct{}{}
							d.sheetCandidates = append(d.sheetCandidates, cur)
						}
						d.sheetCandidatesSorted = false
					}
				}
				if hitBase && hitSheet && hitIframe && !d.sheetCandidatesInit {
					break
				}
			}
			if cur.FirstChild != nil {
				cur = cur.FirstChild
				continue
			}
			for cur != nil && cur != child {
				if cur.NextSibling != nil {
					cur = cur.NextSibling
					break
				}
				cur = cur.Parent
			}
			if cur == child {
				break
			}
		}
	}
	if hitBase {
		d.baseSeq.Add(1)
	}
	if hitSheet {
		d.sheetSeq.Add(1)
	}
	if hitIframe {
		d.iframeSeq.Add(1)
	}
}

func (n *Node) MarkStyleDirty() {
	if n == nil {
		return
	}
	if n.Doc != nil && (n == &n.Doc.Node || n.Data == "html" || n.Data == "head" || n.Data == "body") {
		n.Doc.FullStyleDirty = true
		return
	}
	n.StyleDirty = true
	for p := n.Parent; p != nil; p = p.Parent {
		if p.ChildStyleDirty {
			break
		}
		p.ChildStyleDirty = true
	}
}

func (n *Node) MarkSiblingsAndSelfStyleDirty() {
	if n == nil {
		return
	}
	n.MarkStyleDirty()
	if n.Parent == nil {
		return
	}
	for prev := n.PrevSibling; prev != nil; prev = prev.PrevSibling {
		if prev.Element() {
			prev.MarkStyleDirty()
			break
		}
	}
	for next := n.NextSibling; next != nil; next = next.NextSibling {
		if next.Element() {
			next.MarkStyleDirty()
		}
	}
}

func (n *Node) MarkAutoDirectionAncestorsDirty() {
	for p := n; p != nil; p = p.Parent {
		if !p.Element() {
			continue
		}
		dir := strings.ToLower(strings.TrimSpace(p.GetAttribute("dir")))
		if dir == "auto" || (p.Data == "bdi" && dir == "") {
			p.MarkStyleDirty()
		}
	}
}

func (n *Node) ClearStyleDirty() {
	if n == nil || (!n.StyleDirty && !n.ChildStyleDirty) {
		return
	}
	n.StyleDirty = false
	n.ChildStyleDirty = false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.StyleDirty || c.ChildStyleDirty {
			c.ClearStyleDirty()
		}
	}
}

func (n *Node) InvalidateClassCache() {
	if n != nil {
		n.classValid = false
		n.classNames = nil
		n.MarkStyleDirty()
	}
}

func (n *Node) noteAttrMutation() {
	if n == nil {
		return
	}
	n.classValid = false
	n.MarkStyleDirty()
	if !n.Element() || n.Doc == nil {
		return
	}
	switch n.Data {
	case "base":
		n.Doc.baseSeq.Add(1)
	case "style", "link":
		n.Doc.sheetSeq.Add(1)
	}
}

func (d *Document) RegisterBeforeNodeRemovalCallback(callback func(parent, child *Node)) func() {
	if d == nil || callback == nil {
		return func() {}
	}
	d.removalCallbacksMu.Lock()
	if d.beforeNodeRemoval == nil {
		d.beforeNodeRemoval = make(map[uint64]func(parent, child *Node))
	}
	d.nextRemovalCallbackID++
	id := d.nextRemovalCallbackID
	d.beforeNodeRemoval[id] = callback
	d.removalCallbacksMu.Unlock()
	return func() {
		d.removalCallbacksMu.Lock()
		delete(d.beforeNodeRemoval, id)
		d.removalCallbacksMu.Unlock()
	}
}

func (d *Document) BeginAtomicMove() {
	if d != nil {
		d.atomicMoveSeq.Add(1)
	}
}

func (d *Document) EndAtomicMove() {
	if d != nil {
		d.atomicMoveSeq.Add(-1)
	}
}

func (d *Document) InAtomicMove() bool {
	return d != nil && d.atomicMoveSeq.Load() > 0
}

func (d *Document) runBeforeNodeRemoval(parent, child *Node) {
	if d == nil {
		return
	}
	d.removalCallbacksMu.RLock()
	callbacks := make([]func(parent, child *Node), 0, len(d.beforeNodeRemoval))
	for _, callback := range d.beforeNodeRemoval {
		callbacks = append(callbacks, callback)
	}
	d.removalCallbacksMu.RUnlock()
	for _, callback := range callbacks {
		callback(parent, child)
	}
}

func (d *Document) MarkQueryDirty() {
	d.qValid = false
}

func (d *Document) rebuildQueryIndex() {
	idm := make(map[string]*Node)
	tm := make(map[Atom][]*Node)
	sm := make(map[string][]*Node)
	cm := make(map[string][]*Node)
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Element() {
			if v := n.GetAttribute("id"); v != "" {
				if _, ok := idm[v]; !ok {
					idm[v] = n
				}
			}
			if n.DataAtom != AtomUnknown {
				tm[n.DataAtom] = append(tm[n.DataAtom], n)
			} else {
				sm[n.Data] = append(sm[n.Data], n)
			}
			if classes := n.ClassList(); len(classes) > 0 {
				if len(classes) == 1 {
					cm[classes[0]] = append(cm[classes[0]], n)
				} else {
					var prevBuf [8]string
					prev := prevBuf[:0]
					for _, c := range classes {
						dup := false
						for _, p := range prev {
							if p == c {
								dup = true
								break
							}
						}
						if !dup {
							prev = append(prev, c)
							cm[c] = append(cm[c], n)
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(&d.Node)
	d.idIdx = idm
	d.tagIdx = tm
	d.tagStrIdx = sm
	d.classIdx = cm
	d.qValid = true
}

func (d *Document) queryIntact() bool {
	return d.Node.Doc == d
}

func (d *Document) ensureQueryIndex() {
	if !d.qValid {
		d.rebuildQueryIndex()
	}
}

func NewDocument() *Document {
	doc := &Document{CharacterSet: "UTF-8"}
	doc.Node = Node{
		ID:          doc.allocID(),
		Type:        NodeDocument,
		Doc:         doc,
		CreationDoc: doc,
	}
	return doc
}

func (d *Document) allocID() NodeID {
	id := d.nextID
	d.nextID++
	return id
}

func (d *Document) AllocateNodeID() NodeID {
	return d.allocID()
}

func (d *Document) allocNode() *Node {
	if d.nodeSlabIdx >= len(d.nodeSlab) {
		slabSize := 32
		if d.nextID >= 256 {
			slabSize = 256
		} else if d.nextID >= 64 {
			slabSize = 128
		}
		d.nodeSlab = make([]Node, slabSize)
		d.nodeSlabIdx = 0
	}
	n := &d.nodeSlab[d.nodeSlabIdx]
	d.nodeSlabIdx++
	return n
}

func (d *Document) NewElement(tagName string) *Node {
	name := tagName
	if !d.IsXML {
		name = asciiLower(tagName)
	}
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeElement
	n.Data = name
	n.DataAtom = Lookup(name)
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) NewText(data string) *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeText
	n.DataContent = data
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) NewCDATASection(data string) *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeCDATASection
	n.DataContent = data
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) NewProcessingInstruction(target, data string) *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeProcessingInstruction
	n.Data = target
	n.DataContent = data
	n.Doc = d
	n.CreationDoc = d
	n.UpdatePIAttributesFromData()
	return n
}

func (d *Document) NewDocumentFragment() *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeDocumentFragment
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) NewComment(data string) *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeComment
	n.DataContent = data
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) NewDoctype(data string) *Node {
	n := d.allocNode()
	n.ID = d.allocID()
	n.Type = NodeDoctype
	n.DataContent = data
	n.Doc = d
	n.CreationDoc = d
	return n
}

func (d *Document) ElementsByClassName(class string) []*Node {
	want := SplitClassNames(class)
	if len(want) == 0 {
		return nil
	}
	if d.QuirksMode {
		return collectByClassFold(&d.Node, want)
	}
	if !d.queryIntact() {
		return collectByClass(&d.Node, want)
	}
	d.ensureQueryIndex()
	if len(want) == 1 {
		src := d.classIdx[want[0]]
		out := make([]*Node, len(src))
		copy(out, src)
		return out
	}
	var out []*Node
	for _, n := range d.classIdx[want[0]] {
		if ClassNamesMatch(n.ClassList(), want[1:]) {
			out = append(out, n)
		}
	}
	return out
}

func collectByClassFold(n *Node, want []string) []*Node {
	var result []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Element() && ClassNamesMatchFold(node.ClassList(), want) {
			result = append(result, node)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return result
}

func (n *Node) ElementsByClassName(class string) []*Node {
	want := SplitClassNames(class)
	if len(want) == 0 {
		return nil
	}
	fold := n.Doc != nil && n.Doc.QuirksMode
	if n.Doc != nil && n == &n.Doc.Node && !fold && n.Doc.queryIntact() {
		n.Doc.ensureQueryIndex()
		if len(want) == 1 {
			matches := n.Doc.classIdx[want[0]]
			if len(matches) == 0 {
				return nil
			}
			out := make([]*Node, len(matches))
			copy(out, matches)
			return out
		}
		smallest := n.Doc.classIdx[want[0]]
		if len(smallest) == 0 {
			return nil
		}
		for _, w := range want[1:] {
			b := n.Doc.classIdx[w]
			if len(b) == 0 {
				return nil
			}
			if len(b) < len(smallest) {
				smallest = b
			}
		}
		var out []*Node
		for _, node := range smallest {
			if ClassNamesMatch(node.ClassList(), want) {
				out = append(out, node)
			}
		}
		return out
	}
	var result []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Element() && len(node.Attr) > 0 {
			have := node.ClassList()
			if (fold && ClassNamesMatchFold(have, want)) || (!fold && ClassNamesMatch(have, want)) {
				result = append(result, node)
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c)
	}
	return result
}

func collectByClass(n *Node, want []string) []*Node {
	var result []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Element() && ClassNamesMatch(node.ClassList(), want) {
			result = append(result, node)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return result
}

func (d *Document) ElementByID(id string) *Node {
	if id == "" {
		return nil
	}
	if !d.queryIntact() {
		return findByID(&d.Node, id)
	}
	d.ensureQueryIndex()
	return d.idIdx[id]
}

func findByID(n *Node, id string) *Node {
	if n.Element() && n.GetAttribute("id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func (d *Document) DatalistOptions(input *Node) []string {
	if input == nil || input.Doc == nil {
		return nil
	}
	listID := input.GetAttribute("list")
	if listID == "" {
		return nil
	}
	dl := input.Doc.ElementByID(listID)
	if dl == nil || dl.Data != "datalist" {
		return nil
	}
	var options []string
	dl.Walk(func(n *Node) bool {
		if n.Element() && n.Data == "option" {
			if datalistOptionDisabled(n, dl) {
				return true
			}
			val := n.GetAttribute("value")
			if !n.HasAttribute("value") {
				val = strings.TrimSpace(n.TextContent())
			}
			if val != "" {
				options = append(options, val)
			}
		}
		return true
	})
	return options
}

func datalistOptionDisabled(option, datalist *Node) bool {
	if option == nil || option.HasAttribute("disabled") {
		return true
	}
	for parent := option.Parent; parent != nil && parent != datalist; parent = parent.Parent {
		if parent.Data == "optgroup" && parent.HasAttribute("disabled") {
			return true
		}
	}
	return false
}

func (n *Node) DatalistOptions() []string {
	if n == nil || n.Doc == nil {
		return nil
	}
	return n.Doc.DatalistOptions(n)
}

func (d *Document) ElementsByTagName(tag string) []*Node {
	var result []*Node
	collectByTag(&d.Node, tag, &result)
	return result
}

func collectByTag(n *Node, tag string, result *[]*Node) {
	if n.Element() {
		if matchesTagName(n, tag, n.Doc != nil && n.Doc.IsXML) {
			*result = append(*result, n)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectByTag(c, tag, result)
	}
}

func matchesTagName(node *Node, tag string, xmlDocument bool) bool {
	if node == nil || !node.Element() {
		return false
	}
	if tag == "*" {
		return true
	}
	if xmlDocument || node.Namespace != NSHTML {
		return node.Data == tag
	}
	return node.Data == asciiLower(tag)
}

type PropertyDefinition struct {
	Name         string
	Syntax       string
	Inherits     bool
	InitialValue string
}

func (d *Document) RegisterProperty(def PropertyDefinition) bool {
	d.propertiesMu.Lock()
	defer d.propertiesMu.Unlock()
	if d.properties == nil {
		d.properties = make(map[string]PropertyDefinition)
	}
	if _, exists := d.properties[def.Name]; exists {
		return false
	}
	d.properties[def.Name] = def
	return true
}

func (d *Document) GetProperty(name string) (PropertyDefinition, bool) {
	d.propertiesMu.RLock()
	defer d.propertiesMu.RUnlock()
	if d.properties == nil {
		return PropertyDefinition{}, false
	}
	def, ok := d.properties[name]
	return def, ok
}

func (d *Document) RegisteredProperties() map[string]PropertyDefinition {
	d.propertiesMu.RLock()
	defer d.propertiesMu.RUnlock()
	if len(d.properties) == 0 {
		return nil
	}
	out := make(map[string]PropertyDefinition, len(d.properties))
	for k, v := range d.properties {
		out[k] = v
	}
	return out
}
