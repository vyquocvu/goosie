package js

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"golang.org/x/net/html/charset"
)

func (r *Runtime) documentURL() *url.URL {
	if r.locURL != nil {
		return r.locURL
	}
	if u, err := url.Parse(r.opts.URL); err == nil {
		return u
	}
	return nil
}

func (r *Runtime) iframeFrameForDocument(node *dom.Node) *dom.Node {
	if node == nil {
		return nil
	}
	if node.Type != dom.NodeDocument {
		if node.Doc == nil {
			return nil
		}
		node = &node.Doc.Node
	}
	for frame, doc := range r.iframeDocuments {
		if doc != nil && &doc.Node == node {
			return frame
		}
	}
	return nil
}

func (r *Runtime) documentURLForNode(node *dom.Node) *url.URL {
	if node == nil || node.Doc == nil {
		return r.documentURL()
	}
	owner, frame := r.browsingContextForDocument(node.Doc)
	if owner == nil {
		if parsed := r.detachedDocumentURLs[node.Doc]; parsed != nil {
			copyURL := *parsed
			return &copyURL
		}
		return r.documentURL()
	}
	if frame == nil {
		return owner.documentURL()
	}
	if child := owner.iframeChildRuntimes[frame]; child != nil {
		return child.documentURL()
	}
	location := owner.iframeLocations[frame]
	if location == "" {
		location = "about:blank"
	}
	parsed, err := url.Parse(location)
	if err != nil {
		return nil
	}
	return parsed
}

func (r *Runtime) documentBaseURLForNode(node *dom.Node) *url.URL {
	if node == nil || node.Doc == nil || node.Doc == r.domDoc {
		return r.documentBaseURL()
	}
	owner, frame := r.browsingContextForDocument(node.Doc)
	if owner == nil {
		return baseURLForDocument(node.Doc, r.documentURLForNode(node))
	}
	if frame == nil {
		return owner.documentBaseURL()
	}
	if child := owner.iframeChildRuntimes[frame]; child != nil {
		return child.documentBaseURL()
	}
	if frame.HasAttribute("srcdoc") {
		return owner.documentBaseURLForNode(frame)
	}
	return baseURLForDocument(node.Doc, r.documentURLForNode(node))
}

func (r *Runtime) documentBaseURL() *url.URL {
	doc := r.domDoc
	docURL := r.documentURL()
	if doc == nil || docURL == nil {
		return docURL
	}
	key := docURL.String()
	baseSeq := doc.BaseSeq()
	r.mu.Lock()
	if r.baseURLCacheOK && r.baseURLCacheDoc == doc && r.baseURLCacheKey == key && r.baseURLCacheMut == baseSeq {
		cached := r.baseURLCache
		r.mu.Unlock()
		return cached
	}
	r.mu.Unlock()
	resolved := baseURLForDocument(doc, docURL)
	r.mu.Lock()
	if r.domDoc == doc && doc.BaseSeq() == baseSeq {
		r.baseURLCache = resolved
		r.baseURLCacheDoc = doc
		r.baseURLCacheKey = key
		r.baseURLCacheMut = baseSeq
		r.baseURLCacheOK = true
	}
	r.mu.Unlock()
	return resolved
}

func baseURLForDocument(doc *dom.Document, documentURL *url.URL) *url.URL {
	if documentURL == nil || doc == nil {
		return documentURL
	}
	var baseHref string
	for cur := doc.Node.FirstChild; cur != nil; {
		if cur.Element() && cur.Namespace == dom.NSHTML && cur.Data == "base" && cur.HasAttribute("href") {
			baseHref = cur.GetAttribute("href")
			break
		}
		if cur.FirstChild != nil {
			cur = cur.FirstChild
			continue
		}
		for cur != nil && cur != &doc.Node {
			if cur.NextSibling != nil {
				cur = cur.NextSibling
				break
			}
			cur = cur.Parent
		}
		if cur == &doc.Node {
			break
		}
	}
	if baseHref == "" {
		return documentURL
	}
	ref, err := url.Parse(strings.Trim(baseHref, " \t\n\r\f"))
	if err != nil {
		return documentURL
	}
	return documentURL.ResolveReference(ref)
}

func (r *Runtime) resolveURLString(raw string) string {
	if href, _, ok := r.resolveURL(raw); ok {
		return href
	}
	return raw
}

func (r *Runtime) resolveURL(raw string) (href string, u *url.URL, ok bool) {
	return r.resolveURLAgainst(raw, r.documentBaseURL(), "UTF-8")
}

func (r *Runtime) resolveURLForNode(raw string, node *dom.Node) (href string, u *url.URL, ok bool) {
	encoding := "UTF-8"
	if node != nil && node.Doc != nil && node.Doc.CharacterSet != "" {
		encoding = node.Doc.CharacterSet
	}
	return r.resolveURLAgainst(raw, r.documentBaseURLForNode(node), encoding)
}

func (r *Runtime) resolveURLAgainst(raw string, base *url.URL, encoding string) (href string, u *url.URL, ok bool) {
	raw = strings.ReplaceAll(raw, "\t", "")
	raw = strings.ReplaceAll(raw, "\n", "")
	raw = strings.ReplaceAll(raw, "\r", "")
	raw = strings.Trim(raw, " \t\n\r\f")
	if base == nil {
		return raw, nil, false
	}
	if raw == "" {
		return canonicalURLStringWithEncoding(base, encoding), base, true
	}
	ref, err := url.Parse(raw)
	if err != nil {
		if strings.Contains(err.Error(), "first path segment in URL cannot contain colon") {
			ref, err = url.Parse("./" + raw)
		}
		if err != nil {
			return raw, nil, false
		}
	}
	resolved := base.ResolveReference(ref)
	resolved.Host = strings.ToLower(resolved.Host)
	resolved.RawQuery = percentEncodeURLQueryWithEncoding(resolved.RawQuery, encoding)
	return canonicalURLStringWithEncoding(resolved, encoding), resolved, true
}

func canonicalURLString(u *url.URL) string {
	return canonicalURLStringWithEncoding(u, "UTF-8")
}

func canonicalURLStringWithEncoding(u *url.URL, encoding string) string {
	if u == nil {
		return ""
	}
	if u.Opaque != "" {
		if u.ForceQuery || u.RawQuery != "" {
			return u.Scheme + ":" + u.Opaque + "?" + percentEncodeURLQueryWithEncoding(u.RawQuery, encoding)
		}
		return u.Scheme + ":" + u.Opaque
	}
	copy := *u
	if u.Path != "" {
		path := u.RawPath
		if path == "" {
			path = u.Path
		}
		copy.RawPath = percentEncodeURLPath(path)
	}
	if u.RawQuery != "" {
		copy.RawQuery = percentEncodeURLQueryWithEncoding(u.RawQuery, encoding)
	}
	return copy.String()
}

func percentEncodeURLPath(path string) string {
	const hex = "0123456789ABCDEF"
	var out strings.Builder
	for i := 0; i < len(path); i++ {
		b := path[i]
		if b == '%' && i+2 < len(path) && isHexByte(path[i+1]) && isHexByte(path[i+2]) {
			out.WriteString(path[i : i+3])
			i += 2
			continue
		}
		if b <= 0x20 || b >= 0x7f || b == '"' || b == '#' || b == '<' || b == '>' ||
			b == '?' || b == '^' || b == '`' || b == '{' || b == '}' {
			out.WriteByte('%')
			out.WriteByte(hex[b>>4])
			out.WriteByte(hex[b&0x0f])
			continue
		}
		out.WriteByte(b)
	}
	return out.String()
}

func isHexByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}

func percentEncodeURLQuery(query string) string {
	return percentEncodeURLQueryWithEncoding(query, "UTF-8")
}

func percentEncodeURLQueryWithEncoding(query, label string) string {
	const hex = "0123456789ABCDEF"
	if !strings.EqualFold(label, "UTF-8") {
		if encoding, _ := charset.Lookup(label); encoding != nil {
			if encoded, err := encoding.NewEncoder().Bytes([]byte(query)); err == nil {
				query = string(encoded)
			}
		}
	}
	var out strings.Builder
	for i := 0; i < len(query); i++ {
		b := query[i]
		if b <= 0x20 || b >= 0x7f || b == '"' || b == '#' || b == '<' || b == '>' {
			out.WriteByte('%')
			out.WriteByte(hex[b>>4])
			out.WriteByte(hex[b&0x0f])
			continue
		}
		out.WriteByte(b)
	}
	return out.String()
}

func urlPart(u *url.URL, part string) string {
	if u == nil {
		if part == "protocol" {
			return ":"
		}
		return ""
	}
	switch part {
	case "protocol":
		return u.Scheme + ":"
	case "hostname":
		return strings.ToLower(u.Hostname())
	case "host":
		return strings.ToLower(u.Host)
	case "username":
		if u.User != nil {
			userinfo := u.User.String()
			username, _, _ := strings.Cut(userinfo, ":")
			return username
		}
		return ""
	case "password":
		if u.User != nil {
			userinfo := u.User.String()
			_, password, hasPassword := strings.Cut(userinfo, ":")
			if hasPassword {
				return password
			}
		}
		return ""
	case "port":
		return u.Port()
	case "pathname":
		if u.Opaque != "" {
			return u.Opaque
		}
		return u.EscapedPath()
	case "search":
		if u.RawQuery != "" {
			return "?" + u.RawQuery
		}
		if u.ForceQuery {
			return "?"
		}
		return ""
	case "hash":
		if u.Fragment != "" || u.RawFragment != "" {
			return "#" + u.EscapedFragment()
		}
		return ""
	case "origin":
		switch u.Scheme {
		case "http", "https":
			return u.Scheme + "://" + strings.ToLower(u.Host)
		}
		return "null"
	}
	return ""
}

func (r *Runtime) anchorURL(node *dom.Node) (*url.URL, bool) {
	if node == nil || !node.HasAttribute("href") {
		return nil, false
	}
	_, u, ok := r.resolveURLForNode(node.GetAttribute("href"), node)
	return u, ok
}

func (r *Runtime) setAnchorURLPart(node *dom.Node, part, value string) {
	base := r.documentBaseURLForNode(node)
	if base == nil {
		return
	}
	u := base
	if node.HasAttribute("href") {
		raw := strings.Trim(node.GetAttribute("href"), " \t\n\r\f")
		if raw != "" {
			ref, err := url.Parse(raw)
			if err != nil {
				return
			}
			u = base.ResolveReference(ref)
		}
	}
	if u.Opaque != "" {
		return
	}
	switch part {
	case "protocol":
		scheme := strings.ToLower(strings.TrimSuffix(value, ":"))
		if scheme == "" {
			return
		}
		u.Scheme = scheme
	case "host":
		if value == "" {
			return
		}
		u.Host = strings.ToLower(value)
	case "hostname":
		if value == "" {
			return
		}
		host := strings.ToLower(value)
		if port := u.Port(); port != "" {
			host += ":" + port
		}
		u.Host = host
	case "port":
		host := strings.ToLower(u.Hostname())
		if value != "" {
			host += ":" + value
		}
		u.Host = host
	case "username", "password":
		if u.Host == "" {
			return
		}
		username, password, hasPassword := "", "", false
		if u.User != nil {
			username = u.User.Username()
			password, hasPassword = u.User.Password()
		}
		if part == "username" {
			username = value
		} else {
			password = value
			hasPassword = true
		}
		if hasPassword {
			u.User = url.UserPassword(username, password)
		} else {
			u.User = url.User(username)
		}
	case "pathname":
		if u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "file" {
			if !strings.HasPrefix(value, "/") {
				value = "/" + value
			}
		}
		u.Path = value
		u.RawPath = ""
	case "search":
		u.RawQuery = strings.TrimPrefix(value, "?")
		u.ForceQuery = false
	case "hash":
		u.Fragment = strings.TrimPrefix(value, "#")
		u.RawFragment = ""
	}
	encoding := "UTF-8"
	if node.Doc != nil && node.Doc.CharacterSet != "" {
		encoding = node.Doc.CharacterSet
	}
	node.SetAttribute("href", canonicalURLStringWithEncoding(u, encoding))
	r.notifyMutation()
}
