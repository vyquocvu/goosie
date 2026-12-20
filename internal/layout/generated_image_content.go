package layout

import (
	"image"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

const maxGeneratedImageBoxes = 16384

func (a *Arena) generatedImageParts(raw string) []style.GeneratedImagePart {
	if parts, ok := a.generatedParts[raw]; ok {
		return parts
	}
	parts, _ := style.ParseGeneratedImageContent(raw)
	if a.generatedParts == nil {
		a.generatedParts = make(map[string][]style.GeneratedImagePart)
	}
	a.generatedParts[raw] = parts
	return parts
}

func (a *Arena) availableGeneratedImage(raw string) image.Image {
	if a.generatedBoxes >= maxGeneratedImageBoxes || raw == "" {
		return nil
	}
	return a.generatedImages[raw]
}

func (a *Arena) buildGeneratedImageContent(doc *dom.Document, id ObjectID, host dom.NodeID, kind BoxKind, ps *style.ComputedStyle, parts []style.GeneratedImagePart) {
	hasImages := false
	var allText strings.Builder
	for _, part := range parts {
		if a.availableGeneratedImage(part.URL) != nil {
			hasImages = true
		}
		allText.WriteString(part.Text)
	}
	if !hasImages {
		a.Get(id).Node = doc.NewText(allText.String())
		return
	}
	a.Get(id).Node = &dom.Node{Type: dom.NodeElement, Data: "span"}
	partKind := BoxKindGeneratedBeforeItem
	if kind == BoxKindPseudoAfter {
		partKind = BoxKindGeneratedAfterItem
	}
	childStyle := style.GeneratedInlineStyle(ps)
	var text strings.Builder
	ordinal := uint16(0)
	appendNode := func(n *dom.Node) ObjectID {
		kid, obj := a.Alloc()
		ordinal++
		a.setKey(kid, NewBoxKey(uint32(host), partKind, ordinal))
		obj.Node, obj.Style = n, childStyle
		a.Link(id, kid)
		return kid
	}
	flushText := func() {
		if text.Len() != 0 {
			appendNode(doc.NewText(text.String()))
			text.Reset()
		}
	}
	for _, part := range parts {
		src := a.availableGeneratedImage(part.URL)
		if src == nil {
			text.WriteString(part.Text)
			continue
		}
		flushText()
		kid := appendNode(&dom.Node{Type: dom.NodeElement, Data: "img"})
		o := a.Get(kid)
		o.Image, o.GeneratedImage = src, true
		a.generatedBoxes++
	}
	flushText()
}
