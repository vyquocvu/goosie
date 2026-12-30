package browser

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/perms"
)

func InferContentTypeByPath(contentType, urlPath string) string {
	if contentType != "" && contentType != "text/html" && contentType != "text/plain" {
		return contentType
	}
	ext := strings.ToLower(urlPath)
	switch {
	case strings.HasSuffix(ext, ".xhtml") || strings.HasSuffix(ext, ".xht"):
		return "application/xhtml+xml"
	case strings.HasSuffix(ext, ".xml"):
		return "application/xml"
	case strings.HasSuffix(ext, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(ext, ".html") || strings.HasSuffix(ext, ".htm"):
		if contentType == "" {
			return "text/html"
		}
	}
	return contentType
}

type DocumentParseKind uint8

const (
	DocumentParseHTML DocumentParseKind = iota
	DocumentParseXML
	DocumentParseText
)

func KindForContentType(contentType string) DocumentParseKind {
	switch contentType {
	case "", "text/html":
		return DocumentParseHTML
	case "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml":
		return DocumentParseXML
	default:
		return DocumentParseText
	}
}

func IsXMLDocumentContentType(contentType string) bool {
	return KindForContentType(contentType) == DocumentParseXML
}

func CharsetForLabel(normalized, label string, isoUpper bool) string {
	if normalized != "" {
		return normalized
	}
	if strings.EqualFold(label, "utf-8") {
		return "UTF-8"
	}
	if isoUpper && strings.HasPrefix(strings.ToLower(label), "iso-8859-") {
		return strings.ToUpper(label)
	}
	return label
}

func IframeFormTargetAllowed(formURL *url.URL, base string) bool {
	if formURL.Scheme != "http" && formURL.Scheme != "https" {
		return false
	}
	return perms.NormalizeOrigin(formURL.String()) == perms.NormalizeOrigin(base)
}

func ResolveHref(base, href string) string {
	if base == "" {
		return href
	}
	b, err := url.Parse(base)
	if err != nil {
		return href
	}
	r, err := url.Parse(href)
	if err != nil {
		return href
	}
	return b.ResolveReference(r).String()
}

func ParseXMLDocumentForgiving(text, contentType string, limits dom.ParseLimits) *dom.Document {
	doc, err := js.ParseXMLDocumentBounded(text, contentType, limits)
	if err != nil || doc == nil {
		doc = dom.NewDocument()
		doc.IsXML = true
		doc.ContentType = contentType
	}
	return doc
}

func DocumentParseLimits(nodes, depth, attributes, attributeBytes int) dom.ParseLimits {
	return dom.ParseLimits{
		Nodes:          nodes,
		Depth:          depth,
		Attributes:     attributes,
		AttributeBytes: attributeBytes,
	}
}
