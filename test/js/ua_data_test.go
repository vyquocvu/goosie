package js_test

import (
	"encoding/json"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

type uaDataBrand struct {
	Brand   string
	Version string
}

type uaDataValues struct {
	Brands          []uaDataBrand
	Mobile          bool
	Platform        string
	Architecture    string
	Bitness         string
	Model           string
	PlatformVersion string
	UaFullVersion   string `json:"uaFullVersion"`
	Wow64           bool
	FullVersionList []uaDataBrand `json:"fullVersionList"`
}

func uaDataPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return ""
}

func uaDataArchitecture() string {
	switch runtime.GOARCH {
	case "amd64", "386":
		return "x86"
	case "arm64", "arm":
		return "arm"
	}
	return ""
}

func uaDataBitness() string {
	if strconv.IntSize == 64 {
		return "64"
	}
	return "32"
}

func uaDataChromeVersions() (major, full string) {
	ua := net.DefaultUserAgent()
	full = ua[strings.Index(ua, "Chrome/")+len("Chrome/"):]
	full = full[:strings.IndexByte(full, ' ')]
	major = full[:strings.IndexByte(full, '.')]
	return major, full
}

func uaDataGoosieVersion() string {
	ua := net.DefaultUserAgent()
	version := ua[strings.Index(ua, "Goosie/")+len("Goosie/"):]
	if end := strings.IndexByte(version, ' '); end >= 0 {
		version = version[:end]
	}
	return version
}

func uaDataRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	return newRuntime(t, js.Options{})
}

func TestUserAgentDataShape(t *testing.T) {
	rt := uaDataRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"userAgentData is an object", `typeof navigator.userAgentData`, "object"},
		{"brands is an array", `Array.isArray(navigator.userAgentData.brands)`, "true"},
		{"brand entries are well formed", `navigator.userAgentData.brands.every(function(b){return b && typeof b.brand === 'string' && b.brand.length > 0 && typeof b.version === 'string' && b.version.length > 0})`, "true"},
		{"brand names are unique", `(function(){var seen={};return navigator.userAgentData.brands.every(function(b){if(seen[b.brand])return false;seen[b.brand]=true;return true})})()`, "true"},
		{"brands is the same object each read", `navigator.userAgentData.brands === navigator.userAgentData.brands`, "true"},
		{"mobile is false", `navigator.userAgentData.mobile`, "false"},
		{"platform is a string", `typeof navigator.userAgentData.platform`, "string"},
		{"getHighEntropyValues is a function", `typeof navigator.userAgentData.getHighEntropyValues`, "function"},
		{"toJSON is a function", `typeof navigator.userAgentData.toJSON`, "function"},
		{"toString tag", `Object.prototype.toString.call(navigator.userAgentData)`, "[object NavigatorUAData]"},
	})
}

func TestUserAgentDataPlatform(t *testing.T) {
	rt := uaDataRuntime(t)
	if got, want := evalString(t, rt, `navigator.userAgentData.platform`), uaDataPlatform(); got != want {
		t.Fatalf("userAgentData.platform = %q, want %q", got, want)
	}
}

func TestUserAgentDataBrandsMatchUserAgent(t *testing.T) {
	rt := uaDataRuntime(t)
	major, _ := uaDataChromeVersions()
	var brands []uaDataBrand
	if err := json.Unmarshal([]byte(evalString(t, rt, `JSON.stringify(navigator.userAgentData.brands)`)), &brands); err != nil {
		t.Fatalf("brands JSON: %v", err)
	}
	got := make(map[string]string, len(brands))
	for _, brand := range brands {
		got[brand.Brand] = brand.Version
	}
	for brand, want := range map[string]string{
		"Goosie":        uaDataGoosieVersion(),
		"Google Chrome": major,
		"Chromium":      major,
	} {
		if got[brand] != want {
			t.Errorf("brands[%q] = %q, want %q", brand, got[brand], want)
		}
	}
	if ua, want := evalString(t, rt, `navigator.userAgent`), net.DefaultUserAgent(); ua != want {
		t.Errorf("navigator.userAgent = %q, want %q", ua, want)
	}
}

func TestUserAgentDataHighEntropyValues(t *testing.T) {
	rt := uaDataRuntime(t)
	_, full := uaDataChromeVersions()
	evalString(t, rt, `
		window.he = null;
		navigator.userAgentData.getHighEntropyValues(['uaFullVersion','fullVersionList','architecture','bitness','model','platformVersion','wow64']).then(function(v){ window.he = v });
	`)
	var values uaDataValues
	if err := json.Unmarshal([]byte(evalString(t, rt, `JSON.stringify(window.he)`)), &values); err != nil {
		t.Fatalf("high entropy JSON: %v", err)
	}
	if values.UaFullVersion != full {
		t.Errorf("uaFullVersion = %q, want %q", values.UaFullVersion, full)
	}
	if values.Architecture != uaDataArchitecture() {
		t.Errorf("architecture = %q, want %q", values.Architecture, uaDataArchitecture())
	}
	if values.Bitness != uaDataBitness() {
		t.Errorf("bitness = %q, want %q", values.Bitness, uaDataBitness())
	}
	if values.Model != "" {
		t.Errorf("model = %q, want empty", values.Model)
	}
	if values.PlatformVersion != "" {
		t.Errorf("platformVersion = %q, want empty", values.PlatformVersion)
	}
	if want := runtime.GOOS == "windows" && runtime.GOARCH == "386"; values.Wow64 != want {
		t.Errorf("wow64 = %t, want %t", values.Wow64, want)
	}
	if values.Mobile || values.Platform != uaDataPlatform() {
		t.Errorf("low entropy = mobile %t platform %q, want false %q", values.Mobile, values.Platform, uaDataPlatform())
	}
	if len(values.Brands) == 0 {
		t.Error("high entropy result has no brands")
	}
	fullVersions := make(map[string]string, len(values.FullVersionList))
	for _, brand := range values.FullVersionList {
		fullVersions[brand.Brand] = brand.Version
	}
	for brand, want := range map[string]string{
		"Goosie":        uaDataGoosieVersion(),
		"Google Chrome": full,
		"Chromium":      full,
	} {
		if fullVersions[brand] != want {
			t.Errorf("fullVersionList[%q] = %q, want %q", brand, fullVersions[brand], want)
		}
	}
}

func TestUserAgentDataHighEntropyHints(t *testing.T) {
	rt := uaDataRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"unknown hints are ignored", `navigator.userAgentData.getHighEntropyValues(['bogus'])`, "brands,mobile,platform"},
		{"only requested known hints appear", `navigator.userAgentData.getHighEntropyValues(['bitness'])`, "bitness,brands,mobile,platform"},
		{"duplicate hints collapse", `navigator.userAgentData.getHighEntropyValues(['wow64','wow64'])`, "brands,mobile,platform,wow64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evalString(t, rt, `window.hintKeys = null; `+tc.script+`.then(function(v){ window.hintKeys = Object.keys(v).sort().join(',') })`)
			if got := evalString(t, rt, `window.hintKeys`); got != tc.want {
				t.Errorf("keys = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUserAgentDataErrors(t *testing.T) {
	rt := uaDataRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"missing hints throw", `(function(){try{navigator.userAgentData.getHighEntropyValues();return 'none'}catch(e){return e.name}})()`, "TypeError"},
		{"non-iterable hints throw", `(function(){try{navigator.userAgentData.getHighEntropyValues(42);return 'none'}catch(e){return e.name}})()`, "TypeError"},
		{"null hints throw", `(function(){try{navigator.userAgentData.getHighEntropyValues(null);return 'none'}catch(e){return e.name}})()`, "TypeError"},
		{"string hints iterate as characters", `(function(){try{navigator.userAgentData.getHighEntropyValues('architecture');return 'ok'}catch(e){return e.name}})()`, "ok"},
		{"result is a Promise", `navigator.userAgentData.getHighEntropyValues([]) instanceof Promise`, "true"},
	})
}

func TestUserAgentDataToJSON(t *testing.T) {
	rt := uaDataRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"toJSON has low entropy keys", `Object.keys(navigator.userAgentData.toJSON()).sort().join(',')`, "brands,mobile,platform"},
		{"toJSON brands match", `JSON.stringify(navigator.userAgentData.toJSON().brands) === JSON.stringify(navigator.userAgentData.brands)`, "true"},
		{"toJSON mobile", `navigator.userAgentData.toJSON().mobile`, "false"},
		{"toJSON platform", `navigator.userAgentData.toJSON().platform === navigator.userAgentData.platform`, "true"},
		{"stringify uses toJSON", `JSON.stringify(navigator.userAgentData) === JSON.stringify(navigator.userAgentData.toJSON())`, "true"},
	})
}
