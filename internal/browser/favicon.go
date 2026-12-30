package browser

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

func FaviconURLFor(doc *dom.Node, pageURL string) string {
	return FindFaviconLink(doc, pageURL)
}

func FindFaviconLink(root *dom.Node, baseURL string) string {
	if root == nil {
		return ""
	}
	var standard, apple string
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if n == nil {
			return
		}
		if standard == "" && strings.EqualFold(n.Data, "link") {
			var rel, href string
			for _, attr := range n.Attr {
				switch {
				case strings.EqualFold(attr.Name, "rel"):
					rel = attr.Value
				case strings.EqualFold(attr.Name, "href"):
					href = strings.TrimSpace(attr.Value)
				}
			}
			if href != "" {
				if isStandardIconRel(rel) {
					standard = href
				} else if apple == "" && isAppleIconRel(rel) {
					apple = href
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)

	href := standard
	if href == "" {
		href = apple
	}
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

func isStandardIconRel(rel string) bool {
	for _, tok := range strings.Fields(strings.ToLower(rel)) {
		if tok == "icon" {
			return true
		}
	}
	return false
}

func isAppleIconRel(rel string) bool {
	for _, tok := range strings.Fields(strings.ToLower(rel)) {
		switch tok {
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			return true
		}
	}
	return false
}
