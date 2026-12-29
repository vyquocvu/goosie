package engine

import (
	"errors"
	"strings"
	"sync"
	"time"
)

func (l *moduleLinker) beginFetchBudget() {
	if l.budgetStarted {
		return
	}
	l.restartFetchBudget()
}

func (l *moduleLinker) restartFetchBudget() {
	l.budgetStarted = true
	l.deadline = time.Now().Add(ScriptFetchBudget)
}

func (l *moduleLinker) fetchCached(base, abs string, dynamic bool) *moduleFetchResult {
	key := abs
	if dynamic {
		key = "\x00dynamic\x00" + abs
	}
	l.fetchMu.Lock()
	if l.fetchCache == nil {
		l.fetchCache = make(map[string]*moduleFetchResult)
	}
	if res, ok := l.fetchCache[key]; ok {
		l.fetchMu.Unlock()
		<-res.done
		return res
	}
	res := &moduleFetchResult{done: make(chan struct{})}
	l.fetchCache[key] = res
	l.fetchMu.Unlock()
	res.body, res.headers, res.finalURL, res.statusCode, res.fromModule, res.err = l.fetchModuleUncached(base, abs, dynamic)
	close(res.done)
	return res
}

func isDataURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "data:")
}

func (l *moduleLinker) fetchModuleUncached(base, abs string, dynamic bool) ([]byte, map[string]string, string, int, bool, error) {
	if isDataURL(abs) {
		source, ok := decodeDataScriptURL(abs)
		if !ok {
			return nil, nil, "", 0, false, errors.New("invalid data URL module source")
		}
		return []byte(source), nil, abs, 200, false, nil
	}
	if l.session.moduleFetch != nil {
		result, err := l.session.moduleFetch(base, abs)
		if err != nil {
			return nil, nil, "", 0, true, err
		}
		return result.Body, result.Headers, result.URL, result.StatusCode, true, nil
	}
	data, err := l.session.fetchScript(ScriptFetchContext{Dynamic: dynamic}, base, abs)
	if err != nil {
		return nil, nil, "", 0, false, err
	}
	return data, nil, "", 200, false, nil
}

func (l *moduleLinker) prefetchRequests(record *moduleRecord) {
	if len(record.requests) == 0 {
		return
	}
	targets := make([]string, 0, len(record.requests))
	seen := make(map[string]bool)
	for i := range record.requests {
		abs, ok := l.resolveModuleSpecifier(record.base, record.requests[i].spec)
		if !ok || seen[abs] {
			continue
		}
		seen[abs] = true
		targets = append(targets, abs)
	}
	if len(targets) == 0 {
		return
	}
	if remaining := maxModuleScripts - l.moduleCount; remaining <= 0 {
		return
	} else if len(targets) > remaining {
		targets = targets[:remaining]
	}
	sem := make(chan struct{}, maxModulePrefetchWorkers)
	var wg sync.WaitGroup
	for _, abs := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func(abs string) {
			defer wg.Done()
			defer func() { <-sem }()
			l.fetchCached(record.base, abs, record.dynamic)
		}(abs)
	}
	wg.Wait()
}
