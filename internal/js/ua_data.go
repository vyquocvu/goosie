package js

import (
	"errors"
	"runtime"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/net"
)

const (
	uaBrandGoosie   = "Goosie"
	uaBrandChrome   = "Google Chrome"
	uaBrandChromium = "Chromium"
	uaMaxHints      = 256
)

type uaBrandVersion struct {
	brand   string
	version string
}

func uaToken(marker string) string {
	ua := net.DefaultUserAgent()
	start := strings.Index(ua, marker)
	if start < 0 {
		return ""
	}
	rest := ua[start+len(marker):]
	if end := strings.IndexByte(rest, ' '); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func uaChromeVersion() string {
	return uaToken("Chrome/")
}

func uaChromeMajor() string {
	version := uaChromeVersion()
	if dot := strings.IndexByte(version, '.'); dot >= 0 {
		return version[:dot]
	}
	return version
}

func uaGoosieVersion() string {
	return uaToken("Goosie/")
}

func uaPlatform() string {
	return net.PlatformIdentityForGOOS(runtime.GOOS).SecCHUAPlatform
}

func uaArchitecture() string {
	switch runtime.GOARCH {
	case "amd64", "386":
		return "x86"
	case "arm64", "arm":
		return "arm"
	}
	return ""
}

func uaBitness() string {
	if strconv.IntSize == 64 {
		return "64"
	}
	return "32"
}

func uaWow64() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "386"
}

func (r *Runtime) uaBrandList(full bool) *goja.Object {
	chrome := uaChromeMajor()
	entries := []uaBrandVersion{
		{brand: uaBrandGoosie, version: uaGoosieVersion()},
		{brand: uaBrandChrome, version: chrome},
		{brand: uaBrandChromium, version: chrome},
	}
	if full {
		fullChrome := uaChromeVersion()
		entries[1].version = fullChrome
		entries[2].version = fullChrome
	}
	values := make([]interface{}, len(entries))
	for i, entry := range entries {
		brand := r.vm.NewObject()
		_ = brand.Set("brand", entry.brand)
		_ = brand.Set("version", entry.version)
		values[i] = brand
	}
	return r.vm.NewArray(values...)
}

func (r *Runtime) uaLowEntropyData() *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.Set("brands", r.uaBrandList(false))
	_ = obj.Set("mobile", false)
	_ = obj.Set("platform", uaPlatform())
	return obj
}

func (r *Runtime) navigatorUAData() goja.Value {
	obj := r.uaLowEntropyData()
	_ = obj.Set("getHighEntropyValues", func(call goja.FunctionCall) goja.Value {
		return r.uaHighEntropyValues(call)
	})
	_ = obj.Set("toJSON", func(goja.FunctionCall) goja.Value {
		return r.uaLowEntropyData()
	})
	_ = obj.SetSymbol(goja.SymToStringTag, "NavigatorUAData")
	return obj
}

func (r *Runtime) uaHintNames(value goja.Value) ([]string, error) {
	if value == nil || goja.IsNull(value) || goja.IsUndefined(value) {
		return nil, errors.New("hints is not an iterable")
	}
	iterable := value.ToObject(r.vm)
	iteratorFn, ok := goja.AssertFunction(iterable.GetSymbol(goja.SymIterator))
	if !ok {
		return nil, errors.New("hints is not an iterable")
	}
	iteratorValue, err := iteratorFn(iterable)
	if err != nil {
		return nil, err
	}
	iterator, ok := iteratorValue.(*goja.Object)
	if !ok {
		return nil, errors.New("hints iterator did not return an object")
	}
	nextFn, ok := goja.AssertFunction(iterator.Get("next"))
	if !ok {
		return nil, errors.New("hints iterator has no next method")
	}
	names := make([]string, 0, 8)
	for {
		if len(names) >= uaMaxHints {
			return nil, errors.New("too many hints")
		}
		stepValue, err := nextFn(iterator)
		if err != nil {
			return nil, err
		}
		step, ok := stepValue.(*goja.Object)
		if !ok {
			return nil, errors.New("hints iterator result is not an object")
		}
		if done := step.Get("done"); done != nil && done.ToBoolean() {
			return names, nil
		}
		item := step.Get("value")
		if item == nil {
			item = goja.Undefined()
		}
		names = append(names, item.String())
	}
}

func (r *Runtime) uaHighEntropyValues(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'getHighEntropyValues' on 'NavigatorUAData': 1 argument required, but only 0 present."))
	}
	hints, err := r.uaHintNames(call.Arguments[0])
	if err != nil {
		panic(r.vm.NewTypeError("Failed to execute 'getHighEntropyValues' on 'NavigatorUAData': " + err.Error()))
	}
	promise := r.newPromiseObj()
	values := r.uaLowEntropyData()
	for _, hint := range hints {
		switch hint {
		case "architecture":
			_ = values.Set("architecture", uaArchitecture())
		case "bitness":
			_ = values.Set("bitness", uaBitness())
		case "fullVersionList":
			_ = values.Set("fullVersionList", r.uaBrandList(true))
		case "model":
			_ = values.Set("model", "")
		case "platformVersion":
			_ = values.Set("platformVersion", "")
		case "uaFullVersion":
			_ = values.Set("uaFullVersion", uaChromeVersion())
		case "wow64":
			_ = values.Set("wow64", uaWow64())
		}
	}
	r.resolvePromise(promise, values)
	return promise.obj
}
