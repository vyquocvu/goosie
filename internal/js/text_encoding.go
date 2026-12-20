package js

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dop251/goja"
)

func (r *Runtime) setupTextEncoding() {
	r.setupCompressionStreams()
	r.setupStreams()
	encoderCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		_ = obj.Set("encoding", "utf-8")

		_ = obj.Set("encode", func(call goja.FunctionCall) goja.Value {
			var input string
			if len(call.Arguments) >= 1 {
				input = call.Arguments[0].String()
			}
			bytes := []byte(input)
			return r.newUint8Array(bytes)
		})

		_ = obj.Set("encodeInto", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			input := call.Arguments[0].String()
			dest := call.Arguments[1]
			if dest == nil || goja.IsUndefined(dest) {
				return goja.Undefined()
			}
			destObj, ok := dest.(*goja.Object)
			if !ok {
				return goja.Undefined()
			}

			bytes := []byte(input)
			read := len(bytes)
			written := len(bytes)

			for i, b := range bytes {
				_ = destObj.Set(fmt.Sprintf("%d", i), int(b))
			}

			result := r.vm.NewObject()
			_ = result.Set("read", read)
			_ = result.Set("written", written)
			return result
		})

		return nil
	}

	encVal := r.vm.ToValue(encoderCtor)
	_ = r.vm.Set("TextEncoder", encVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("TextEncoder", encVal)
		}
	}

	decoderCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		encoding := "utf-8"
		if len(call.Arguments) >= 1 {
			encoding = strings.ToLower(call.Arguments[0].String())
		}
		_ = obj.Set("encoding", encoding)
		_ = obj.Set("fatal", false)
		_ = obj.Set("ignoreBOM", false)

		_ = obj.Set("decode", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return r.vm.ToValue("")
			}

			arg := call.Arguments[0]
			var bytes []byte

			if arrObj, ok := arg.(*goja.Object); ok {
				lengthVal := arrObj.Get("length")
				if lengthVal == nil || goja.IsUndefined(lengthVal) {
					return r.vm.ToValue("")
				}
				length := int(lengthVal.ToInteger())
				bytes = make([]byte, length)
				for i := 0; i < length; i++ {
					val := arrObj.Get(fmt.Sprintf("%d", i))
					if val != nil && !goja.IsUndefined(val) {
						bytes[i] = byte(val.ToInteger())
					}
				}
			}

			switch encoding {
			case "utf-16le":
				if len(bytes) >= 2 {
					u16s := make([]uint16, len(bytes)/2)
					for i := range u16s {
						u16s[i] = binary.LittleEndian.Uint16(bytes[i*2 : i*2+2])
					}
					runes := utf16.Decode(u16s)
					return r.vm.ToValue(string(runes))
				}
				return r.vm.ToValue("")
			case "utf-16be":
				if len(bytes) >= 2 {
					u16s := make([]uint16, len(bytes)/2)
					for i := range u16s {
						u16s[i] = binary.BigEndian.Uint16(bytes[i*2 : i*2+2])
					}
					runes := utf16.Decode(u16s)
					return r.vm.ToValue(string(runes))
				}
				return r.vm.ToValue("")
			default:
				if utf8.Valid(bytes) {
					return r.vm.ToValue(string(bytes))
				}
				var sb strings.Builder
				for len(bytes) > 0 {
					r, size := utf8.DecodeRune(bytes)
					if r == utf8.RuneError && size == 1 {
						sb.WriteRune('\uFFFD')
					} else {
						sb.WriteRune(r)
					}
					bytes = bytes[size:]
				}
				return r.vm.ToValue(sb.String())
			}
		})

		return nil
	}

	decVal := r.vm.ToValue(decoderCtor)
	_ = r.vm.Set("TextDecoder", decVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("TextDecoder", decVal)
		}
	}

	_ = r.installGlobal("btoa", r.vm.ToValue(r.base64Encode))
	_ = r.installGlobal("atob", r.vm.ToValue(r.base64Decode))
}

func (r *Runtime) installGlobal(name string, val goja.Value) error {
	if err := r.vm.Set(name, val); err != nil {
		return err
	}
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set(name, val)
		}
	}
	return nil
}

func (r *Runtime) base64Encode(call goja.FunctionCall) goja.Value {
	var input string
	if len(call.Arguments) >= 1 {
		input = call.Arguments[0].String()
	}
	octets := make([]byte, 0, len(input))
	for _, ru := range input {
		if ru > 0xFF {
			panic(r.newDOMExceptionValue("InvalidCharacterError", "The string to be encoded contains characters outside of the Latin1 range."))
		}
		octets = append(octets, byte(ru))
	}
	return r.vm.ToValue(base64.StdEncoding.EncodeToString(octets))
}

func (r *Runtime) base64Decode(call goja.FunctionCall) goja.Value {
	var input string
	if len(call.Arguments) >= 1 {
		input = call.Arguments[0].String()
	}
	var compact strings.Builder
	for _, ru := range input {
		switch ru {
		case ' ', '\t', '\n', '\r', '\f':
			continue
		default:
			compact.WriteRune(ru)
		}
	}
	data := compact.String()
	if len(data) == 0 {
		return r.vm.ToValue("")
	}
	if len(data)%4 == 1 {
		panic(r.newDOMExceptionValue("InvalidCharacterError", "The string to be decoded is not correctly encoded."))
	}
	if pad := len(data) % 4; pad != 0 {
		data += strings.Repeat("=", 4-pad)
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		panic(r.newDOMExceptionValue("InvalidCharacterError", "The string to be decoded is not correctly encoded."))
	}
	runes := make([]rune, len(decoded))
	for i, b := range decoded {
		runes[i] = rune(b)
	}
	return r.vm.ToValue(string(runes))
}
