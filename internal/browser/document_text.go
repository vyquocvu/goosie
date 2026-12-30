package browser

import (
	"html"
	"mime"
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
)

func TextualDocument(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch mediaType {
	case "", "text/html", "application/xhtml+xml":
		return false
	case "application/json", "application/xml", "application/javascript",
		"application/x-javascript", "application/ecmascript":
		return true
	}
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	return strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml")
}

func TextDocumentHTML(text string) string {
	return "<!doctype html><html><head></head><body><pre>" + html.EscapeString(text) + "</pre></body></html>"
}

func IsHTTPURL(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

const maxTabTitleRunes = 160

func DocumentTitle(doc *dom.Document) string {
	if doc == nil {
		return ""
	}
	for _, node := range doc.ElementsByTagName("title") {
		title := strings.Join(strings.Fields(node.TextContent()), " ")
		if title == "" {
			continue
		}
		if r := []rune(title); len(r) > maxTabTitleRunes {
			title = string(r[:maxTabTitleRunes-1]) + "…"
		}
		return title
	}
	return ""
}

func FindManifestLink(root *dom.Node, baseURL string) string {
	if root == nil {
		return ""
	}
	var href string
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if href != "" || n == nil {
			return
		}
		if strings.EqualFold(n.Data, "link") {
			isManifest := false
			linkHref := ""
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Name, "rel") {
					for _, val := range strings.Fields(attr.Value) {
						if strings.EqualFold(val, "manifest") {
							isManifest = true
						}
					}
				} else if strings.EqualFold(attr.Name, "href") {
					linkHref = strings.TrimSpace(attr.Value)
				}
			}
			if isManifest && linkHref != "" {
				href = linkHref
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	if href == "" {
		return ""
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return href
	}
	ref, err := url.Parse(href)
	if err != nil {
		return href
	}
	return base.ResolveReference(ref).String()
}

func DocumentDeviceViewport(viewportW, viewportH int, scale float32) frame.Size {
	return frame.Size{
		W: int32(float64(viewportW)*float64(scale) + 0.5),
		H: int32(float64(viewportH)*float64(scale) + 0.5),
	}
}

func AnchorFragment(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return u.Fragment
}
