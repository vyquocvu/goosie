package browser

import "github.com/vyquocvu/goosie/internal/dom"

type XMLDocumentBuildDeps struct {
	IsXML        bool
	ContentType  string
	Build        func() *dom.Document
	CharsetLabel func() string
}

func ExecuteBuildXMLDocument(deps XMLDocumentBuildDeps) *dom.Document {
	if !deps.IsXML {
		return nil
	}
	doc := deps.Build()
	if cs := deps.CharsetLabel(); cs != "" {
		doc.CharacterSet = cs
	}
	if doc.ContentType == "" {
		doc.ContentType = deps.ContentType
	}
	return doc
}
