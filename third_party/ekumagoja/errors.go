package goja

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hajimehoshi/ekuma"
)

// Program represents a compiled JavaScript program.
type Program struct {
	name   string
	src    string
	strict bool
}

// Compile parses and compiles a JavaScript program.
func Compile(name, src string, strict bool) (*Program, error) {
	// Validate syntax early using ekuma.ParseUnboundScript so compile-time SyntaxErrors
	// are reported during Compile() just like Goja.
	body := src
	if strict && !strings.HasPrefix(strings.TrimSpace(src), `"use strict"`) && !strings.HasPrefix(strings.TrimSpace(src), `'use strict'`) {
		body = "\"use strict\";\n" + src
	}
	if _, err := ekuma.ParseUnboundScript(bgCtx(), name, body); err != nil {
		return nil, err
	}
	return &Program{name: name, src: body, strict: strict}, nil
}

// Position describes a source position in a stack frame.
type Position struct {
	Filename string
	Line     int
	Column   int
}

func (p Position) String() string {
	if p.Filename == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Column)
	}
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

// StackFrame represents a single frame in a JS call stack.
type StackFrame struct {
	srcName  string
	funcName string
	pos      Position
}

func (f *StackFrame) SrcName() string {
	if f.srcName == "" {
		return "<native>"
	}
	return f.srcName
}

func (f *StackFrame) FuncName() string {
	if f.funcName == "" {
		return "<anonymous>"
	}
	return f.funcName
}

func (f *StackFrame) Position() Position {
	return f.pos
}

// Exception represents an uncaught JavaScript exception.
type Exception struct {
	val   Value
	msg   string
	err   error
	stack []StackFrame
}

func (e *Exception) Value() Value {
	if e == nil {
		return _undefined
	}
	return e.val
}

func (e *Exception) String() string {
	if e == nil {
		return ""
	}
	if e.msg != "" {
		return e.msg
	}
	if e.val != nil {
		return e.val.String()
	}
	return "Exception"
}

func (e *Exception) Error() string {
	return e.String()
}

func (e *Exception) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func (e *Exception) Stack() []StackFrame {
	if e == nil {
		return nil
	}
	return e.stack
}

// InterruptedError is returned when execution is stopped via Runtime.Interrupt.
type InterruptedError struct {
	val any
}

func (e *InterruptedError) Value() interface{} {
	if e == nil {
		return nil
	}
	return e.val
}

func (e *InterruptedError) Unwrap() error {
	if e == nil {
		return nil
	}
	if err, ok := e.val.(error); ok {
		return err
	}
	return nil
}

func (e *InterruptedError) String() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%v", e.val)
}

func (e *InterruptedError) Error() string {
	return e.String()
}

// StackOverflowError is returned when the JS call stack overflows.
type StackOverflowError struct {
	Exception
}

func (e *StackOverflowError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	return "RangeError: Maximum call stack size exceeded"
}

// convertEkumaError translates an ekuma execution error into Goja's error types.
func (r *Runtime) convertEkumaError(err error) error {
	if err == nil {
		return nil
	}
	// Check if interrupted via context cancellation.
	r.mu.Lock()
	interrupted := r.interrupted
	interruptVal := r.interruptVal
	if interrupted && r.execDepth == 0 {
		r.interrupted = false
		r.interruptVal = nil
	}
	r.mu.Unlock()
	if interrupted {
		return &InterruptedError{val: interruptVal}
	}
	var se *ekuma.ScriptError
	if errors.As(err, &se) {
		val := r.fromEkuma(se.Value)
		msg := se.Error()
		if obj, ok := val.(*Object); ok {
			nameVal := obj.Get("name")
			msgVal := obj.Get("message")
			if nameVal != nil && !IsUndefined(nameVal) && nameVal.String() != "" {
				if msgVal != nil && !IsUndefined(msgVal) && msgVal.String() != "" {
					msg = nameVal.String() + ": " + msgVal.String()
				} else {
					msg = nameVal.String()
				}
			}
			if name := obj.Get("name"); name != nil && name.String() == "RangeError" {
				if m := obj.Get("message"); m != nil && strings.Contains(strings.ToLower(m.String()), "stack") {
					return &StackOverflowError{
						Exception: Exception{val: val, msg: msg, err: se.Unwrap()},
					}
				}
			}
		}
		return &Exception{
			val: val,
			msg: msg,
			err: se.Unwrap(),
		}
	}
	var synErr *ekuma.SyntaxError
	if errors.As(err, &synErr) {
		return &Exception{
			val: valueString(synErr.Error()),
			msg: synErr.Error(),
			err: synErr,
		}
	}
	return err
}
