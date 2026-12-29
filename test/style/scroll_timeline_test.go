package style_test

import (
	"testing"
)

func TestScrollAndTimelineProperties(t *testing.T) {
	st := styleFor(t, `<html><body>
<div id="target" style="scroll-timeline: --my-scroll-tl inline; view-timeline: --my-view-tl y; animation-timeline: --my-scroll-tl;">Content</div>
</body></html>`, "", "div")

	if st == nil {
		t.Fatal("target style not found")
	}
	if st.Rare == nil || st.Rare.ScrollTimelineName != "--my-scroll-tl" {
		t.Errorf("ScrollTimelineName = %v, want --my-scroll-tl", st.Rare)
	}
	if st.Rare == nil || st.Rare.ScrollTimelineAxis != "inline" {
		t.Errorf("ScrollTimelineAxis = %v, want inline", st.Rare)
	}
	if st.Rare == nil || st.Rare.ViewTimelineName != "--my-view-tl" {
		t.Errorf("ViewTimelineName = %v, want --my-view-tl", st.Rare)
	}
	if st.ViewTimelineAxis != "y" {
		t.Errorf("ViewTimelineAxis = %q, want y", st.ViewTimelineAxis)
	}
	if st.AnimationTimeline != "--my-scroll-tl" {
		t.Errorf("AnimationTimeline = %q, want --my-scroll-tl", st.AnimationTimeline)
	}
}
