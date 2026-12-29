package js

import (
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) runClassicScript(src, sourceURL string, node *dom.Node) error {
	previous := r.currentScript
	r.currentScript = node
	defer func() { r.currentScript = previous }()
	return r.Run(src, sourceURL)
}

func (r *Runtime) Run(src, sourceURL string) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrClosed
	}
	r.mu.Unlock()

	if !r.admitScriptSource(len(src)) {
		return ErrTooLarge
	}

	timeout := r.opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	var fired atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		fired.Store(true)
		r.vm.Interrupt(ErrInterrupted)
	})

	prog, err := goja.Compile(sourceURL, replaceGojaMaxCodePointEscape(rewriteDynamicImport(src)), false)
	if err != nil {
		timer.Stop()
		return r.mapError(err, sourceURL)
	}

	outermostScript := r.scriptExecutionDepth == 0
	var runErr error
	r.scriptExecutionDepth++
	func() {
		defer func() { r.scriptExecutionDepth-- }()
		defer func() {
			if rec := recover(); rec != nil {
				if perr, ok := scriptPanicError(rec); ok {
					runErr = perr
				} else {
					panic(rec)
				}
			}
		}()
		_, runErr = r.vm.RunProgram(prog)
	}()

	var drainErr error
	if outermostScript {
		previousScript := r.currentScript
		r.currentScript = nil
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					if perr, ok := scriptPanicError(rec); ok {
						drainErr = perr
					} else {
						panic(rec)
					}
				}
			}()
			drainErr = r.drainMicrotasks()
		}()
		r.currentScript = previousScript
	}
	timer.Stop()
	if runErr != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(runErr, &ie) {
			r.timedOut.Store(true)
		}
		return r.mapError(runErr, sourceURL)
	}
	if drainErr != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(drainErr, &ie) {
			r.timedOut.Store(true)
		}
		return drainErr
	}
	if r.parserWriteDepth == 0 {
		r.flushIFrameLoads()
	}

	return nil
}

func (r *Runtime) Evaluate(expr string) (string, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return "", ErrClosed
	}
	r.mu.Unlock()

	if !r.admitScriptSource(len(expr)) {
		return "", ErrTooLarge
	}

	timeout := r.opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	var fired atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		fired.Store(true)
		r.vm.Interrupt(ErrInterrupted)
	})
	defer timer.Stop()

	prog, err := goja.Compile("eval", replaceGojaMaxCodePointEscape(expr), false)
	if err != nil {
		return "", r.mapError(err, "eval")
	}
	var val goja.Value
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if perr, ok := scriptPanicError(rec); ok {
					err = perr
				} else {
					panic(rec)
				}
			}
		}()
		val, err = r.vm.RunProgram(prog)
		_ = r.drainMicrotasks()
	}()
	if err != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(err, &ie) {
			r.timedOut.Store(true)
		}
		return "", r.mapError(err, "eval")
	}
	if val == nil || goja.IsUndefined(val) {
		return "undefined", nil
	}
	if goja.IsNull(val) {
		return "null", nil
	}
	return val.String(), nil
}

func scriptPanicError(rec interface{}) (error, bool) {
	switch v := rec.(type) {
	case *goja.Exception:
		return v, true
	case *goja.InterruptedError:
		return v, true
	case *goja.StackOverflowError:
		return v, true
	case *goja.Object:
		return errors.New(v.String()), true
	}
	return nil, false
}

func (r *Runtime) mapError(err error, sourceURL string) error {
	if err == nil {
		return nil
	}

	var gojaErr *goja.InterruptedError
	if errors.As(err, &gojaErr) {
		return ErrInterrupted
	}

	var exc *goja.Exception
	if errors.As(err, &exc) {
		msg := exc.String()
		line := extractLine(err.Error())
		return &Error{
			SourceURL: sourceURL,
			Line:      line,
			Message:   msg,
		}
	}

	line := extractLine(err.Error())
	return &Error{
		SourceURL: sourceURL,
		Line:      line,
		Message:   err.Error(),
	}
}

func extractLine(errMsg string) int {
	for i := 0; i < len(errMsg); i++ {
		if i+5 < len(errMsg) && errMsg[i:i+5] == "line " {
			j := i + 5
			for j < len(errMsg) && errMsg[j] >= '0' && errMsg[j] <= '9' {
				j++
			}
			if j > i+5 {
				if n, err := strconv.Atoi(errMsg[i+5 : j]); err == nil {
					return n
				}
			}
		}
	}
	return 1
}

func (r *Runtime) Global(name string) (Value, bool) {
	v := r.vm.Get(name)
	if v == nil || goja.IsUndefined(v) {
		return Value{}, false
	}
	return exportValue(v), true
}

func exportValue(v goja.Value) Value {
	if goja.IsNull(v) {
		return Value{Kind: KindNull}
	}

	switch val := v.Export().(type) {
	case float64:
		return Value{Kind: KindNumber, Num: val}
	case int64:
		return Value{Kind: KindNumber, Num: float64(val)}
	case string:
		return Value{Kind: KindString, Str: val}
	case bool:
		return Value{Kind: KindBool, Bool: val}
	default:
		if v.ExportType().Kind().String() == "func" {
			return Value{Kind: KindFunction}
		}
		return Value{Kind: KindObject}
	}
}

func (r *Runtime) Title() string {
	v := r.vm.Get("document")
	if v != nil {
		doc := v.ToObject(r.vm)
		if doc != nil {
			titleVal := doc.Get("__title__")
			if titleVal != nil && !goja.IsUndefined(titleVal) {
				return titleVal.String()
			}
		}
	}
	return r.title
}

func (r *Runtime) Interrupt() {
	r.vm.Interrupt(ErrInterrupted)
}

func (r *Runtime) TimedOut() bool {
	return r != nil && r.timedOut.Load()
}

func (r *Runtime) TakeTimedOut() bool {
	return r != nil && r.timedOut.Swap(false)
}

func (r *Runtime) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.navigationSink = nil
	removeObservers := r.nodeRemovalObservers
	r.nodeRemovalObservers = nil
	r.mu.Unlock()
	for _, removeObserver := range removeObservers {
		removeObserver()
	}

	if state := workerStateOf(r); state != nil {
		state.mu.Lock()
		state.closed = true
		workers := append([]*workerObj(nil), state.workers...)
		sharedWorkers := make([]*sharedWorkerEntry, 0, len(state.shared))
		for _, worker := range state.shared {
			sharedWorkers = append(sharedWorkers, worker)
		}
		state.messages = nil
		state.mu.Unlock()
		for _, worker := range workers {
			worker.mu.Lock()
			worker.terminated = true
			runner := worker.runner
			worker.pending = nil
			worker.mu.Unlock()
			if runner != nil {
				_ = runner.Terminate()
			}
		}
		for _, worker := range sharedWorkers {
			r.releaseSharedWorker(worker)
		}
	}
	if state := swStateOf(r); state != nil {
		state.mu.Lock()
		runners := append([]*localWorkerRunner(nil), state.runners...)
		state.runners = nil
		state.mu.Unlock()
		for _, runner := range runners {
			_ = runner.Terminate()
		}
	}
	r.closeWebSockets()
	r.objectURLMu.Lock()
	clear(r.objectURLs)
	r.objectURLBytes = 0
	r.objectURLMu.Unlock()
	return nil
}
