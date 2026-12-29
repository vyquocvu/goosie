package dom

import "strings"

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
