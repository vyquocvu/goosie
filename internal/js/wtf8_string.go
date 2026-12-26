package js

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dop251/goja"
)

func jsValueWTF8(v goja.Value) string {
	if v == nil {
		return ""
	}
	s := v.ToString()
	raw := s.String()
	if !strings.Contains(raw, "\uFFFD") {
		return raw
	}
	gs, ok := s.(goja.String)
	if !ok {
		return raw
	}
	n := gs.Length()
	hasSurrogate := false
	for i := 0; i < n; i++ {
		if c := gs.CharAt(i); c >= 0xD800 && c <= 0xDFFF {
			hasSurrogate = true
			break
		}
	}
	if !hasSurrogate {
		return raw
	}
	units := make([]uint16, n)
	for i := range units {
		units[i] = gs.CharAt(i)
	}
	return encodeWTF8(units)
}

func encodeWTF8(units []uint16) string {
	buf := make([]byte, 0, len(units)*3)
	for i := 0; i < len(units); {
		c := units[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
			buf = utf8.AppendRune(buf, utf16.DecodeRune(rune(c), rune(units[i+1])))
			i += 2
			continue
		}
		if c >= 0xD800 && c <= 0xDFFF {
			buf = append(buf, byte(0xE0|c>>12), byte(0x80|c>>6&0x3F), byte(0x80|c&0x3F))
			i++
			continue
		}
		buf = utf8.AppendRune(buf, rune(c))
		i++
	}
	return string(buf)
}

func toUSVString(s string) string {
	if !wtf8HasSurrogate(s) && utf8.ValidString(s) {
		return s
	}
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			buf = utf8.AppendRune(buf, '\uFFFD')
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size <= 1 {
			buf = utf8.AppendRune(buf, '\uFFFD')
			i++
			continue
		}
		buf = append(buf, s[i:i+size]...)
		i += size
	}
	return string(buf)
}

func (r *Runtime) wtf8StringValue(s string) goja.Value {
	if !wtf8HasSurrogate(s) {
		return r.vm.ToValue(s)
	}
	units := decodeWTF8(s)
	if units == nil {
		return r.vm.ToValue(s)
	}
	return goja.StringFromUTF16(units)
}

func wtf8HasSurrogate(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			return true
		}
	}
	return false
}

func decodeWTF8(s string) []uint16 {
	if !wtf8HasSurrogate(s) {
		return nil
	}
	units := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			units = append(units, uint16(s[i]&0x0F)<<12|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 0 {
			size = 1
		}
		if r > 0xFFFF {
			first, second := utf16.EncodeRune(r)
			units = append(units, uint16(first), uint16(second))
		} else {
			units = append(units, uint16(r))
		}
		i += size
	}
	return units
}
