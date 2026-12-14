package js_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestPerformanceSharesDocumentNavigationOrigin(t *testing.T) {
	start := time.Now().Add(-2 * time.Second)
	runtime, err := js.New(js.Options{NavigationStart: start})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	result, err := runtime.Evaluate(fmt.Sprintf(`
        window.performance === performance &&
        performance.timing.navigationStart === %d &&
        performance.timeOrigin === %d &&
        performance.now() >= 2000 &&
        new Event("clock").timeStamp >= 2000 &&
        Object.getOwnPropertyDescriptor(performance, "timing").writable === false
    `, start.UnixMilli(), start.UnixMilli()))
	if err != nil || result != "true" {
		t.Fatalf("document clocks disagree: got %q, err %v", result, err)
	}
}
