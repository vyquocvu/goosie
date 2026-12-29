package engine

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func (s *Session) executeDefaultImportModule(runtime *js.Runtime, source, baseURL, name string, deadline time.Time, graphBytes, moduleCount *int) error {
	linker := s.moduleLinkerFor(runtime, baseURL, deadline)
	if linker == nil {
		return errors.New("module runtime unavailable")
	}
	linker.scanImportMap(nil)
	record, err := linker.addRecord(source, baseURL, name, "", 1)
	if err != nil {
		return err
	}
	if graphBytes != nil {
		*graphBytes = linker.graphBytes
	}
	if moduleCount != nil {
		*moduleCount = linker.moduleCount
	}
	record.entryReport = true
	return linker.execute(record)
}

func parseModule(record *moduleRecord) error {
	tokens := record.tokens
	var edits []moduleEdit
	depth := 0
	for i := 0; i < len(tokens); {
		token := tokens[i]
		if depth != 0 || token.kind != moduleTokenIdentifier || (token.value != "import" && token.value != "export") {
			depth += moduleDepthDelta(token)
			i++
			continue
		}
		if token.value == "import" {
			if i+1 < len(tokens) && (tokens[i+1].value == "(" || tokens[i+1].value == ".") {
				depth += moduleDepthDelta(token)
				i++
				continue
			}
			end, imports, _, err := parseModuleImport(record, tokens, i)
			if err != nil {
				return err
			}
			edits = append(edits, moduleEdit{start: token.start, end: tokens[end-1].end, text: ""})
			record.imports = append(record.imports, imports...)
			depth += moduleDepthRange(tokens, i, end)
			i = end
			continue
		}
		end, exports, declarationEdits, err := parseModuleExport(record, tokens, i)
		if err != nil {
			return err
		}
		edits = append(edits, declarationEdits...)
		record.exports = append(record.exports, exports...)
		depth += moduleDepthRange(tokens, i, end)
		i = end
	}
	if err := collectModuleLocals(record); err != nil {
		return err
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var body strings.Builder
	cursor := 0
	for _, edit := range edits {
		if edit.start < cursor || edit.end < edit.start {
			return errors.New("overlapping module declarations")
		}
		body.WriteString(record.source[cursor:edit.start])
		body.WriteString(edit.text)
		cursor = edit.end
	}
	body.WriteString(record.source[cursor:])
	record.body = body.String()
	if err := rewriteModuleDynamicAndMeta(record); err != nil {
		return err
	}
	record.hasTLA = moduleHasTopLevelAwait(tokens)
	return nil
}

type moduleAwaitFrame struct {
	funcBody bool
	arrow    bool
}

func moduleHasTopLevelAwait(tokens []moduleToken) bool {
	var stack []moduleAwaitFrame
	funcDepth := 0
	push := func(frame moduleAwaitFrame) {
		stack = append(stack, frame)
		if frame.funcBody {
			funcDepth++
		}
	}
	pop := func() {
		if len(stack) == 0 {
			return
		}
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.funcBody {
			funcDepth--
		}
	}
	popArrow := func() {
		if len(stack) > 0 && stack[len(stack)-1].arrow {
			pop()
		}
	}
	for i, token := range tokens {
		if len(stack) > 0 && stack[len(stack)-1].arrow && i > 0 && token.line > tokens[i-1].line && tokens[i-1].value != "=>" && !moduleExpressionContinues(token) {
			popArrow()
		}
		if token.kind == moduleTokenIdentifier && token.value == "await" && funcDepth == 0 && !moduleAwaitExcluded(tokens, i) {
			return true
		}
		if token.kind != moduleTokenPunct {
			continue
		}
		switch token.value {
		case ",", ";":
			popArrow()
		case "(", "[", "${":
			push(moduleAwaitFrame{})
		case "{":
			push(moduleAwaitFrame{funcBody: moduleBraceOpensFunction(tokens, i)})
		case ")", "]", "}":
			popArrow()
			pop()
		case "=>":
			if i+1 >= len(tokens) || tokens[i+1].value != "{" {
				push(moduleAwaitFrame{funcBody: true, arrow: true})
			}
		}
	}
	return false
}

func moduleBraceOpensFunction(tokens []moduleToken, index int) bool {
	if index == 0 {
		return false
	}
	prev := tokens[index-1]
	if prev.value == "=>" {
		return true
	}
	if prev.value != ")" {
		return false
	}
	open := moduleMatchingParenOpen(tokens, index-1)
	if open <= 0 {
		return false
	}
	switch tokens[open-1].value {
	case "if", "for", "while", "switch", "with", "catch":
		return false
	}
	return true
}

func moduleMatchingParenOpen(tokens []moduleToken, closeIndex int) int {
	depth := 0
	for i := closeIndex; i >= 0; i-- {
		if tokens[i].kind != moduleTokenPunct {
			continue
		}
		if tokens[i].value == ")" {
			depth++
		} else if tokens[i].value == "(" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func moduleMatchingParenClose(tokens []moduleToken, openIndex int) int {
	depth := 0
	for i := openIndex; i < len(tokens); i++ {
		if tokens[i].kind != moduleTokenPunct {
			continue
		}
		if tokens[i].value == "(" {
			depth++
		} else if tokens[i].value == ")" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func moduleAwaitExcluded(tokens []moduleToken, index int) bool {
	if index > 0 && (tokens[index-1].value == "." || tokens[index-1].value == "?.") {
		return true
	}
	if index+1 >= len(tokens) {
		return false
	}
	next := tokens[index+1]
	if next.value == ":" {
		return true
	}
	if next.value == "(" && !(index > 0 && tokens[index-1].value == "for") {
		closeIndex := moduleMatchingParenClose(tokens, index+1)
		if closeIndex >= 0 && closeIndex+1 < len(tokens) && tokens[closeIndex+1].value == "{" {
			return true
		}
	}
	return false
}

func moduleFreshName(tokens []moduleToken, base string) string {
	name := base
	for {
		used := false
		for _, token := range tokens {
			if token.kind == moduleTokenIdentifier && token.value == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name += "_"
	}
}

func moduleRecordURL(record *moduleRecord) string {
	if record.url != "" {
		return record.url
	}
	return record.base
}
