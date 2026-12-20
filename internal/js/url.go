package js

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/dop251/goja"
)

const (
	maxObjectURLCount = 256
	maxObjectURLBytes = 64 << 20
)

func (r *Runtime) setupURLAPI() {
	spCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		type entry struct{ key, val string }
		entries := make([]entry, 0)
		params := make(map[string][]string)

		rebuild := func() {
			parts := make([]string, 0, len(entries))
			for _, e := range entries {
				parts = append(parts, url.QueryEscape(e.key)+"="+url.QueryEscape(e.val))
			}
			_ = obj.Set("__string__", strings.Join(parts, "&"))
		}

		if len(call.Arguments) >= 1 {
			arg := call.Arguments[0]
			switch v := arg.Export().(type) {
			case string:
				v = strings.TrimPrefix(v, "?")
				for _, part := range strings.Split(v, "&") {
					if part == "" {
						continue
					}
					rawKey, rawVal, _ := strings.Cut(part, "=")
					key, err := url.QueryUnescape(rawKey)
					if err != nil {
						key = rawKey
					}
					val, err := url.QueryUnescape(rawVal)
					if err != nil {
						val = rawVal
					}
					entries = append(entries, entry{key, val})
					params[key] = append(params[key], val)
				}
			case map[string]interface{}:
				keys := make([]string, 0, len(v))
				for k := range v {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					val := fmt.Sprintf("%v", v[k])
					entries = append(entries, entry{k, val})
					params[k] = []string{val}
				}
			}
		}
		rebuild()

		_ = obj.Set("append", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			key := call.Arguments[0].String()
			val := call.Arguments[1].String()
			entries = append(entries, entry{key, val})
			params[key] = append(params[key], val)
			rebuild()
			return goja.Undefined()
		})

		_ = obj.Set("set", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				return goja.Undefined()
			}
			key := call.Arguments[0].String()
			val := call.Arguments[1].String()
			filtered := make([]entry, 0, len(entries))
			for _, e := range entries {
				if e.key != key {
					filtered = append(filtered, e)
				}
			}
			entries = append(filtered, entry{key, val})
			params[key] = []string{val}
			rebuild()
			return goja.Undefined()
		})

		_ = obj.Set("get", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return goja.Null()
			}
			key := call.Arguments[0].String()
			vals, ok := params[key]
			if !ok || len(vals) == 0 {
				return goja.Null()
			}
			return r.vm.ToValue(vals[0])
		})

		_ = obj.Set("getAll", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return r.vm.NewArray()
			}
			key := call.Arguments[0].String()
			vals := params[key]
			arr := r.vm.NewArray()
			for i, v := range vals {
				_ = arr.Set(fmt.Sprintf("%d", i), v)
			}
			return arr
		})

		_ = obj.Set("has", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return r.vm.ToValue(false)
			}
			key := call.Arguments[0].String()
			_, ok := params[key]
			return r.vm.ToValue(ok)
		})

		_ = obj.Set("delete", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return goja.Undefined()
			}
			key := call.Arguments[0].String()
			delete(params, key)
			filtered := make([]entry, 0, len(entries))
			for _, e := range entries {
				if e.key != key {
					filtered = append(filtered, e)
				}
			}
			entries = filtered
			rebuild()
			return goja.Undefined()
		})

		_ = obj.Set("toString", func(call goja.FunctionCall) goja.Value {
			s := obj.Get("__string__")
			if s == nil || goja.IsUndefined(s) {
				return r.vm.ToValue("")
			}
			return r.vm.ToValue(s.String())
		})

		_ = obj.Set("forEach", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 1 {
				return goja.Undefined()
			}
			fn, ok := goja.AssertFunction(call.Arguments[0])
			if !ok {
				return goja.Undefined()
			}
			for _, e := range entries {
				_, _ = fn(goja.Undefined(), r.vm.ToValue(e.val), r.vm.ToValue(e.key), obj)
			}
			return goja.Undefined()
		})

		makeIterator := func(kind int) *goja.Object {
			it := r.vm.NewObject()
			idx := 0
			_ = it.Set("next", func(call goja.FunctionCall) goja.Value {
				res := r.vm.NewObject()
				if idx >= len(entries) {
					_ = res.Set("done", true)
					_ = res.Set("value", goja.Undefined())
					return res
				}
				e := entries[idx]
				idx++
				_ = res.Set("done", false)
				switch kind {
				case 0:
					pair := r.vm.NewArray()
					_ = pair.Set("0", e.key)
					_ = pair.Set("1", e.val)
					_ = res.Set("value", pair)
				case 1:
					_ = res.Set("value", e.key)
				default:
					_ = res.Set("value", e.val)
				}
				return res
			})
			_ = it.DefineDataPropertySymbol(goja.SymIterator, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return it
			}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
			return it
		}

		_ = obj.Set("keys", func(call goja.FunctionCall) goja.Value {
			return makeIterator(1)
		})

		_ = obj.Set("values", func(call goja.FunctionCall) goja.Value {
			return makeIterator(2)
		})

		entriesFn := func(call goja.FunctionCall) goja.Value {
			return makeIterator(0)
		}
		_ = obj.Set("entries", entriesFn)
		_ = obj.DefineDataPropertySymbol(goja.SymIterator, r.vm.ToValue(entriesFn), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)

		_ = obj.Set("sort", func(call goja.FunctionCall) goja.Value {
			sort.SliceStable(entries, func(i, j int) bool {
				return entries[i].key < entries[j].key
			})
			rebuild()
			return goja.Undefined()
		})

		return obj
	}

	spVal := r.vm.ToValue(spCtor)
	_ = r.vm.Set("URLSearchParams", spVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("URLSearchParams", spVal)
		}
	}

	urlCtor := func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("URL requires a url argument"))
		}

		input := call.Arguments[0].String()
		var base string
		if len(call.Arguments) >= 2 {
			base = call.Arguments[1].String()
		}

		var parsed *url.URL
		var err error

		if base != "" {
			baseURL, berr := url.Parse(base)
			if berr != nil {
				panic(r.vm.NewTypeError("Invalid base URL: " + berr.Error()))
			}
			parsed, err = baseURL.Parse(input)
		} else {
			parsed, err = url.Parse(input)
		}

		if err != nil {
			panic(r.vm.NewTypeError("Invalid URL: " + err.Error()))
		}

		obj := call.This

		_ = obj.Set("href", parsed.String())
		_ = obj.Set("protocol", parsed.Scheme+":")
		_ = obj.Set("host", parsed.Host)
		_ = obj.Set("hostname", parsed.Hostname())

		port := parsed.Port()
		_ = obj.Set("port", port)

		_ = obj.Set("pathname", parsed.Path)
		if parsed.Path == "" {
			_ = obj.Set("pathname", "/")
		}

		_ = obj.Set("search", parsed.RawQuery)
		if parsed.RawQuery != "" && !strings.HasPrefix(parsed.RawQuery, "?") {
			_ = obj.Set("search", "?"+parsed.RawQuery)
		}

		_ = obj.Set("hash", parsed.Fragment)
		if parsed.Fragment != "" && !strings.HasPrefix(parsed.Fragment, "#") {
			_ = obj.Set("hash", "#"+parsed.Fragment)
		}

		username := parsed.User.Username()
		_ = obj.Set("username", username)
		password, hasPassword := parsed.User.Password()
		_ = obj.Set("password", password)
		if !hasPassword {
			_ = obj.Set("password", "")
		}

		_ = obj.Set("origin", parsed.Scheme+"://"+parsed.Host)

		spCall := goja.ConstructorCall{This: r.vm.NewObject()}
		if parsed.RawQuery != "" {
			spCall.Arguments = []goja.Value{r.vm.ToValue(parsed.RawQuery)}
		}
		spObj := spCtor(spCall)
		_ = obj.Set("searchParams", spObj)

		_ = obj.Set("toString", func(call goja.FunctionCall) goja.Value {
			return r.vm.ToValue(obj.Get("href").String())
		})

		_ = obj.Set("toJSON", func(call goja.FunctionCall) goja.Value {
			return r.vm.ToValue(obj.Get("href").String())
		})

		return nil
	}

	urlVal := r.vm.ToValue(urlCtor)
	_ = r.vm.Set("URL", urlVal)
	if urlObject, ok := urlVal.(*goja.Object); ok {
		_ = urlObject.Set("createObjectURL", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				panic(r.vm.NewTypeError("URL.createObjectURL requires a Blob"))
			}
			blob, ok := call.Argument(0).(*goja.Object)
			if !ok || r.fileValues[blob] == nil {
				panic(r.vm.NewTypeError("URL.createObjectURL requires a Blob"))
			}
			id := make([]byte, 16)
			if _, err := rand.Read(id); err != nil {
				panic(r.vm.NewGoError(err))
			}
			objectURL := "blob:" + r.windowOrigin() + "/" + hex.EncodeToString(id)
			r.objectURLMu.Lock()
			blobData := r.fileValues[blob].data
			if len(r.objectURLs) >= maxObjectURLCount || int64(len(blobData))+r.objectURLBytes > maxObjectURLBytes {
				r.objectURLMu.Unlock()
				panic(r.newRangeError("Blob object URL storage limit exceeded"))
			}
			r.objectURLs[objectURL] = append([]byte(nil), blobData...)
			r.objectURLBytes += int64(len(blobData))
			r.objectURLMu.Unlock()
			return r.vm.ToValue(objectURL)
		})
		parseArgs := func(args []goja.Value) (*url.URL, bool) {
			if len(args) < 1 {
				return nil, false
			}
			input := args[0].String()
			base := ""
			if len(args) >= 2 {
				base = args[1].String()
			}
			var parsed *url.URL
			var err error
			if base != "" {
				baseURL, berr := url.Parse(base)
				if berr != nil || baseURL.Scheme == "" {
					return nil, false
				}
				parsed, err = baseURL.Parse(input)
			} else {
				parsed, err = url.Parse(input)
			}
			if err != nil || parsed == nil || parsed.Scheme == "" {
				return nil, false
			}
			return parsed, true
		}
		_ = urlObject.Set("canParse", func(call goja.FunctionCall) goja.Value {
			_, ok := parseArgs(call.Arguments)
			return r.vm.ToValue(ok)
		})
		_ = urlObject.Set("parse", func(call goja.FunctionCall) goja.Value {
			if _, ok := parseArgs(call.Arguments); !ok {
				return goja.Null()
			}
			obj := r.vm.NewObject()
			cc := goja.ConstructorCall{This: obj, Arguments: call.Arguments}
			urlCtor(cc)
			return obj
		})
		_ = urlObject.Set("revokeObjectURL", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) != 0 {
				r.objectURLMu.Lock()
				objectURL := call.Argument(0).String()
				if data, ok := r.objectURLs[objectURL]; ok {
					r.objectURLBytes -= int64(len(data))
					delete(r.objectURLs, objectURL)
				}
				r.objectURLMu.Unlock()
			}
			return goja.Undefined()
		})
	}
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("URL", urlVal)
		}
	}
}

func (r *Runtime) objectURLSource(objectURL string) ([]byte, bool) {
	r.objectURLMu.Lock()
	defer r.objectURLMu.Unlock()
	source, ok := r.objectURLs[objectURL]
	return append([]byte(nil), source...), ok
}
