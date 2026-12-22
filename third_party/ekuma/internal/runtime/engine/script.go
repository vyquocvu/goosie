// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"errors"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// SyntaxError is a script that could not be parsed or compiled.
type SyntaxError struct {
	// File is the name of the script.
	File string

	// Line is the 1-based line of the error.
	Line int

	// Column is the 1-based column of the error, counted in code points, or 0 if unknown.
	Column int

	Message string
}

func (e *SyntaxError) Error() string {
	return "SyntaxError: " + e.messageWithPosition()
}

// messageWithPosition returns the message followed by the file, the line, and the column when known.
func (e *SyntaxError) messageWithPosition() string {
	if e.Column > 0 {
		return e.Message + " (" + e.File + ":" + itoa(e.Line) + ":" + itoa(e.Column) + ")"
	}
	return e.Message + " (" + e.File + ":" + itoa(e.Line) + ")"
}

// throwCompileError throws a SyntaxError for err, an error of the parser or the compiler for the source file.
func (cx *ExecutionContext) throwCompileError(file string, err error) {
	if se, ok := errors.AsType[*SyntaxError](toSyntaxError(file, err)); ok {
		cx.ThrowSyntaxError(se.messageWithPosition())
	}
	cx.ThrowSyntaxError(err.Error())
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

// Script is a Script Record.
type Script struct {
	code *heap.FuncProto
}

// ParseScript implements ParseScript for the current realm. file names the script in error
// messages. The error is a [*SyntaxError] when src is not a valid script. poller is called now and
// then during a long parse, and may stop it by panicking. While JavaScript is running, an
// interruption also stops the parse.
func (cx *ExecutionContext) ParseScript(poller poll.Poller, file string, src wtf8.String) (*Script, error) {
	return cx.parseScript(cx.parsePoll(poller), file, src)
}

// ParseUTF8Script is like [ExecutionContext.ParseScript] for UTF-8 source text.
func (cx *ExecutionContext) ParseUTF8Script(poller poll.Poller, file, src string) (*Script, error) {
	p := cx.parsePoll(poller)
	return cx.parseScript(p, file, wtf8.FromValidUTF8(p, src))
}

func (cx *ExecutionContext) parseScript(poller poll.Poller, file string, src wtf8.String) (*Script, error) {
	bc, err := compileScriptCode(poller, file, src)
	if err != nil {
		return nil, err
	}
	return &Script{
		code: cx.link(poller, bc, &scriptOrModule{
			file:  bc.File,
			realm: cx.realm,
		}),
	}, nil
}

// NewScript binds a compiled script to the current realm and takes ownership of its bytecode.
func (cx *ExecutionContext) NewScript(code *bytecode.Func) *Script {
	return &Script{
		code: cx.link(cx.runningPoll(), code, &scriptOrModule{
			file:  code.File,
			realm: cx.realm,
		}),
	}
}

// ScriptEvaluation evaluates s and runs pending jobs. completed reports whether
// the script returned normally before the job checkpoint.
func (s *Script) ScriptEvaluation() (heap.Value, bool, error) {
	cx := executionContextOf(s.code.Realm())
	var completed bool
	value, err := cx.enter(func() heap.Value {
		v := s.CallScript()
		completed = true
		return v
	})
	return value, completed, err
}

// CallScript evaluates s from a running host function and propagates its exception.
func (s *Script) CallScript() heap.Value {
	cx := executionContextOf(s.code.Realm())
	previous := cx.enteredRealm
	cx.enteredRealm = cx.realm
	defer func() { cx.enteredRealm = previous }()
	return cx.Call(cx.newScriptFunction(s.code), heap.RawObjectValue(heap.RealmGlobalThis(&cx.realm.realmPart)))
}

// compileScriptCode parses and compiles the script src. The error is a [*SyntaxError] when src is
// not a valid script. poller, when not nil, is called now and then during a long parse or
// compilation, and may stop it by panicking.
func compileScriptCode(poller poll.Poller, file string, src wtf8.String) (*bytecode.Func, error) {
	file = strings.Clone(file)
	prog, err := parser.ParseScript(src, parser.Options{
		Poll: poller,
	})
	if err != nil {
		return nil, toSyntaxError(file, err)
	}
	bc, err := compiler.CompileScript(poller, prog, file)
	if err != nil {
		return nil, toSyntaxError(file, err)
	}
	return bc, nil
}

// UnboundScript is a script parsed for no particular agent. Any number of agents may bind it with
// [ExecutionContext.BindScript], also at the same time.
type UnboundScript struct {
	file string
	code *bytecode.Func
}

// ParseUnboundScript parses src as the source text of a script for no particular agent. file names
// the script in error messages. The error is a [*SyntaxError] when src is not a valid script.
// poller, when not nil, is called now and then during a long parse, and may stop it by panicking.
func ParseUnboundScript(poller poll.Poller, file, src string) (*UnboundScript, error) {
	file = strings.Clone(file)
	bc, err := compileScriptCode(poller, file, wtf8.FromValidUTF8(poller, src))
	if err != nil {
		return nil, err
	}
	return &UnboundScript{
		file: file,
		code: bc,
	}, nil
}

// BindScript returns the script of u for the current realm, as [ExecutionContext.ParseScript] returns it for
// the source of u.
func (cx *ExecutionContext) BindScript(u *UnboundScript) *Script {
	return &Script{
		code: cx.linkShared(u.code, &scriptOrModule{
			file:  u.file,
			realm: cx.realm,
		}),
	}
}

// compileFunction compiles the function of [parser.ParseFunction] into a script that evaluates
// to it, linked with script as its [[ScriptOrModule]].
func (cx *ExecutionContext) compileFunction(file string, params, body wtf8.String, kind parser.FunctionKind, script *scriptOrModule) (*heap.FuncProto, error) {
	prog, err := parser.ParseFunction(params, body, kind, parser.Options{
		Poll: cx,
	})
	if err != nil {
		return nil, toSyntaxError(file, err)
	}
	bc, err := compiler.CompileFunction(cx, prog, file)
	if err != nil {
		return nil, toSyntaxError(file, err)
	}
	// The function has the active ScriptOrModule of its creation.
	return cx.link(cx, bc, script), nil
}

// toSyntaxError converts an error of the parser or the compiler for the source file to a
// [*SyntaxError].
func toSyntaxError(file string, err error) error {
	if pe, ok := errors.AsType[*parser.Error](err); ok {
		return &SyntaxError{
			File:    file,
			Line:    pe.Line,
			Column:  pe.Column,
			Message: pe.Message,
		}
	}
	if ce, ok := errors.AsType[*compiler.Error](err); ok {
		return &SyntaxError{
			File:    file,
			Line:    ce.Line,
			Column:  ce.Column,
			Message: ce.Message,
		}
	}
	return err
}

// newScriptFunction returns the function that runs the script fp.
func (cx *ExecutionContext) newScriptFunction(fp *heap.FuncProto) *heap.Object {
	return heap.NewScriptFunction(heap.RealmFunctionShape(&cx.realm.realmPart), fp, nil, nil)
}
