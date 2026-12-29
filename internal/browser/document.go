package browser

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

func DocumentCSP(resp *net.Response) *js.CSPPolicy {
	if resp == nil {
		return nil
	}
	var policies []*js.CSPPolicy
	for _, header := range responseHeaderValues(resp, "Content-Security-Policy") {
		if strings.TrimSpace(header) != "" {
			policies = append(policies, js.ParseCSP(header))
		}
	}
	return js.ComposeCSP(policies...)
}

func responseHeaderValues(resp *net.Response, name string) []string {
	for key, values := range resp.HeaderValues {
		if strings.EqualFold(key, name) {
			return values
		}
	}
	for key, value := range resp.Headers {
		if strings.EqualFold(key, name) && value != "" {
			return []string{value}
		}
	}
	return nil
}

func MakeTextDocument(text string) *dom.Document {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	doc := dom.NewDocument()
	html := doc.NewElement("html")
	head := doc.NewElement("head")
	body := doc.NewElement("body")
	pre := doc.NewElement("pre")
	pre.AppendChild(doc.NewText(text))
	body.AppendChild(pre)
	html.AppendChild(head)
	html.AppendChild(body)
	doc.Node.AppendChild(html)
	doc.HTML, doc.Head, doc.Body = html, head, body
	doc.ContentType = "text/plain"
	return doc
}
