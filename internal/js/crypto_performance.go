package js

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

func (r *Runtime) setupCrypto() {
	cryptoObj := r.vm.NewObject()

	_ = cryptoObj.Set("getRandomValues", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("getRandomValues requires 1 argument"))
		}

		arg := call.Arguments[0]
		arrObj, ok := arg.(*goja.Object)
		if !ok {
			panic(r.vm.NewTypeError("getRandomValues argument must be a typed array"))
		}

		lengthVal := arrObj.Get("length")
		if lengthVal == nil || goja.IsUndefined(lengthVal) {
			panic(r.vm.NewTypeError("getRandomValues argument must have a length"))
		}
		length := int(lengthVal.ToInteger())

		if length > 65536 {
			panic(r.vm.NewTypeError("getRandomValues: requested length exceeds 65536 bytes"))
		}

		buf := make([]byte, length)
		if _, err := rand.Read(buf); err != nil {
			panic(r.vm.ToValue("getRandomValues failed"))
		}

		for i := 0; i < length; i++ {
			_ = arrObj.Set(fmt.Sprintf("%d", i), int(buf[i]))
		}

		return arrObj
	})

	_ = cryptoObj.Set("randomUUID", func(call goja.FunctionCall) goja.Value {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			panic(r.vm.ToValue("crypto.randomUUID failed"))
		}
		raw[6] = (raw[6] & 0x0f) | 0x40
		raw[8] = (raw[8] & 0x3f) | 0x80
		return r.vm.ToValue(fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]))
	})

	subtleObj := r.vm.NewObject()
	_ = subtleObj.Set("digest", func(call goja.FunctionCall) goja.Value {
		promise := r.newPromiseObj()
		if len(call.Arguments) < 2 {
			r.rejectPromise(promise, r.vm.NewTypeError("Failed to execute 'digest' on 'SubtleCrypto': 2 arguments required"))
			return promise.obj
		}
		var name string
		if algorithm, ok := call.Arguments[0].(*goja.Object); ok {
			if nameValue := algorithm.Get("name"); nameValue != nil && !goja.IsUndefined(nameValue) {
				name = nameValue.String()
			}
		} else if !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			name = call.Arguments[0].String()
		}
		data, ok := r.bufferSourceBytes(call.Arguments[1])
		if !ok {
			r.rejectPromise(promise, r.vm.NewTypeError("Failed to execute 'digest' on 'SubtleCrypto': data is not a BufferSource"))
			return promise.obj
		}
		normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(name), "-", ""))
		var sum []byte
		switch normalized {
		case "SHA1":
			value := sha1.Sum(data)
			sum = value[:]
		case "SHA256":
			value := sha256.Sum256(data)
			sum = value[:]
		case "SHA384":
			value := sha512.Sum384(data)
			sum = value[:]
		case "SHA512":
			value := sha512.Sum512(data)
			sum = value[:]
		default:
			r.rejectPromise(promise, r.domError("NotSupportedError", fmt.Sprintf("digest: unsupported algorithm '%s'", name)))
			return promise.obj
		}
		r.resolvePromise(promise, r.vm.ToValue(r.vm.NewArrayBuffer(bytes.Clone(sum))))
		return promise.obj
	})
	_ = cryptoObj.Set("subtle", subtleObj)

	_ = r.vm.Set("crypto", cryptoObj)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("crypto", cryptoObj)
		}
	}
}

func (r *Runtime) bufferSourceBytes(value goja.Value) ([]byte, bool) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil, false
	}
	obj, ok := value.(*goja.Object)
	if !ok {
		return nil, false
	}
	if isArrayBufferObject(r.vm, obj) {
		if buffer, ok := obj.Export().(goja.ArrayBuffer); ok && !buffer.Detached() {
			return bytes.Clone(buffer.Bytes()), true
		}
		return nil, false
	}
	if !r.isBufferSource(obj) || r.bufferSourceDetached(obj) {
		return nil, false
	}
	var data []byte
	if err := r.vm.ExportTo(obj, &data); err != nil {
		return nil, false
	}
	return bytes.Clone(data), true
}

func (r *Runtime) eventTimestamp(at time.Time) float64 {
	if r.performanceOrigin.IsZero() {
		r.performanceOrigin = at
	}
	microseconds := at.Sub(r.performanceOrigin).Microseconds()
	if microseconds < 0 {
		microseconds = 0
	}
	microseconds = (microseconds + 4) / 5 * 5
	return float64(microseconds) / 1000
}

func (r *Runtime) eventTimestampNow() float64 {
	return r.eventTimestamp(time.Now())
}

func (r *Runtime) performanceNow() float64 {
	if r.performanceOrigin.IsZero() {
		r.performanceOrigin = time.Now()
	}
	return float64(time.Since(r.performanceOrigin).Nanoseconds()) / 1e6
}

func (r *Runtime) setupPerformance() {
	startTime := r.opts.NavigationStart
	if startTime.IsZero() {
		startTime = time.Now()
	}
	r.performanceOrigin = startTime

	perfObj := r.vm.NewObject()
	r.initializeGenericEventTarget(perfObj)
	_ = perfObj.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		r.addGenericEventListener(call)
		return goja.Undefined()
	})
	_ = perfObj.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		r.jsRemoveGenericEventListener(call)
		return goja.Undefined()
	})
	_ = perfObj.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.dispatchGenericEvent(call)
	})

	_ = perfObj.Set("now", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.performanceNow())
	})

	_ = perfObj.Set("timeOrigin", startTime.UnixMilli())

	timingObj := r.vm.NewObject()
	_ = timingObj.DefineDataProperty("navigationStart", r.vm.ToValue(startTime.UnixMilli()), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = perfObj.DefineDataProperty("timing", timingObj, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = perfObj.Set("mark", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	_ = perfObj.Set("measure", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	_ = perfObj.Set("getEntriesByName", func(call goja.FunctionCall) goja.Value {
		return r.vm.NewArray()
	})
	_ = perfObj.Set("getEntriesByType", func(call goja.FunctionCall) goja.Value {
		return r.vm.NewArray()
	})
	_ = perfObj.Set("clearMarks", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	_ = perfObj.Set("clearMeasures", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	_ = r.vm.Set("performance", perfObj)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("performance", perfObj)
		}
	}
}
