package browser

import (
	"bytes"
	"context"
	"fmt"
	"mime"
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/perms"
)

type IframeFetchDeps struct {
	Client            net.HTTP
	CSP               *js.CSPPolicy
	DocumentURL       string
	Guard             func(base string) context.Context
	MaxDocumentBytes  int
	Limits            dom.ParseLimits
	SniffCharset      func([]byte) string
	NormalizeEncoding func(string) string
}

func FetchIframeDocument(deps IframeFetchDeps, base, source string) (*dom.Document, error) {
	if deps.Client == nil {
		return nil, fmt.Errorf("goosie: iframe transport unavailable")
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	reference, err := url.Parse(source)
	if err != nil {
		return nil, err
	}
	frameURL := baseURL.ResolveReference(reference)
	if frameURL.Scheme != "http" && frameURL.Scheme != "https" {
		return nil, fmt.Errorf("iframe source must use HTTP(S)")
	}
	if !deps.CSP.AllowsFrame(frameURL.String(), deps.DocumentURL) {
		return nil, CSPBlockedError("iframe")
	}
	if perms.NormalizeOrigin(frameURL.String()) != perms.NormalizeOrigin(base) {
		return nil, fmt.Errorf("goosie: cross-origin iframe document access is not available")
	}
	frameResponse, err := deps.Client.Get(deps.Guard(base), frameURL.String())
	if err != nil {
		return nil, err
	}
	if frameResponse.StatusCode < 200 || frameResponse.StatusCode >= 400 {
		return nil, fmt.Errorf("iframe response status %d", frameResponse.StatusCode)
	}
	text, encoding, _ := frameResponse.TextWithEncoding()
	if len(text) > deps.MaxDocumentBytes {
		return nil, fmt.Errorf("iframe document exceeds the engine byte limit after decoding")
	}
	contentType, _, _ := mime.ParseMediaType(frameResponse.Headers["Content-Type"])
	contentType = InferContentTypeByPath(contentType, frameURL.Path)
	var frameDoc *dom.Document
	limits := deps.Limits
	switch KindForContentType(contentType) {
	case DocumentParseHTML:
		frameDoc, err = dom.ParseBounded(text, limits)
		if frameDoc != nil {
			frameDoc.ContentType = "text/html"
		}
	case DocumentParseXML:
		frameDoc = ParseXMLDocumentForgiving(text, contentType, limits)
	default:
		frameDoc = MakeTextDocument(text)
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if frameDoc != nil {
		label := encoding
		ct := ""
		if frameResponse.Headers != nil {
			ct = frameResponse.Headers["Content-Type"]
		}
		if !strings.Contains(strings.ToLower(ct), "charset=") {
			if sniffed := deps.SniffCharset(frameResponse.Body); sniffed != "" {
				label = sniffed
			}
		}
		if cs := CharsetForLabel(deps.NormalizeEncoding(label), label, true); cs != "" {
			frameDoc.CharacterSet = cs
		}
	}
	if frameDoc.ContentType == "" {
		frameDoc.ContentType = contentType
	}
	if frameResponse.Headers != nil {
		frameDoc.ContentLanguage = frameResponse.Headers["Content-Language"]
	}
	return frameDoc, nil
}

func SubmitIframeForm(deps IframeFetchDeps, base, target, contentType string, body []byte) (*dom.Document, error) {
	if deps.Client == nil {
		return nil, fmt.Errorf("goosie: iframe form transport unavailable")
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	reference, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	formURL := baseURL.ResolveReference(reference)
	if !IframeFormTargetAllowed(formURL, base) {
		return nil, fmt.Errorf("goosie: cross-origin iframe form submission is not available")
	}
	if !deps.CSP.AllowsFrame(formURL.String(), deps.DocumentURL) {
		return nil, CSPBlockedError("iframe form")
	}
	formResponse, err := deps.Client.Post(deps.Guard(base), formURL.String(), contentType, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if formResponse.StatusCode < 200 || formResponse.StatusCode >= 400 {
		return nil, fmt.Errorf("iframe form response status %d", formResponse.StatusCode)
	}
	if formResponse.URL != "" && perms.NormalizeOrigin(formResponse.URL) != perms.NormalizeOrigin(base) {
		return nil, fmt.Errorf("goosie: iframe form redirect is outside the local origin")
	}
	text, encoding, _ := formResponse.TextWithEncoding()
	if len(text) > deps.MaxDocumentBytes {
		return nil, fmt.Errorf("iframe form response exceeds the engine byte limit after decoding")
	}
	responseType, _, _ := mime.ParseMediaType(formResponse.Headers["Content-Type"])
	var frameDoc *dom.Document
	if responseType == "" || responseType == "text/html" {
		frameDoc, err = dom.ParseBounded(text, deps.Limits)
	} else {
		frameDoc = MakeTextDocument(text)
	}
	if err != nil {
		return nil, err
	}
	frameDoc.CharacterSet = CharsetForLabel("", encoding, true)
	if frameDoc.ContentType == "" {
		frameDoc.ContentType = responseType
	}
	if formResponse.Headers != nil {
		frameDoc.ContentLanguage = formResponse.Headers["Content-Language"]
	}
	return frameDoc, nil
}
