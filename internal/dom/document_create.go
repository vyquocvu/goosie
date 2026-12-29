package dom

import "strings"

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
