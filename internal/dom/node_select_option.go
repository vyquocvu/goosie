package dom

import (
	"strconv"
	"strings"
)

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
