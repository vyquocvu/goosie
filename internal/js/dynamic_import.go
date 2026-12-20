package js

import (
	"errors"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type DynamicImportHandler func(spec, referrer string) (string, error)

type pendingDynamicImport struct {
	promise  *promiseObj
	spec     string
	referrer string
	script   *dom.Node
}

const dynamicImportHostName = "__goosieDynamicImport__"

func (r *Runtime) SetDynamicImportHandler(handler DynamicImportHandler) {
	if r == nil {
		return
	}
	r.dynamicImportHandler = handler
}

func (r *Runtime) setupDynamicImport() {
	_ = r.vm.Set(dynamicImportHostName, func(call goja.FunctionCall) goja.Value {
		spec := ""
		if len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsUndefined(call.Arguments[0]) {
			spec = call.Arguments[0].String()
		}
		referrer := ""
		if len(call.Arguments) > 1 && call.Arguments[1] != nil && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			referrer = call.Arguments[1].String()
		}
		if referrer == "" {
			if u := r.documentURL(); u != nil {
				referrer = u.String()
			}
		}
		p := r.newPromiseObj()
		r.mu.Lock()
		r.pendingDynamicImports = append(r.pendingDynamicImports, pendingDynamicImport{promise: p, spec: spec, referrer: referrer})
		r.mu.Unlock()
		return p.obj
	})
}

func (r *Runtime) tickDynamicImports() bool {
	r.mu.Lock()
	if len(r.pendingDynamicImports) == 0 {
		r.mu.Unlock()
		return false
	}
	handler := r.dynamicImportHandler
	r.mu.Unlock()
	work := false
	deferred := 0
	for i := 0; i < 128; i++ {
		r.mu.Lock()
		if len(r.pendingDynamicImports) == 0 {
			r.mu.Unlock()
			break
		}
		job := r.pendingDynamicImports[0]
		r.pendingDynamicImports[0] = pendingDynamicImport{}
		r.pendingDynamicImports = r.pendingDynamicImports[1:]
		r.mu.Unlock()
		if handler == nil {
			work = true
			deferred = 0
			if job.promise != nil {
				r.rejectPromise(job.promise, r.vm.NewTypeError("dynamic import is not available"))
			}
			r.settleDynamicModuleScript(job.script, false)
			continue
		}
		expr, err := handler(job.spec, job.referrer)
		if err != nil && errors.Is(err, ErrDynamicImportPending) {
			r.mu.Lock()
			r.pendingDynamicImports = append(r.pendingDynamicImports, job)
			queued := len(r.pendingDynamicImports)
			r.mu.Unlock()
			deferred++
			if deferred >= queued {
				break
			}
			continue
		}
		work = true
		deferred = 0
		if err != nil {
			if job.promise != nil {
				r.rejectPromise(job.promise, r.vm.NewTypeError(err.Error()))
			}
			r.settleDynamicModuleScript(job.script, false)
			continue
		}
		value, runErr := r.vm.RunString(expr)
		if runErr != nil {
			if job.promise != nil {
				r.rejectPromise(job.promise, r.vm.NewTypeError(runErr.Error()))
			}
			r.settleDynamicModuleScript(job.script, false)
			continue
		}
		if job.promise != nil {
			r.resolvePromise(job.promise, value)
		}
		r.settleDynamicModuleScript(job.script, true)
	}
	return work
}

func (r *Runtime) settleDynamicModuleScript(node *dom.Node, ok bool) {
	if node == nil {
		return
	}
	kind := "load"
	if !ok {
		kind = "error"
	}
	r.dispatchWithWindowStep(node, dom.NewTrustedEvent(kind, false, false))
}

type dynScanFrame struct {
	template   bool
	expr       bool
	braceDepth int
}

const (
	dynPrevNone = iota
	dynPrevIdent
	dynPrevValue
	dynPrevPunct
)

var dynMultiOps = []string{">>>=", "===", "!==", "**=", "&&=", "||=", "??=", "<<=", ">>=", ">>>", "...", "=>", "==", "!=", "<=", ">=", "++", "--", "&&", "||", "??", "?.", "**", "<<", ">>", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="}

func rewriteDynamicImport(src string) string {
	if !strings.Contains(src, "import") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 32)
	frames := []dynScanFrame{{}}
	prev := ""
	prevKind := dynPrevNone
	i := 0
	for i < len(src) {
		top := &frames[len(frames)-1]
		if top.template {
			c := src[i]
			if c == '\\' && i+1 < len(src) {
				out.WriteString(src[i : i+2])
				i += 2
				continue
			}
			if c == '`' {
				out.WriteByte(c)
				i++
				frames = frames[:len(frames)-1]
				prevKind = dynPrevValue
				prev = ""
				continue
			}
			if c == '$' && i+1 < len(src) && src[i+1] == '{' {
				out.WriteString("${")
				i += 2
				frames = append(frames, dynScanFrame{expr: true})
				prevKind = dynPrevNone
				prev = ""
				continue
			}
			out.WriteByte(c)
			i++
			continue
		}
		c := src[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			out.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			start := i
			for i < len(src) && src[i] != '\n' {
				i++
			}
			out.WriteString(src[start:i])
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			start := i
			i += 2
			closed := false
			for i < len(src) {
				if src[i] == '*' && i+1 < len(src) && src[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				i = len(src)
			}
			out.WriteString(src[start:i])
			continue
		}
		if c == '\'' || c == '"' {
			start := i
			quote := c
			i++
			for i < len(src) {
				if src[i] == '\\' && i+1 < len(src) {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				if src[i] == '\n' {
					break
				}
				i++
			}
			out.WriteString(src[start:i])
			prevKind = dynPrevValue
			prev = ""
			continue
		}
		if c == '`' {
			out.WriteByte(c)
			i++
			frames = append(frames, dynScanFrame{template: true})
			continue
		}
		if c == '/' && dynRegexAllowed(prev, prevKind) {
			if end, ok := dynScanRegex(src, i); ok {
				out.WriteString(src[i:end])
				i = end
				prevKind = dynPrevValue
				prev = ""
				continue
			}
		}
		if dynIdentStart(c) {
			start := i
			for i < len(src) && dynIdentPart(src[i]) {
				i++
			}
			word := src[start:i]
			if word == "import" && prev != "." && prev != "?." {
				if next, ok := dynImportParen(src, i); ok {
					out.WriteString(dynamicImportHostName)
					out.WriteString(src[i:next])
					prev = "("
					prevKind = dynPrevPunct
					i = next
					continue
				}
			}
			out.WriteString(word)
			prev = word
			prevKind = dynPrevIdent
			continue
		}
		if c >= '0' && c <= '9' {
			start := i
			for i < len(src) && (dynIdentPart(src[i]) || src[i] == '.') {
				i++
			}
			out.WriteString(src[start:i])
			prevKind = dynPrevValue
			prev = ""
			continue
		}
		op := ""
		for _, candidate := range dynMultiOps {
			if strings.HasPrefix(src[i:], candidate) {
				op = candidate
				break
			}
		}
		if op == "" {
			op = src[i : i+1]
		}
		if op == "{" {
			top.braceDepth++
		}
		if op == "}" {
			if top.expr && top.braceDepth == 0 {
				out.WriteString(op)
				i += len(op)
				frames = frames[:len(frames)-1]
				prevKind = dynPrevValue
				prev = ""
				continue
			}
			top.braceDepth--
		}
		out.WriteString(op)
		i += len(op)
		prev = op
		prevKind = dynPrevPunct
	}
	return out.String()
}

func dynIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$' || c >= 0x80
}

func dynIdentPart(c byte) bool {
	return dynIdentStart(c) || c >= '0' && c <= '9'
}

func dynRegexAllowed(prev string, prevKind int) bool {
	switch prevKind {
	case dynPrevNone:
		return true
	case dynPrevPunct:
		switch prev {
		case ")", "]", "}", "++", "--":
			return false
		}
		return true
	case dynPrevIdent:
		switch prev {
		case "return", "throw", "case", "delete", "void", "typeof", "new", "in", "of", "instanceof", "yield", "await", "else", "do":
			return true
		}
		return false
	}
	return false
}

func dynScanRegex(src string, start int) (int, bool) {
	i := start + 1
	inClass := false
	for i < len(src) {
		c := src[i]
		if c == '\n' {
			return start, false
		}
		if c == '\\' {
			i += 2
			continue
		}
		if c == '[' {
			inClass = true
		}
		if c == ']' {
			inClass = false
		}
		if c == '/' && !inClass {
			i++
			for i < len(src) && dynIdentPart(src[i]) && !(src[i] >= '0' && src[i] <= '9') {
				i++
			}
			return i, true
		}
		i++
	}
	return start, false
}

func dynImportParen(src string, from int) (int, bool) {
	i := from
	for i < len(src) {
		c := src[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			i++
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return from, false
			}
			i += 2 + end + 2
			continue
		}
		return i, c == '('
	}
	return from, false
}
