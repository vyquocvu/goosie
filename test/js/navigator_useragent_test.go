package js_test

import (
	"runtime"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

// qc:BR-330
func TestNavigatorUserAgentMatchesNetworkCompatibilityUA(t *testing.T) {
	segment := "Macintosh; Intel Mac OS X 10_15_7"
	wantPlatform := "MacIntel"
	switch runtime.GOOS {
	case "linux":
		segment = "X11; Linux x86_64"
		wantPlatform = "Linux x86_64"
	case "windows":
		segment = "Windows NT 10.0; Win64; x64"
		wantPlatform = "Win32"
	}
	want := "Mozilla/5.0 (" + segment + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/153.0.8010.12 Safari/537.36 Goosie/2.0"
	r, err := js.New(js.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Run(`navigatorUserAgent = navigator.userAgent; navigatorPlatform = navigator.platform;`, ""); err != nil {
		t.Fatal(err)
	}
	got, ok := r.Global("navigatorUserAgent")
	if !ok || got.Str != want {
		t.Fatalf("navigator.userAgent = %q, want %q", got.Str, want)
	}
	gotPlatform, ok := r.Global("navigatorPlatform")
	if !ok || gotPlatform.Str != wantPlatform {
		t.Fatalf("navigator.platform = %q, want %q", gotPlatform.Str, wantPlatform)
	}
}
