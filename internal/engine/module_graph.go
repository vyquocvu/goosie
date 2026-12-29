package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func (l *moduleLinker) loadGraph(record *moduleRecord, depth int) error {
	if depth > maxModuleGraphDepth {
		return errors.New("module graph exceeds the 8-level depth limit")
	}
	l.beginFetchBudget()
	if record.state == 2 || record.running {
		return nil
	}
	record.running = true
	defer func() { record.running = false }()
	l.prefetchRequests(record)
	for i := range record.requests {
		if time.Now().After(l.deadline) {
			return errors.New("module graph fetch budget exhausted")
		}
		request := &record.requests[i]
		l.loadStarted = true
		abs, ok := l.resolveModuleSpecifier(record.base, request.spec)
		if !ok {
			return fmt.Errorf("cannot resolve module import %q", request.spec)
		}
		request.target = abs
		target, err := l.loadURL(record.base, abs, depth+1, record.nonce, record.dynamic)
		if err != nil {
			return err
		}
		request.targetID = target.id
		for j := range record.exports {
			if record.exports[j].request == i {
				record.exports[j].targetID = target.id
			}
		}
		if err := l.loadGraph(target, depth+1); err != nil {
			return err
		}
	}
	record.state = 2
	return nil
}

func (l *moduleLinker) prepare(record *moduleRecord) error {
	if record.state == 2 && l.preparedRecords == len(l.records) && l.preparedByURL == len(l.byURL) && len(l.resolved) == len(l.records) {
		if err := l.validateBindings(); err != nil {
			l.preparedRecords = -1
			l.preparedByURL = -1
			return err
		}
		return nil
	}
	if err := l.loadGraph(record, record.depth); err != nil {
		l.preparedRecords = -1
		l.preparedByURL = -1
		return err
	}
	l.resolveExports()
	if err := l.validateBindings(); err != nil {
		l.preparedRecords = -1
		l.preparedByURL = -1
		return err
	}
	l.preparedRecords = len(l.records)
	l.preparedByURL = len(l.byURL)
	return nil
}

func (l *moduleLinker) resolveExports() {
	l.resolved = make([]map[string]moduleExportRef, len(l.records))
	l.ambiguous = make([]map[string]bool, len(l.records))
	for i := range l.resolved {
		l.resolved[i] = make(map[string]moduleExportRef)
		l.ambiguous[i] = make(map[string]bool)
	}
	for iteration := 0; iteration < len(l.records); iteration++ {
		next := make([]map[string]moduleExportRef, len(l.records))
		ambiguous := make([]map[string]bool, len(l.records))
		for i, record := range l.records {
			next[i] = make(map[string]moduleExportRef)
			ambiguous[i] = make(map[string]bool)
			for _, exp := range record.exports {
				if exp.star {
					continue
				}
				ref := moduleExportRef{module: i, name: exp.name}
				if exp.namespace {
					ref = moduleExportRef{module: exp.targetID, name: "*", ns: true}
				} else if exp.local == "" {
					ref = moduleExportRef{module: exp.targetID, name: exp.imported}
					if exp.targetID >= 0 && exp.targetID < len(l.resolved) {
						if chased, ok := l.resolved[exp.targetID][exp.imported]; ok {
							ref = chased
						}
					}
				}
				next[i][exp.name] = ref
			}
		}
		for i, record := range l.records {
			for _, exp := range record.exports {
				if !exp.star {
					continue
				}
				for name, ref := range l.resolved[exp.targetID] {
					if name == "default" || ambiguous[i][name] {
						continue
					}
					if existing, ok := next[i][name]; ok && existing != ref {
						delete(next[i], name)
						ambiguous[i][name] = true
						continue
					}
					next[i][name] = ref
				}
			}
		}
		l.resolved, l.ambiguous = next, ambiguous
	}
}

func (l *moduleLinker) validateBindings() error {
	for _, record := range l.records {
		seenImports := make(map[string]bool)
		for _, imp := range record.imports {
			if seenImports[imp.local] {
				return fmt.Errorf("%s: duplicate import binding %q", record.name, imp.local)
			}
			seenImports[imp.local] = true
			if record.locals[imp.local] {
				return fmt.Errorf("%s: import binding %q conflicts with a local declaration", record.name, imp.local)
			}
			if imp.namespace {
				continue
			}
			targetID := record.requests[imp.request].targetID
			if targetID < 0 || targetID >= len(l.resolved) || l.ambiguous[targetID][imp.imported] {
				return fmt.Errorf("%s: module does not provide export %q", record.name, imp.imported)
			}
			if _, ok := l.resolved[targetID][imp.imported]; !ok {
				return fmt.Errorf("%s: module does not provide export %q", record.name, imp.imported)
			}
		}
		for _, exp := range record.exports {
			if exp.local != "" && !moduleHasLocalBinding(record, exp.local) {
				return fmt.Errorf("%s: export %q has no local binding", record.name, exp.name)
			}
			if exp.local != "" || exp.star {
				continue
			}
			targetID := record.requests[exp.request].targetID
			if exp.namespace {
				if targetID < 0 || targetID >= len(l.records) {
					return fmt.Errorf("%s: unresolved namespace re-export", record.name)
				}
				continue
			}
			if targetID < 0 || targetID >= len(l.resolved) || l.ambiguous[targetID][exp.imported] {
				return fmt.Errorf("%s: module does not provide re-export %q", record.name, exp.imported)
			}
			if _, ok := l.resolved[targetID][exp.imported]; !ok {
				return fmt.Errorf("%s: module does not provide re-export %q", record.name, exp.imported)
			}
		}
	}
	return nil
}

func moduleHasLocalBinding(record *moduleRecord, name string) bool {
	if record.locals[name] {
		return true
	}
	for _, imp := range record.imports {
		if imp.local == name {
			return true
		}
	}
	return false
}

func (l *moduleLinker) execute(record *moduleRecord) error {
	if record.executed {
		return nil
	}
	if record.failed {
		return record.failErr
	}
	if err := l.prepare(record); err != nil {
		return err
	}
	if err := l.ensureRegistry(); err != nil {
		return err
	}
	err := l.executeRecord(record)
	if errors.Is(err, errModulePending) {
		return nil
	}
	if err != nil {
		record.entryReport = false
		return err
	}
	return nil
}

func (l *moduleLinker) moduleSettledByKey(key string, err error) {
	idx := strings.LastIndex(key, ":")
	if idx < 0 {
		return
	}
	id, convErr := strconv.Atoi(key[idx+1:])
	if convErr != nil || id < 0 || id >= len(l.records) {
		return
	}
	l.moduleSettled(l.records[id], err)
}

func (l *moduleLinker) moduleSettled(record *moduleRecord, err error) {
	if record == nil || !record.pending {
		return
	}
	record.pending = false
	waiters := record.waiters
	record.waiters = nil
	if err != nil {
		record.failed = true
		record.failErr = err
		if record.entryReport {
			record.entryReport = false
			l.session.recordScriptError(err)
		}
		for _, waiter := range waiters {
			l.failRecord(waiter, err)
		}
		return
	}
	record.executed = true
	for _, waiter := range waiters {
		l.resumeRecord(waiter)
	}
}

func (l *moduleLinker) resumeRecord(record *moduleRecord) {
	if record.executed || record.failed || record.pending {
		return
	}
	record.blocked = false
	err := l.executeRecord(record)
	if errors.Is(err, errModulePending) {
		return
	}
	if err != nil {
		l.failRecord(record, err)
		return
	}
	waiters := record.waiters
	record.waiters = nil
	for _, waiter := range waiters {
		l.resumeRecord(waiter)
	}
}

func (l *moduleLinker) failRecord(record *moduleRecord, err error) {
	if record.executed {
		return
	}
	if !record.failed {
		record.failed = true
		record.failErr = err
	}
	record.blocked = false
	if record.entryReport {
		record.entryReport = false
		l.session.recordScriptError(err)
	}
	waiters := record.waiters
	record.waiters = nil
	for _, waiter := range waiters {
		l.failRecord(waiter, err)
	}
}

func (l *moduleLinker) markFailed(record *moduleRecord, err error) {
	if record.executed || record.failed {
		return
	}
	record.failed = true
	record.failErr = err
}

func (l *moduleLinker) registerWaiter(dep, waiter *moduleRecord) {
	for _, existing := range dep.waiters {
		if existing == waiter {
			waiter.blocked = true
			return
		}
	}
	dep.waiters = append(dep.waiters, waiter)
	waiter.blocked = true
}

func (l *moduleLinker) executeRecord(record *moduleRecord) error {
	if record.executed {
		return nil
	}
	if record.failed {
		return record.failErr
	}
	if record.pending {
		return errModulePending
	}
	if record.running {
		return nil
	}
	record.running = true
	defer func() { record.running = false }()
	for _, request := range record.requests {
		target := l.records[request.targetID]
		if err := l.executeRecord(target); err != nil {
			if errors.Is(err, errModulePending) {
				l.registerWaiter(target, record)
				return errModulePending
			}
			l.markFailed(record, err)
			return err
		}
	}
	wrapped, err := l.wrapModule(record)
	if err != nil {
		l.markFailed(record, err)
		return err
	}
	if record.hasTLA {
		record.pending = true
		if err := l.runtime.Run(wrapped, record.name); err != nil {
			record.pending = false
			l.markFailed(record, err)
			return err
		}
		return errModulePending
	}
	if err := l.runtime.Run(wrapped, record.name); err != nil {
		l.markFailed(record, err)
		return err
	}
	record.executed = true
	return nil
}

func (l *moduleLinker) ensureRegistry() error {
	if l.registryUp {
		if l.registryRecords == len(l.records) {
			return nil
		}
		encoded, err := l.registryEntries(l.registryRecords)
		if err != nil {
			return err
		}
		source := l.registryName + ".extend(" + string(encoded) + ");"
		if err := l.runtime.Run(source, "module graph"); err != nil {
			return err
		}
		l.registryRecords = len(l.records)
		return nil
	}
	source, err := l.registrySource()
	if err != nil {
		return err
	}
	if err := l.runtime.Run(source, "module graph"); err != nil {
		return err
	}
	l.registryUp = true
	l.registryRecords = len(l.records)
	return nil
}

func (l *moduleLinker) closeRegistry() {
	if !l.registryUp {
		return
	}
	_ = l.runtime.Run("delete globalThis["+strconv.Quote(l.registryName)+"];", "module graph")
	l.registryUp = false
}

func (l *moduleLinker) registrySource() (string, error) {
	encoded, err := l.registryEntries(0)
	if err != nil {
		return "", err
	}
	var source strings.Builder
	source.WriteString("Object.defineProperty(globalThis,")
	source.WriteString(strconv.Quote(l.registryName))
	source.WriteString(",{configurable:true,value:(function(){var records=")
	source.Write(encoded)
	source.WriteString(`;var graph={extend:function(entries){Array.prototype.push.apply(records,entries);},ns:function(id){var rec=records[id];if(!rec.n){rec.n=Object.create(null);Object.keys(rec.e).forEach(function(name){Object.defineProperty(rec.n,name,{enumerable:true,get:function(){return graph.get(id,name);}});});Object.preventExtensions(rec.n);}return rec.n;},get:function(id,name){var rec=records[id];if(!rec.r){throw new ReferenceError("module binding accessed before initialization");}var ref=rec.e[name];if(!ref){throw new SyntaxError("module does not provide export "+name);}if(ref[2]){return graph.ns(ref[0]);}var target=records[ref[0]];if(!target.r){throw new ReferenceError("module binding accessed before initialization");}if(!Object.prototype.hasOwnProperty.call(target.v,ref[1])){throw new SyntaxError("module does not provide export "+ref[1]);}return target.v[ref[1]];},imports:function(id){var rec=records[id],env=Object.create(null);Object.keys(rec.i).forEach(function(local){var ref=rec.i[local];Object.defineProperty(env,local,{enumerable:true,get:function(){if(ref[2]){return graph.ns(ref[0]);}return graph.get(ref[0],ref[1]);},set:function(){throw new TypeError("module imports are read-only");}});});return env;},set:function(id,value){var rec=records[id];rec.v=value;rec.r=true;}};return graph;})()});`)
	return source.String(), nil
}

func (l *moduleLinker) registryEntries(start int) ([]byte, error) {
	type registryRecord struct {
		Exports map[string][3]any `json:"e"`
		Imports map[string][3]any `json:"i"`
	}
	entries := make([]registryRecord, len(l.records)-start)
	for i := start; i < len(l.records); i++ {
		record := l.records[i]
		entries[i-start].Exports = make(map[string][3]any)
		entries[i-start].Imports = make(map[string][3]any)
		for name, ref := range l.resolved[i] {
			entries[i-start].Exports[name] = [3]any{ref.module, ref.name, ref.ns}
		}
		for _, imp := range record.imports {
			targetID := record.requests[imp.request].targetID
			if imp.namespace {
				entries[i-start].Imports[imp.local] = [3]any{targetID, "*", true}
				continue
			}
			ref := l.resolved[targetID][imp.imported]
			entries[i-start].Imports[imp.local] = [3]any{ref.module, ref.name, ref.ns}
		}
	}
	return json.Marshal(entries)
}

func (l *moduleLinker) wrapModule(record *moduleRecord) (string, error) {
	graphName := l.uniqueName(record, "__goosieGraph")
	idName := l.uniqueName(record, "__goosieModuleID")
	importsName := l.uniqueName(record, "__goosieImports")
	exportsName := l.uniqueName(record, "__goosieExports")
	params := []string{graphName, idName, importsName}
	args := []string{l.registryName, strconv.Itoa(record.id), l.registryName + ".imports(" + strconv.Itoa(record.id) + ")"}
	recordURL := moduleRecordURL(record)
	if record.dynImportName != "" {
		params = append(params, record.dynImportName)
		args = append(args, "(function(spec){return __goosieDynamicImport__(spec,"+strconv.Quote(recordURL)+");})")
	}
	if record.importMetaName != "" {
		params = append(params, record.importMetaName)
		args = append(args, "({url:"+strconv.Quote(recordURL)+",resolve:function(spec){return new URL(String(spec),"+strconv.Quote(recordURL)+").href;}})")
	}
	funcKeyword := "(function("
	settlePrefix := ""
	settleSuffix := ""
	if record.hasTLA {
		key := l.registryName + ":" + strconv.Itoa(record.id)
		funcKeyword = "(async function("
		settlePrefix = "__goosieAsyncModuleStart__(" + strconv.Quote(key) + ");"
		settleSuffix = ".then(function(){__goosieAsyncModuleSettled__(" + strconv.Quote(key) + ");},function(__goosieSettleErr){__goosieAsyncModuleSettled__(" + strconv.Quote(key) + ",__goosieSettleErr);})"
	}
	var source strings.Builder
	source.WriteString(settlePrefix)
	fmt.Fprintf(&source, "%s%s){var %s=Object.create(null);with(%s){\n", funcKeyword, strings.Join(params, ","), exportsName, importsName)
	source.WriteString(record.body)
	source.WriteByte('\n')
	names := make([]string, 0, len(record.exports))
	for _, exp := range record.exports {
		if exp.local != "" {
			names = append(names, exp.name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		local := ""
		for _, exp := range record.exports {
			if exp.name == name && exp.local != "" {
				local = exp.local
				break
			}
		}
		fmt.Fprintf(&source, "Object.defineProperty(%s,%s,{enumerable:true,get:function(){return %s;}});\n", exportsName, strconv.Quote(name), local)
	}
	fmt.Fprintf(&source, "}%s.set(%s,%s);}).call(undefined,%s)%s;", graphName, idName, exportsName, strings.Join(args, ","), settleSuffix)
	if len(source.String()) > js.MaxScriptBytes {
		return "", js.ErrTooLarge
	}
	return source.String(), nil
}

func (l *moduleLinker) uniqueName(record *moduleRecord, base string) string {
	name := base
	for {
		used := false
		for _, token := range record.tokens {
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
