package layout_test

import (
	"fmt"
	"testing"
)

func TestFlexColumnZeroBasisAutomaticMinHeight(t *testing.T) {
	for _, tc := range []struct {
		name, css string
		footer    int
		want      float32
	}{
		{"auto", "", 300, 72},
		{"explicit-zero", "min-height:0", 300, 0},
		{"scrollable", "overflow:auto", 300, 0},
		{"positive-free-space", "", 50, 150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := fmt.Sprintf("<!doctype html><body style='margin:0'><div style='display:flex;flex-direction:column;height:200px'><main style='flex:1;%s'><div style='height:72px'></div></main><footer style='flex:none;height:%dpx'></footer></div></body>", tc.css, tc.footer)
			a := session(t, doc, 390)
			main, footer := findByTag(a, "main"), findByTag(a, "footer")
			if main == nil || footer == nil {
				t.Fatal("missing main or footer")
			}
			if !almostEqual(main.H, tc.want) || !almostEqual(footer.Y, tc.want) {
				t.Fatalf("main.H=%v footer.Y=%v, want both %v", main.H, footer.Y, tc.want)
			}
		})
	}
}
