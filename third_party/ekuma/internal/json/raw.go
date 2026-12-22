// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package json

import (
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// RawJSON implements JSON.rawJSON.
func RawJSON(cx *engine.ExecutionContext, text value.Value) value.Value {
	s := cx.CopyString(cx.ToStringValue(text))
	str := s.String()
	if str == "" || isSpace(str[0]) || isSpace(str[len(str)-1]) {
		cx.ThrowSyntaxError("JSON.rawJSON: the text must not be empty or start or end with whitespace")
	}
	if str[0] == '{' || str[0] == '[' {
		cx.ThrowSyntaxError("JSON.rawJSON: the text must be a primitive value")
	}
	if pos, ok := valid(cx, str); !ok {
		cx.ThrowSyntaxError("JSON.rawJSON: unexpected character in JSON at position " + strconv.Itoa(wtf8.Len(cx, str[:pos])))
	}
	// The object is frozen: its only property is read-only and it accepts no others.
	o := cx.NewRawJSONObject()
	cx.Define(o, cx.Intern("rawJSON"), s, value.FlagEnumerable)
	cx.PreventExtensions(o)
	return value.ObjectValue(o)
}

// IsRawJSON implements JSON.isRawJSON.
func IsRawJSON(v value.Value) bool {
	return v.IsObject() && v.Object().IsRawJSON()
}
