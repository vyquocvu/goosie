package js

import (
	"runtime"
	"testing"
)

func TestNavigatorPlatformMatchesUserAgentPlatform(t *testing.T) {
	want := "MacIntel"
	switch runtime.GOOS {
	case "linux":
		want = "Linux x86_64"
	case "windows":
		want = "Win32"
	}
	runtime, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if err := runtime.Run(`window.navigatorPlatform = navigator.platform;`, "navigator-platform"); err != nil {
		t.Fatal(err)
	}
	if got, _ := runtime.Global("navigatorPlatform"); got.Str != want {
		t.Fatalf("navigator.platform = %q, want %s", got.Str, want)
	}
}
