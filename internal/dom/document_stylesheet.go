package dom

import "strings"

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
