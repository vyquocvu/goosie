package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
)

func (r *Runtime) installStringReflection(p *goja.Object, prop, attr string) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		value, _ := node.NullAttribute(attr)
		return r.wtf8StringValue(value)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		value := jsValueWTF8(call.Argument(0))
		r.setReflectedAttribute(node, attr, value, true)
		if attr == "id" {
			r.installWindowNamedProperty(value)
		}
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installBoolReflection(p *goja.Object, prop, attr string) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(false)
		}
		_, present := node.NullAttribute(attr)
		return r.vm.ToValue(present)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, "", call.Argument(0).ToBoolean())
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installKeywordReflection(p *goja.Object, prop, attr string, keywords []string, invalidDefault string) {
	canonical := make(map[string]string, len(keywords))
	for _, keyword := range keywords {
		canonical[keyword] = keyword
	}
	r.installEnumeratedReflection(p, prop, attr, canonical, invalidDefault)
}

func (r *Runtime) installEnumeratedReflection(p *goja.Object, prop, attr string, canonical map[string]string, invalidDefault string) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		raw, _ := node.NullAttribute(attr)
		if raw == "" {
			return r.vm.ToValue("")
		}
		if value, ok := canonical[asciiLowerString(raw)]; ok {
			return r.vm.ToValue(value)
		}
		return r.vm.ToValue(invalidDefault)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, call.Argument(0).String(), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

type longSetter func(v int64) (int64, *goja.Object)

func (r *Runtime) installUnsignedReflection(p *goja.Object, prop, attr string, def int64, check longSetter) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(def)
		}
		raw, _ := node.NullAttribute(attr)
		v, ok := parseHTMLUnsigned(raw)
		if !ok {
			return r.vm.ToValue(def)
		}
		return r.vm.ToValue(v)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		v := call.Argument(0).ToInteger()
		if check != nil {
			var throw *goja.Object
			v, throw = check(v)
			if throw != nil {
				panic(throw)
			}
		}
		if v < 0 {
			v = 0
		}
		r.setReflectedAttribute(node, attr, strconv.FormatInt(v, 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installClampedUnsignedReflection(p *goja.Object, prop, attr string, def, minVal, maxVal int64) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(def)
		}
		raw, _ := node.NullAttribute(attr)
		v, ok := parseHTMLNonNegativeClamped(raw, maxVal)
		if !ok {
			return r.vm.ToValue(def)
		}
		if v < minVal {
			return r.vm.ToValue(minVal)
		}
		return r.vm.ToValue(v)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		v := call.Argument(0).ToInteger()
		if v < minVal {
			v = minVal
		} else if v > maxVal {
			v = maxVal
		}
		r.setReflectedAttribute(node, attr, strconv.FormatInt(v, 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func parseHTMLNonNegativeClamped(s string, maxVal int64) (int64, bool) {
	s = strings.TrimLeft(s, " \t\n\r\f")
	if s == "" {
		return 0, false
	}
	i := 0
	if s[0] == '+' {
		i++
	} else if s[0] == '-' {
		return 0, false
	}
	start := i
	var n int64
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if n <= maxVal {
			n = n*10 + int64(s[i]-'0')
			if n > maxVal {
				n = maxVal
			}
		}
		i++
	}
	if i == start {
		return 0, false
	}
	return n, true
}

func (r *Runtime) installLongReflection(p *goja.Object, prop, attr string, def int64) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(def)
		}
		raw, _ := node.NullAttribute(attr)
		v, ok := parseHTMLInteger(raw)
		if !ok {
			return r.vm.ToValue(def)
		}
		return r.vm.ToValue(v)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, strconv.FormatInt(call.Argument(0).ToInteger(), 10), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) installEnumReflection(p *goja.Object, prop, attr, def string, values []string) {
	allowed := make(map[string]bool, len(values))
	for _, v := range values {
		allowed[v] = true
	}
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(def)
		}
		value, _ := node.NullAttribute(attr)
		raw := asciiLowerString(value)
		if allowed[raw] {
			return r.vm.ToValue(raw)
		}
		return r.vm.ToValue(def)
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, call.Argument(0).String(), true)
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func asciiLowerString(value string) string {
	bytes := []byte(value)
	for i, b := range bytes {
		if b >= 'A' && b <= 'Z' {
			bytes[i] = b + ('a' - 'A')
		}
	}
	return string(bytes)
}

func asciiUpperString(value string) string {
	bytes := []byte(value)
	for i, b := range bytes {
		if b >= 'a' && b <= 'z' {
			bytes[i] = b - ('a' - 'A')
		}
	}
	return string(bytes)
}

func (r *Runtime) installURLReflection(p *goja.Object, prop, attr string) {
	getter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		raw, present := node.NullAttribute(attr)
		if !present {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.resolveURLString(raw))
	})
	setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.setReflectedAttribute(node, attr, call.Argument(0).String(), true)
		if node.Data == "iframe" && attr == "src" && r.nodeIsLive(node) {
			r.queueIFrameLoad(node)
		}
		if node.Data == "script" && attr == "src" && node.IsConnected() {
			r.queueDynamicScript(node)
		}
		if node.Data == "link" && attr == "href" && node.IsConnected() {
			r.queueDynamicLink(node)
		}
		return goja.Undefined()
	})
	_ = p.DefineAccessorProperty(prop, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func parseHTMLInteger(s string) (int64, bool) {
	s = strings.TrimLeft(s, " \t\n\r\f")
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseHTMLUnsigned(s string) (int64, bool) {
	s = strings.TrimLeft(s, " \t\n\r\f")
	if s == "" {
		return 0, false
	}
	i := 0
	if s[0] == '+' {
		i++
	} else if s[0] == '-' {
		return 0, false
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n, err := strconv.ParseInt(s[start:i], 10, 64)
	if err != nil || n > math.MaxUint32 {
		return 0, false
	}
	return n, true
}
