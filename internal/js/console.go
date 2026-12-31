package js

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dop251/goja"
)

type ConsoleEntry struct {
	Level     string
	Message   string
	Timestamp time.Time
}

func (r *Runtime) recordConsole(level, msg string) {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	if len(r.consoleLogs) >= maxConsoleEntries {
		copy(r.consoleLogs, r.consoleLogs[1:])
		r.consoleLogs[len(r.consoleLogs)-1] = ConsoleEntry{Level: level, Message: msg, Timestamp: time.Now()}
		return
	}
	r.consoleLogs = append(r.consoleLogs, ConsoleEntry{Level: level, Message: msg, Timestamp: time.Now()})
}

func (r *Runtime) ConsoleLogs() []ConsoleEntry {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	out := make([]ConsoleEntry, len(r.consoleLogs))
	copy(out, r.consoleLogs)
	return out
}

func (r *Runtime) ClearConsoleLogs() {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	r.consoleLogs = nil
}

func (r *Runtime) setupConsole(w io.Writer) {
	r.consoleOut = w
	_ = r.vm.Set("console", r.newConsole())
}

func (r *Runtime) newConsole() *goja.Object {
	w := r.consoleOut
	if w == nil {
		w = io.Discard
	}
	console := r.vm.NewObject()
	makeLogFn := func(level string) func(...goja.Value) {
		return func(args ...goja.Value) {
			parts := make([]string, len(args))
			for i, arg := range args {
				parts[i] = formatConsoleArg(arg)
			}
			msg := strings.Join(parts, " ")
			r.recordConsole(level, msg)
			fmt.Fprintln(w, msg)
		}
	}
	_ = console.Set("log", makeLogFn("log"))
	_ = console.Set("warn", makeLogFn("warn"))
	_ = console.Set("error", makeLogFn("error"))
	_ = console.Set("info", makeLogFn("info"))
	_ = console.Set("debug", makeLogFn("debug"))
	_ = console.Set("assert", func(args ...goja.Value) {
		if len(args) > 0 && args[0] != nil && args[0].ToBoolean() {
			return
		}
		msg := "Assertion failed"
		if len(args) > 1 {
			parts := make([]string, len(args)-1)
			for i, arg := range args[1:] {
				parts[i] = formatConsoleArg(arg)
			}
			msg = "Assertion failed: " + strings.Join(parts, " ")
		}
		r.recordConsole("error", msg)
		fmt.Fprintln(w, msg)
	})
	_ = console.Set("clear", func() {
		r.ClearConsoleLogs()
	})
	return console
}

func formatConsoleArg(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	return v.String()
}
