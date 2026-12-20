package layout_test

import (
	"fmt"
	"testing"
)

func TestInlineBlockMaxContentHeightKeepsContentsInFlow(t *testing.T) {
	for _, tc := range []struct {
		height string
		want   float32
	}{
		{"max-content", 72},
		{"auto", 72},
		{"0", 0},
	} {
		t.Run(tc.height, func(t *testing.T) {
			doc := fmt.Sprintf("<!doctype html><body style='margin:0'><section style='display:inline-block;width:100%%;height:%s;vertical-align:top'><div style='height:72px'></div></section><footer style='height:20px'></footer></body>", tc.height)
			a := session(t, doc, 390)
			card, footer := findByTag(a, "section"), findByTag(a, "footer")
			if card == nil || footer == nil {
				t.Fatal("missing card or footer")
			}
			if !almostEqual(card.H, tc.want) || footer.Y < tc.want {
				t.Fatalf("card.H=%v footer.Y=%v; want content height %v and no overlap", card.H, footer.Y, tc.want)
			}
		})
	}
}
