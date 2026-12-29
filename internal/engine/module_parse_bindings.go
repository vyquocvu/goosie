package engine

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

func rewriteModuleDynamicAndMeta(record *moduleRecord) error {
	if !strings.Contains(record.body, "import") {
		return nil
	}
	tokens, err := lexModule(record.body)
	if err != nil {
		return err
	}
	dynName := moduleFreshName(tokens, "__goosieDynamicImport")
	metaName := moduleFreshName(tokens, "__goosieImportMeta")
	var edits []moduleEdit
	for i, token := range tokens {
		if token.kind != moduleTokenIdentifier || token.value != "import" {
			continue
		}
		if i > 0 && (tokens[i-1].value == "." || tokens[i-1].value == "?.") {
			continue
		}
		if i+1 < len(tokens) && tokens[i+1].value == "(" {
			edits = append(edits, moduleEdit{start: token.start, end: token.end, text: dynName})
			record.dynImportName = dynName
			continue
		}
		if i+2 < len(tokens) && tokens[i+1].value == "." && tokens[i+2].kind == moduleTokenIdentifier && tokens[i+2].value == "meta" {
			edits = append(edits, moduleEdit{start: token.start, end: tokens[i+2].end, text: metaName})
			record.importMetaName = metaName
		}
	}
	if len(edits) == 0 {
		return nil
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var body strings.Builder
	cursor := 0
	for _, edit := range edits {
		if edit.start < cursor || edit.end < edit.start {
			return errors.New("overlapping module declarations")
		}
		body.WriteString(record.body[cursor:edit.start])
		body.WriteString(edit.text)
		cursor = edit.end
	}
	body.WriteString(record.body[cursor:])
	record.body = body.String()
	return nil
}

func moduleDepthDelta(token moduleToken) int {
	if token.kind != moduleTokenPunct {
		return 0
	}
	switch token.value {
	case "{", "${", "(", "[":
		return 1
	case "}", ")", "]":
		return -1
	}
	return 0
}

func moduleBraceDelta(token moduleToken) int {
	if token.kind != moduleTokenPunct {
		return 0
	}
	switch token.value {
	case "{", "${":
		return 1
	case "}":
		return -1
	}
	return 0
}

func moduleDepthRange(tokens []moduleToken, start, end int) int {
	depth := 0
	for i := start; i < end; i++ {
		depth += moduleDepthDelta(tokens[i])
	}
	return depth
}

func parseModuleImport(record *moduleRecord, tokens []moduleToken, start int) (int, []moduleImport, []moduleRequest, error) {
	i := start + 1
	if i >= len(tokens) {
		return 0, nil, nil, errors.New("incomplete import declaration")
	}
	var imports []moduleImport
	var requestIndex int
	if tokens[i].kind == moduleTokenString {
		spec, err := tokens[i].value, error(nil)
		requestIndex = len(record.requests)
		record.requests = append(record.requests, moduleRequest{spec: spec, start: tokens[i].start, end: tokens[i].end})
		i++
		return moduleDeclarationEnd(tokens, i), imports, record.requests[requestIndex:], err
	}
	if tokens[i].kind == moduleTokenIdentifier {
		imports = append(imports, moduleImport{local: tokens[i].value, imported: "default", request: len(record.requests)})
		i++
		if i < len(tokens) && tokens[i].value == "," {
			i++
		} else {
			if err := parseImportFrom(record, tokens, &i, &imports); err != nil {
				return 0, nil, nil, err
			}
			return moduleDeclarationEnd(tokens, i), imports, record.requests[len(record.requests)-1:], nil
		}
	}
	if i < len(tokens) && tokens[i].value == "*" {
		i++
		if i >= len(tokens) || tokens[i].value != "as" || i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenIdentifier {
			return 0, nil, nil, errors.New("namespace import requires an identifier")
		}
		imports = append(imports, moduleImport{local: tokens[i+1].value, request: len(record.requests), namespace: true})
		i += 2
	} else if i < len(tokens) && tokens[i].value == "{" {
		named, next, err := parseImportNames(tokens, i, len(record.requests))
		if err != nil {
			return 0, nil, nil, err
		}
		imports = append(imports, named...)
		i = next
	} else {
		return 0, nil, nil, errors.New("import clause is unsupported")
	}
	if err := parseImportFrom(record, tokens, &i, &imports); err != nil {
		return 0, nil, nil, err
	}
	requestStart := len(record.requests) - 1
	return moduleDeclarationEnd(tokens, i), imports, record.requests[requestStart:], nil
}

func parseImportFrom(record *moduleRecord, tokens []moduleToken, index *int, imports *[]moduleImport) error {
	i := *index
	if i >= len(tokens) || tokens[i].value != "from" || i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenString {
		return errors.New("import clause requires a module specifier")
	}
	request := len(record.requests)
	record.requests = append(record.requests, moduleRequest{spec: tokens[i+1].value, start: tokens[i+1].start, end: tokens[i+1].end})
	for j := range *imports {
		if (*imports)[j].request < 0 {
			(*imports)[j].request = request
		}
	}
	*index = moduleDeclarationEnd(tokens, i+2)
	return nil
}

func parseImportNames(tokens []moduleToken, start, request int) ([]moduleImport, int, error) {
	var imports []moduleImport
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated named import")
		}
		if tokens[i].value == "}" {
			return imports, i + 1, nil
		}
		if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
			return nil, 0, errors.New("named import requires an identifier")
		}
		imported := tokens[i].value
		i++
		local := imported
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenIdentifier {
				return nil, 0, errors.New("import alias requires an identifier")
			}
			local = tokens[i+1].value
			i += 2
		} else if tokens[i-1].kind == moduleTokenString {
			return nil, 0, errors.New("string-named import requires an alias")
		}
		imports = append(imports, moduleImport{local: local, imported: imported, request: request})
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated named import")
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value != "}" {
			return nil, 0, errors.New("named import requires a comma")
		}
	}
}

func moduleDeclarationEnd(tokens []moduleToken, index int) int {
	if index < len(tokens) && tokens[index].value == ";" {
		return index + 1
	}
	return index
}

func parseModuleExport(record *moduleRecord, tokens []moduleToken, start int) (int, []moduleExport, []moduleEdit, error) {
	i := start + 1
	if i >= len(tokens) {
		return 0, nil, nil, errors.New("incomplete export declaration")
	}
	if tokens[i].value == "default" {
		return parseDefaultExport(record, tokens, start, i+1)
	}
	if tokens[i].value == "{" {
		exports, next, err := parseExportNames(record, tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		end := moduleDeclarationEnd(tokens, next)
		return end, exports, []moduleEdit{{start: tokens[start].start, end: tokens[end-1].end}}, nil
	}
	if tokens[i].value == "*" {
		i++
		namespace := false
		name := ""
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || (tokens[i+1].kind != moduleTokenIdentifier && tokens[i+1].kind != moduleTokenString) {
				return 0, nil, nil, errors.New("namespace re-export requires a name")
			}
			namespace = true
			name = tokens[i+1].value
			i += 2
		}
		request, next, err := parseExportFrom(record, tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		exp := moduleExport{request: request, namespace: namespace, star: !namespace}
		if namespace {
			exp.name = name
		}
		end := moduleDeclarationEnd(tokens, next)
		return end, []moduleExport{exp}, []moduleEdit{{start: tokens[start].start, end: tokens[end-1].end}}, nil
	}
	declarationStart := i
	if tokens[i].value == "async" && i+1 < len(tokens) && tokens[i+1].value == "function" {
		i++
	}
	switch tokens[i].value {
	case "const", "let", "var":
		names, next, err := parseVariableDeclaration(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		var exports []moduleExport
		for _, name := range names {
			record.locals[name] = true
			exports = append(exports, moduleExport{name: name, local: name})
		}
		return next, exports, []moduleEdit{{start: tokens[start].start, end: tokens[declarationStart].start}}, nil
	case "function", "class":
		name, end, err := parseNamedFunctionOrClass(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		record.locals[name] = true
		return end, []moduleExport{{name: name, local: name}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationStart].start}}, nil
	default:
		return 0, nil, nil, fmt.Errorf("%w: export declaration", errStaticModuleSubset)
	}
}

func parseDefaultExport(record *moduleRecord, tokens []moduleToken, start, expressionStart int) (int, []moduleExport, []moduleEdit, error) {
	synthetic := record.defaultName()
	i := expressionStart
	if i < len(tokens) && tokens[i].value == "async" && i+1 < len(tokens) && tokens[i+1].value == "function" {
		i++
	}
	if i < len(tokens) && (tokens[i].value == "function" || tokens[i].value == "class") {
		name := ""
		nameIndex := i + 1
		if nameIndex < len(tokens) && tokens[nameIndex].value == "*" {
			nameIndex++
		}
		if nameIndex < len(tokens) && tokens[nameIndex].kind == moduleTokenIdentifier {
			name = tokens[nameIndex].value
		}
		declarationEnd, err := functionOrClassEnd(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		record.locals[synthetic] = true
		if name != "" {
			text := record.source[tokens[i].start:tokens[declarationEnd-1].end] + "\nconst " + synthetic + " = " + name + ";"
			return declarationEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationEnd-1].end, text: text}}, nil
		}
		text := "const " + synthetic + " = " + record.source[tokens[i].start:tokens[declarationEnd-1].end] + ";"
		return declarationEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationEnd-1].end, text: text}}, nil
	}
	expressionEnd, err := moduleExpressionEnd(tokens, expressionStart)
	if err != nil {
		return 0, nil, nil, err
	}
	text := "const " + synthetic + " = (" + record.source[tokens[expressionStart].start:tokens[expressionEnd-1].end] + ");"
	record.locals[synthetic] = true
	return expressionEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[expressionEnd-1].end, text: text}}, nil
}

func (r *moduleRecord) defaultName() string {
	name := "__goosieDefault"
	for {
		used := false
		for _, token := range r.tokens {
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

func parseExportNames(record *moduleRecord, tokens []moduleToken, start int) ([]moduleExport, int, error) {
	var exports []moduleExport
	var origins []string
	request := -1
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated export list")
		}
		if tokens[i].value == "}" {
			i++
			break
		}
		if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
			return nil, 0, errors.New("export list requires an identifier")
		}
		local := tokens[i].value
		name := local
		i++
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || (tokens[i+1].kind != moduleTokenIdentifier && tokens[i+1].kind != moduleTokenString) {
				return nil, 0, errors.New("export alias requires a name")
			}
			name = tokens[i+1].value
			i += 2
		} else if tokens[i-1].kind == moduleTokenString {
			return nil, 0, errors.New("string-named export requires an alias")
		}
		exports = append(exports, moduleExport{name: name, local: local})
		origins = append(origins, local)
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated export list")
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value != "}" {
			return nil, 0, errors.New("export list requires a comma")
		}
	}
	if i < len(tokens) && tokens[i].value == "from" {
		var err error
		request, i, err = parseExportFrom(record, tokens, i)
		if err != nil {
			return nil, 0, err
		}
		for j := range exports {
			exports[j].local = ""
			exports[j].imported = origins[j]
			exports[j].request = request
		}
	}
	return exports, i, nil
}

func parseExportFrom(record *moduleRecord, tokens []moduleToken, index int) (int, int, error) {
	if index >= len(tokens) || tokens[index].value != "from" || index+1 >= len(tokens) || tokens[index+1].kind != moduleTokenString {
		return 0, 0, errors.New("re-export requires a module specifier")
	}
	request := len(record.requests)
	record.requests = append(record.requests, moduleRequest{spec: tokens[index+1].value, start: tokens[index+1].start, end: tokens[index+1].end})
	return request, moduleDeclarationEnd(tokens, index+2), nil
}

func parseNamedFunctionOrClass(tokens []moduleToken, start int) (string, int, error) {
	i := start + 1
	if i < len(tokens) && tokens[i].value == "*" {
		i++
	}
	if i >= len(tokens) || tokens[i].kind != moduleTokenIdentifier {
		return "", 0, errors.New("exported declaration requires a name")
	}
	name := tokens[i].value
	end, err := functionOrClassEnd(tokens, start)
	return name, end, err
}

func functionOrClassEnd(tokens []moduleToken, start int) (int, error) {
	i := start + 1
	if i < len(tokens) && tokens[i].value == "*" {
		i++
	}
	if i < len(tokens) && tokens[i].kind == moduleTokenIdentifier {
		i++
	}
	parenDepth := 0
	for ; i < len(tokens); i++ {
		token := tokens[i]
		if token.kind != moduleTokenPunct {
			continue
		}
		switch token.value {
		case "(":
			parenDepth++
		case ")":
			parenDepth--
		case "{":
			if parenDepth == 0 {
				return matchingBraceEnd(tokens, i), nil
			}
		}
	}
	return 0, errors.New("declaration has no body")
}

func matchingBraceEnd(tokens []moduleToken, start int) int {
	depth := 0
	for i := start; i < len(tokens); i++ {
		delta := moduleBraceDelta(tokens[i])
		if delta > 0 {
			depth++
		} else if delta < 0 {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(tokens)
}

func moduleExpressionEnd(tokens []moduleToken, start int) (int, error) {
	if start >= len(tokens) {
		return 0, errors.New("default export requires an expression")
	}
	depth := 0
	last := start
	for i := start; i < len(tokens); i++ {
		token := tokens[i]
		delta := moduleDepthDelta(token)
		if delta > 0 {
			depth++
		} else if delta < 0 {
			if depth == 0 {
				return i, nil
			}
			depth--
		}
		if token.kind == moduleTokenPunct && token.value == ";" && depth == 0 {
			return i, nil
		}
		if depth == 0 && i > start && tokens[i].line > tokens[i-1].line && !moduleExpressionContinues(tokens[i]) {
			return i, nil
		}
		last = i + 1
	}
	return last, nil
}

func moduleExpressionContinues(token moduleToken) bool {
	switch token.value {
	case ".", "?.", "[", "(", ",", "?", ":", "=", "+", "-", "*", "/", "%", "**", "&&", "||", "??", "&", "|", "^", "==", "===", "!=", "!==", "<", ">", "<=", ">=", "<<", ">>", ">>>", "in", "instanceof":
		return true
	}
	return token.kind == moduleTokenTemplate
}

func parseVariableDeclaration(tokens []moduleToken, start int) ([]string, int, error) {
	var names []string
	i := start + 1
	for {
		bound, next, err := parseBindingPattern(tokens, i)
		if err != nil {
			return nil, 0, err
		}
		names = append(names, bound...)
		i = next
		depth := 0
		for i < len(tokens) {
			value := tokens[i].value
			if depth == 0 && (value == ";" || value == ",") {
				break
			}
			if depth == 0 && i > next && tokens[i].line > tokens[i-1].line && moduleStatementStarts(tokens[i]) {
				return names, i, nil
			}
			depth += moduleDepthDelta(tokens[i])
			i++
		}
		if i >= len(tokens) {
			return names, i, nil
		}
		if tokens[i].value == ";" {
			return names, i + 1, nil
		}
		i++
	}
}

func parseBindingPattern(tokens []moduleToken, start int) ([]string, int, error) {
	if start >= len(tokens) {
		return nil, 0, errors.New("variable declaration requires a binding")
	}
	if tokens[start].kind == moduleTokenIdentifier {
		return []string{tokens[start].value}, start + 1, nil
	}
	open := tokens[start].value
	if open != "{" && open != "[" {
		return nil, 0, errors.New("destructured export declaration is unsupported")
	}
	close := "}"
	if open == "[" {
		close = "]"
	}
	var names []string
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated binding pattern")
		}
		if tokens[i].value == close {
			return names, i + 1, nil
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value == "..." {
			i++
		}
		if open == "{" {
			if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
				return nil, 0, errors.New("object binding requires a property name")
			}
			i++
			if i < len(tokens) && tokens[i].value == ":" {
				i++
			}
		}
		bound, next, err := parseBindingPattern(tokens, i)
		if err != nil {
			return nil, 0, err
		}
		names = append(names, bound...)
		i = next
		if i < len(tokens) && tokens[i].value == "=" {
			i = skipModuleExpression(tokens, i+1, close)
		}
		if i < len(tokens) && tokens[i].value == "," {
			i++
			continue
		}
		if i >= len(tokens) || tokens[i].value != close {
			return nil, 0, errors.New("binding pattern requires a comma")
		}
	}
}

func skipModuleExpression(tokens []moduleToken, start int, stop string) int {
	depth := 0
	for i := start; i < len(tokens); i++ {
		value := tokens[i].value
		if depth == 0 && (value == "," || value == stop) {
			return i
		}
		switch value {
		case "(", "[", "{", "${":
			depth++
		case ")", "]", "}":
			depth--
		}
	}
	return len(tokens)
}

func moduleDeclarationStartAt(tokens []moduleToken, index int) bool {
	if index == 0 {
		return true
	}
	previous := tokens[index-1]
	switch previous.value {
	case ";", "{", "}", "export":
		return true
	}
	return tokens[index].line > previous.line
}

func moduleStatementStarts(token moduleToken) bool {
	if token.kind != moduleTokenIdentifier {
		return false
	}
	switch token.value {
	case "const", "let", "var", "function", "class", "if", "for", "while", "switch", "return", "throw", "try", "import", "export":
		return true
	}
	return false
}

func collectModuleLocals(record *moduleRecord) error {
	tokens := record.tokens
	depth := 0
	for i := 0; i < len(tokens); i++ {
		if depth == 0 && tokens[i].kind == moduleTokenIdentifier && moduleDeclarationStartAt(tokens, i) {
			next := i
			switch tokens[i].value {
			case "const", "let", "var":
				names, end, err := parseVariableDeclaration(tokens, i)
				if err != nil {
					return err
				}
				for _, name := range names {
					record.locals[name] = true
				}
				next = end
			case "function", "class":
				name, end, err := parseNamedFunctionOrClass(tokens, i)
				if err != nil {
					return err
				}
				record.locals[name] = true
				next = end
			case "async":
				if i+1 < len(tokens) && tokens[i+1].value == "function" {
					name, end, err := parseNamedFunctionOrClass(tokens, i+1)
					if err != nil {
						return err
					}
					record.locals[name] = true
					next = end
				}
			}
			if next > i {
				depth += moduleDepthRange(tokens, i, next)
				i = next - 1
				continue
			}
		}
		depth += moduleDepthDelta(tokens[i])
	}
	return nil
}
