package dom

import "strings"

var blockLevelTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true,
	"center": true, "details": true, "dialog": true, "dir": true,
	"div": true, "dl": true, "fieldset": true, "figcaption": true,
	"figure": true, "footer": true, "header": true, "hgroup": true,
	"main": true, "menu": true, "nav": true, "ol": true, "search": true,
	"section": true, "summary": true, "ul": true,
}

var headingTags = map[string]bool{
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

var formattingStartTags = map[string]bool{
	"a": true, "b": true, "big": true, "code": true, "em": true,
	"font": true, "i": true, "nobr": true, "s": true, "small": true,
	"strike": true, "strong": true, "tt": true, "u": true,
}

func (tb *treeBuilder) handleInitial(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			return false
		}
		tb.quirksMode = true
		tb.doc.QuirksMode = true
	case tokenComment:
		if !tb.allowNode(&tb.doc.Node) {
			return false
		}
		n := tb.doc.NewComment(data)
		tb.doc.Node.AppendChild(n)
		return false
	case tokenProcessingInstruction:
		tb.appendDocumentProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		if !tb.allowNode(&tb.doc.Node) {
			return false
		}
		dt := tb.doc.NewDoctype(data)
		ids := parseDoctypeIdentifiers(data)
		dt.DoctypeName, dt.PublicID, dt.SystemID = ids.name, ids.publicID, ids.systemID
		if tb.htmlElem != nil && tb.htmlElem.Parent == &tb.doc.Node {
			tb.doc.Node.InsertBefore(dt, tb.htmlElem)
		} else {
			tb.doc.Node.AppendChild(dt)
		}
		tb.doc.DocType = dt
		tb.quirksMode, tb.doc.LimitedQuirksMode = doctypeModes(data)
		tb.doc.QuirksMode = tb.quirksMode
		tb.mode = modeBeforeHTML
		return false
	case tokenStartTag:
		tb.quirksMode = true
		tb.doc.QuirksMode = true
		tb.mode = modeBeforeHTML
		return true
	case tokenEndTag:
		tb.quirksMode = true
		tb.doc.QuirksMode = true
		tb.mode = modeBeforeHTML
		return true
	}
	tb.mode = modeBeforeHTML
	return true
}

func (tb *treeBuilder) handleBeforeHTML(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenDoctype:
		return false
	case tokenComment:
		if !tb.allowNode(&tb.doc.Node) {
			return false
		}
		n := tb.doc.NewComment(data)
		tb.doc.Node.AppendChild(n)
		return false
	case tokenProcessingInstruction:
		tb.appendDocumentProcessingInstruction(tag, data)
		return false
	case tokenChars:
		if !hasNonSpace(data) {
			return false
		}
	case tokenStartTag:
		if tag == "html" {
			if tb.htmlElem == nil {
				tb.insertElement("html", attrs, false)
			} else {
				tb.mergeAttrs(tb.htmlElem, attrs)
			}
			tb.mode = modeBeforeHead
			return false
		}
	case tokenEndTag:
		switch tag {
		case "head", "body", "html", "br", "p":
			if tb.htmlElem == nil {
				tb.insertElement("html", nil, false)
			}
			tb.mode = modeBeforeHead
			return true
		default:
			return false
		}
	}
	if tb.htmlElem == nil {
		tb.insertElement("html", nil, false)
	}
	tb.mode = modeBeforeHead
	return true
}

func (tb *treeBuilder) handleBeforeHead(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			return false
		}
	case tokenComment:
		tb.insertComment(data)
		return false
	case tokenProcessingInstruction:
		tb.insertProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		return false
	case tokenStartTag:
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		if tag == "head" {
			tb.insertElement("head", attrs, false)
			tb.mode = modeInHead
			return false
		}
	case tokenEndTag:
		switch tag {
		case "head", "body", "html", "br", "p":
		default:
			return false
		}
	}
	tb.insertElement("head", nil, false)
	tb.mode = modeInHead
	return true
}

func (tb *treeBuilder) handleInHead(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			tb.insertText(data)
			return false
		}
	case tokenComment:
		tb.insertComment(data)
		return false
	case tokenProcessingInstruction:
		tb.insertProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		return false
	case tokenStartTag:
		switch tag {
		case "html":
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		case "meta":
			n := tb.insertElement("meta", attrs, true)
			tb.setDocumentEncodingFromMeta(n)
			return false
		case "title":
			tb.insertElement("title", attrs, false)
			tb.prevMode = tb.mode
			tb.mode = modeText
			return false
		case "style":
			tb.insertElement("style", attrs, false)
			tb.prevMode = tb.mode
			tb.mode = modeText
			return false
		case "script":
			tb.insertElement("script", attrs, false)
			tb.prevMode = tb.mode
			tb.mode = modeText
			return false
		case "noframes":
			tb.insertElement("noframes", attrs, false)
			tb.prevMode = tb.mode
			tb.mode = modeText
			return false
		case "base", "link":
			tb.insertElement(tag, attrs, true)
			return false
		case "noscript":
			tb.insertElement("noscript", attrs, false)
			if tb.scriptingEnabled {
				tb.prevMode = tb.mode
				tb.mode = modeText
			} else {
				tb.mode = modeInHeadNoscript
			}
			return false
		case "template":
			tb.insertTemplateElement(attrs, false)
			tb.pushMarker()
			tb.templateStack = append(tb.templateStack, modeInTemplate)
			tb.mode = modeInTemplate
			return false
		case "head":
			return false
		}
	case tokenEndTag:
		if tag == "head" {
			tb.pop()
			tb.mode = modeAfterHead
			return false
		}
		switch tag {
		case "body", "html", "br":
		case "template":
			if tb.hasOpenTag("template") {
				var templateElem *Node
				for i := len(tb.openStack) - 1; i >= 0; i-- {
					if tb.openStack[i].Data == "template" {
						templateElem = tb.openStack[i]
						break
					}
				}
				tb.generateImpliedEndTags()
				tb.popUntil("template")
				tb.clearActiveFormattingToMarker()
				if len(tb.templateStack) > 0 {
					tb.templateStack = tb.templateStack[:len(tb.templateStack)-1]
				}
				if templateElem != nil {
					host := templateElem.Parent
					isShadowTemplate := false
					if host != nil && host.ShadowRoot != nil {
						for _, a := range templateElem.Attr {
							if strings.EqualFold(a.Name, "shadowrootmode") || strings.EqualFold(a.Name, "shadowroot") {
								isShadowTemplate = true
								break
							}
						}
						if isShadowTemplate {
							content := templateElem.TemplateContent()
							for child := content.FirstChild; child != nil; {
								next := child.NextSibling
								content.RemoveChild(child)
								host.ShadowRoot.AppendChild(child)
								child = next
							}
							host.RemoveChild(templateElem)
						}
					}
					if !isShadowTemplate {
						templateElem.TemplateContent()
					}
				}
				tb.resetInsertionMode()
			}
			return false
		default:
			return false
		}
	}
	tb.pop()
	tb.mode = modeAfterHead
	return true
}

func (tb *treeBuilder) handleInHeadNoscript(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenDoctype:
		return false
	case tokenStartTag:
		if tag == "html" {
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		}
		if tag == "noscript" {
			return false
		}
		if tag == "head" {
			return false
		}
		if tag == "basefont" || tag == "bgsound" || tag == "link" || tag == "meta" || tag == "noframes" || tag == "style" {
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		}
	case tokenEndTag:
		if tag == "noscript" {
			tb.pop()
			tb.mode = modeInHead
			return false
		}
		if tag == "br" {
		} else {
			return false
		}
	case tokenChars:
		if !hasNonSpace(data) {
			return tb.handleInHead(tokenType, tag, attrs, selfClose, data)
		}
	}
	tb.pop()
	tb.mode = modeInHead
	return true
}

func (tb *treeBuilder) handleAfterHead(tokenType int, tag string, attrs []Attribute, selfClose bool, data string) bool {
	switch tokenType {
	case tokenChars:
		if !hasNonSpace(data) {
			tb.insertText(data)
			return false
		}
	case tokenComment:
		tb.insertComment(data)
		return false
	case tokenProcessingInstruction:
		tb.insertProcessingInstruction(tag, data)
		return false
	case tokenDoctype:
		return false
	case tokenStartTag:
		switch tag {
		case "html":
			return tb.handleInBody(tokenType, tag, attrs, selfClose, data)
		case "body":
			tb.insertElement("body", attrs, false)
			tb.mode = modeInBody
			return false
		case "frameset":
			tb.insertElement("frameset", attrs, false)
			tb.mode = modeInFrameset
			return false
		case "head":
			return false
		}
	case tokenEndTag:
		switch tag {
		case "body", "html", "br", "p":
		default:
			return false
		}
	}
	tb.insertElement("body", nil, false)
	tb.mode = modeInBody
	return true
}
