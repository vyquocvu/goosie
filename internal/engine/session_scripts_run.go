package engine

import (
	"encoding/base64"
	"mime"
	"strings"
	"sync"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/userscript"
)

func (s *Session) runScripts() {
	if s.jsRT == nil || s.Doc == nil {
		return
	}
	root := s.Doc.HTML
	if root == nil {
		root = &s.Doc.Node
	}
	type scriptItem struct {
		text        string
		ext         string
		name        string
		deferScript bool
		node        *dom.Node
	}
	var items []scriptItem
	extLeft := maxExternalScripts - s.parserExternalCount
	var collect func(n *dom.Node)
	collect = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Element() && n.Data == "script" && isClassicScript(n) && !s.parserExecutedScripts[n] &&
			(n.Namespace != dom.NSSVG || n.SVGScriptReady) {
			if src := scriptSrc(n); src != "" {
				if strings.HasPrefix(strings.ToLower(src), "data:") {
					if text, ok := decodeDataScriptURL(src); ok {
						items = append(items, scriptItem{text: text, name: src, deferScript: n.HasAttribute("defer") && !n.HasAttribute("async"), node: n})
					}
				} else if s.scriptFetch != nil && extLeft > 0 {
					if abs, ok := s.resolveScriptURL(s.scriptBase, src); ok {
						extLeft--
						items = append(items, scriptItem{ext: abs, name: abs, deferScript: n.HasAttribute("defer") && !n.HasAttribute("async"), node: n})
					}
				}
			} else if text := n.TextContent(); text != "" {
				items = append(items, scriptItem{text: text, name: "inline", node: n})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(root)

	deadline := time.Now().Add(ScriptFetchBudget)
	const scriptWorkers = 8
	sem := make(chan struct{}, scriptWorkers)
	var wg sync.WaitGroup
	var fetchMu sync.Mutex
	fetchClosed := false
	fetchedTexts := make([]string, len(items))
	for i, it := range items {
		if it.ext == "" {
			continue
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		timer := time.NewTimer(rem)
		select {
		case sem <- struct{}{}:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			goto fetchDone
		}
		wg.Add(1)
		go func(i int, abs string) {
			defer wg.Done()
			defer func() { <-sem }()
			if data, err := s.scriptFetch(s.scriptBase, abs); err == nil && len(data) > 0 {
				fetchMu.Lock()
				if !fetchClosed {
					fetchedTexts[i] = string(data)
				}
				fetchMu.Unlock()
			}
		}(i, it.ext)
	}
fetchDone:
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	rem := time.Until(deadline)
	if rem < 0 {
		rem = 0
	}
	waitTimer := time.NewTimer(rem)
	select {
	case <-done:
		if !waitTimer.Stop() {
			<-waitTimer.C
		}
	case <-waitTimer.C:
	}
	fetchMu.Lock()
	fetchClosed = true
	for i := range items {
		if fetchedTexts[i] != "" {
			items[i].text = fetchedTexts[i]
		}
	}
	fetchMu.Unlock()

	for _, deferred := range []bool{false, true} {
		for _, it := range items {
			if it.text == "" || it.deferScript != deferred {
				continue
			}
			var err error
			if it.deferScript {
				err = s.jsRT.RunParserDeferScriptForNode(it.text, it.name, it.node)
			} else {
				err = s.jsRT.RunParserScriptForNode(it.text, it.name, it.node)
			}
			if err != nil {
				s.recordScriptError(err)
			}
		}
	}
	s.runModuleScripts(s.jsRT, root, s.scriptBase, extLeft, deadline)
	s.runUserScripts(userscript.RunAtDocumentEnd)
}

func decodeDataScriptURL(raw string) (string, bool) {
	if len(raw) > js.MaxScriptBytes*3+8192 {
		return "", false
	}
	scheme, _, ok := strings.Cut(raw, ":")
	if !ok || !strings.EqualFold(scheme, "data") {
		return "", false
	}
	metadata, payload, ok := strings.Cut(raw[len(scheme)+1:], ",")
	if !ok || len(metadata) > 1024 {
		return "", false
	}
	base64Encoded := strings.HasSuffix(strings.ToLower(metadata), ";base64")
	if base64Encoded {
		metadata = metadata[:len(metadata)-len(";base64")]
	}
	mediaType := "text/plain"
	if metadata != "" {
		parsedType, _, err := mime.ParseMediaType(metadata)
		if err != nil {
			return "", false
		}
		mediaType = strings.ToLower(parsedType)
	}
	switch mediaType {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/javascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2", "text/javascript1.3", "text/javascript1.4", "text/javascript1.5", "text/jscript", "text/livescript":
	default:
		return "", false
	}
	decodedPayload, err := lenientPathUnescape(payload)
	if err != nil {
		return "", false
	}
	source := []byte(decodedPayload)
	if base64Encoded {
		source, err = base64.StdEncoding.DecodeString(decodedPayload)
		if err != nil {
			return "", false
		}
	}
	if len(source) > js.MaxScriptBytes {
		return "", false
	}
	return string(source), true
}

func (s *Session) runUserScripts(stage userscript.RunAt) {
	if s.jsRT == nil || len(s.userScripts) == 0 {
		return
	}
	for _, us := range s.userScripts {
		if !us.Enabled {
			continue
		}
		if us.RunAt != stage {
			if !(stage == userscript.RunAtDocumentEnd && us.RunAt == userscript.RunAtDocumentIdle) {
				continue
			}
		}
		if us.Code != "" {
			name := "userscript:" + us.Name
			if err := s.jsRT.Run(us.Code, name); err != nil {
				s.recordScriptError(err)
			}
		}
	}
}

func scriptSrc(n *dom.Node) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Name, "src") {
			return strings.TrimSpace(a.Value)
		}
	}
	if n.Namespace == dom.NSSVG {
		if href := strings.TrimSpace(n.GetAttribute("href")); href != "" {
			return href
		}
		return strings.TrimSpace(n.GetAttribute("xlink:href"))
	}
	return ""
}

func isClassicScript(n *dom.Node) bool {
	for _, a := range n.Attr {
		if !strings.EqualFold(a.Name, "type") {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(a.Value))
		switch t {
		case "", "text/javascript", "application/javascript",
			"application/ecmascript", "application/x-ecmascript",
			"application/x-javascript", "text/ecmascript",
			"text/jscript", "text/livescript":
			return true
		default:
			return false
		}
	}
	return true
}
