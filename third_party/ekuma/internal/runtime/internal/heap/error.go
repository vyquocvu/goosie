// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"cmp"
	"strconv"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type errorKind uint8

const (
	errorKindUncaught errorKind = iota
	errorKindWTF8
	errorKindErrorData
	errorKindString
	errorKindPrimitive
)

// Error is a JavaScript exception that reached Go.
type Error struct {
	// Value is the thrown value.
	Value Value

	kind  errorKind
	raw   wtf8.String
	data  *ErrorData
	goErr error
	once  sync.Once
	msg   string
}

func (e *Error) Error() string {
	e.once.Do(func() {
		switch e.kind {
		case errorKindWTF8:
			e.msg = wtf8.ToClonedValidUTF8(nil, e.raw)
		case errorKindErrorData:
			e.msg = wtf8.ToClonedValidUTF8(nil, e.data.stackStringUnpolled())
		case errorKindString:
			e.msg = "uncaught " + wtf8.DisplayUTF8(e.raw)
		case errorKindPrimitive:
			e.msg = "uncaught " + DisplayString(e.Value)
		default:
			e.msg = "uncaught exception"
		}
	})
	return e.msg
}

// GoError returns the Go error that the thrown value was made from, or nil when it was not.
func (e *Error) GoError() error {
	return e.goErr
}

// SpaceErrorOf returns the Go error for the thrown value v.
func SpaceErrorOf(sp *Space, v Value) *Error {
	e := &Error{
		Value: v,
	}
	switch {
	case v.IsObject():
		d, hasData := errorData(v)
		if hasData {
			e.goErr = d.goErr
		}
		if s, ok := DiagnosticDataProperty(v.o, sp.Key(KeyStack)); ok && s.IsString() {
			e.kind = errorKindWTF8
			e.raw = s.String()
		} else if hasData {
			e.kind = errorKindErrorData
			e.data = d
		} else if s, ok := DiagnosticDataProperty(v.o, sp.Key(KeyMessage)); ok && s.IsString() {
			e.kind = errorKindWTF8
			e.raw = s.String()
		}
	case v.IsString():
		e.kind = errorKindString
		e.raw = v.String()
	default:
		e.kind = errorKindPrimitive
	}
	return e
}

// ErrorData is the internal state of an error object that has a recorded stack trace.
type ErrorData struct {
	mu    sync.Mutex
	stack wtf8.String

	// pending is set until stack is formatted from name, msg and calls.
	pending bool

	// name and msg begin the stack trace, and calls are its lines.
	name  wtf8.String
	msg   wtf8.String
	calls []StackCall

	// goErr is the Go error that the error object was made from, or nil.
	goErr error
}

// NewErrorData returns a pending ErrorData with the given name and message.
func NewErrorData(name, msg wtf8.String) *ErrorData {
	return &ErrorData{
		pending: true,
		name:    name,
		msg:     msg,
	}
}

func (d *ErrorData) SetGoErr(err error)         { d.goErr = err }
func (d *ErrorData) SetCalls(calls []StackCall) { d.calls = calls }

// IsError reports whether v is an object with an [[ErrorData]] internal slot.
func IsError(v Value) bool {
	return v.IsObject() && v.o.class == ClassError
}

func (d *ErrorData) stackString(r *RealmPart) wtf8.String {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pending {
		var poller poll.Poller
		if r != nil {
			poller = r
		}
		d.stack = formatStack(poller, d.name, d.msg, d.calls, limits.MaxStringLength)
		d.pending = false
		d.name, d.msg, d.calls = "", "", nil
	}
	return d.stack
}

func (d *ErrorData) stackStringUnpolled() wtf8.String {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pending {
		d.stack = formatStack(nil, d.name, d.msg, d.calls, limits.MaxStringLength)
		d.pending = false
		d.name, d.msg, d.calls = "", "", nil
	}
	return d.stack
}

// errorData returns the ErrorData internal state of v when v is an error object with one.
func errorData(v Value) (*ErrorData, bool) {
	if !IsError(v) {
		return nil, false
	}
	d, ok := ObjectExtState(v.o).(*ErrorData)
	return d, ok
}

// ErrorStack returns the stack trace that agent.RecordStack recorded for the error object v,
// polling r during long source position scans.
func (r *RealmPart) ErrorStack(v Value) (wtf8.String, bool) {
	if !IsError(v) {
		return "", false
	}
	d, ok := ObjectExtState(v.o).(*ErrorData)
	if !ok {
		return "", false
	}
	return d.stackString(r), true
}

// GoError returns the Go error that v was made from by ExecutionContext.NewGoError, or nil when it was not.
func GoError(v Value) error {
	if !IsError(v) {
		return nil
	}
	if d, ok := ObjectExtState(v.o).(*ErrorData); ok {
		return d.goErr
	}
	return nil
}

// StackCall is a line of a stack trace.
type StackCall struct {
	// File is the source file name for a script frame, or empty.
	File string

	// Name is the name of the function.
	Name wtf8.String

	// Recv is the type name of the receiver of a method call, or empty.
	Recv wtf8.String

	// Line and Column are the 1-based source line and code-point column, or zero when unknown.
	Line   int
	Column int

	// IsScript reports whether the frame is a JavaScript function rather than a native function.
	IsScript bool

	IsNew bool
}

const stackFramePrefix = "\n    at "

// Fields are separated by ASCII, so surrogate pairs cannot span them.
type stackText struct {
	out       strings.Builder
	remaining int
}

func (b *stackText) add(poller poll.Poller, s string) {
	if b.remaining == 0 {
		return
	}
	if len(s) >= b.remaining {
		s = Clip(s, b.remaining, "")
		b.remaining = 0
	} else {
		b.remaining -= len(s)
	}
	for poller != nil && len(s) > poll.Interval {
		b.out.WriteString(s[:poll.Interval])
		s = s[poll.Interval:]
		poller.Poll()
	}
	b.out.WriteString(s)
}

func (b *stackText) addInt(n int) {
	var buf [20]byte
	digits := strconv.AppendInt(buf[:0], int64(n), 10)
	b.out.Write(digits[:min(len(digits), b.remaining)])
	b.remaining = max(0, b.remaining-len(digits))
}

func formatStack(poller poll.Poller, name, msg wtf8.String, calls []StackCall, limit int) wtf8.String {
	b := stackText{
		remaining: limit,
	}
	b.out.Grow(min(limit, min(len(name), 1024)+min(len(msg), 1024)+2+32*min(len(calls), 32)))
	b.add(poller, string(name))
	if msg != "" {
		b.add(poller, ": ")
		b.add(poller, string(msg))
	}
	var pacer poll.Pacer
	for i := range calls {
		pacer.Step(poller)
		if b.remaining == 0 {
			break
		}
		calls[i].write(poller, &b)
	}
	return wtf8.String(b.out.String())
}

// maxFrameName is the length in bytes up to which a stack trace shows a name.
const maxFrameName = 1 << 10

// ClipFrameName returns a detached copy of s clipped to the maximum stack frame name length.
func ClipFrameName(poller poll.Poller, s wtf8.String) wtf8.String {
	if len(s) == 0 {
		return ""
	}
	if len(s) > maxFrameName {
		return Clip(s, maxFrameName, "...")
	}
	return wtf8.Clone(poller, s)
}

// writeHeader writes the frame prefix and function name to b. It returns whether a file
// location follows and whether it must be closed with ')'.
func (c *StackCall) writeHeader(poller poll.Poller, b *stackText) (more, parens bool) {
	b.add(poller, stackFramePrefix)
	name := Clip(c.Name, maxFrameName, "...")
	switch {
	case c.IsNew:
		b.add(poller, "new ")
		name = cmp.Or(name, "<anonymous>")
	case c.Recv != "":
		b.add(poller, string(Clip(c.Recv, maxFrameName, "...")))
		b.add(poller, ".")
		name = cmp.Or(name, "<anonymous>")
	}
	if name != "" {
		b.add(poller, string(name))
		if c.IsScript && c.File == "" {
			return false, false
		}
		b.add(poller, " (")
		return true, true
	}
	return true, false
}

// writeLocation finishes writing a stack frame line using the computed source position.
func writeLocation(poller poll.Poller, b *stackText, file string, line, column int, parens bool) {
	if file != "" {
		prefix := Clip(file, b.remaining, "")
		b.add(poller, string(wtf8.FromValidUTF8(poller, prefix)))
		if len(prefix) < len(file) {
			b.remaining = 0
			return
		}
		if line > 0 {
			b.add(poller, ":")
			b.addInt(line)
			b.add(poller, ":")
			b.addInt(column)
		}
	} else {
		b.add(poller, "<anonymous>")
	}
	if parens {
		b.add(poller, ")")
	}
}

func (c *StackCall) write(poller poll.Poller, b *stackText) {
	more, parens := c.writeHeader(poller, b)
	if !more || b.remaining == 0 {
		return
	}
	if c.IsScript && c.File != "" {
		writeLocation(poller, b, c.File, c.Line, c.Column, parens)
		return
	}
	writeLocation(poller, b, "", 0, 0, parens)
}
