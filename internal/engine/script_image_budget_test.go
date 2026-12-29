package engine

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestScriptImageBudgetResetsBetweenWaves(t *testing.T) {
	s := &Session{styleCacheState: styleCacheState{sub: &subBudget{}}}
	if !s.beginScriptImage() {
		t.Fatal("first attempt refused on an empty wave")
	}
	s.imgMu.Lock()
	s.scriptImgDeadline = time.Now().Add(-time.Second)
	s.imgMu.Unlock()
	if s.beginScriptImage() {
		t.Fatal("second attempt admitted after the wave deadline expired")
	}
	s.endScriptImage()
	if !s.beginScriptImage() {
		t.Fatal("next wave refused: the deadline must restart when no load is in flight")
	}
	s.endScriptImage()
	s.imgMu.Lock()
	deadline := s.scriptImgDeadline
	s.imgMu.Unlock()
	if !deadline.IsZero() {
		t.Fatal("deadline still set after the last in-flight load finished")
	}
}

func TestExpiredScriptImageWaveDoesNotPoisonLaterLoads(t *testing.T) {
	src := png7x9DataURL(t)
	rt, err := js.New(js.Options{URL: "https://example.test/page"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	s, err := NewSession(`<html><body><img id="pic"></body></html>`, nil, 800, WithJS(rt))
	if err != nil {
		rt.Close()
		t.Fatalf("NewSession: %v", err)
	}
	defer s.Close()

	s.imgMu.Lock()
	s.scriptImgDeadline = time.Now().Add(-time.Second)
	s.imgMu.Unlock()

	if _, err := rt.Evaluate(`document.getElementById('pic').src = '` + src + `';`); err != nil {
		t.Fatalf("assign img src: %v", err)
	}
	s.PumpJS(800)

	got, err := rt.Evaluate(`document.getElementById('pic').naturalWidth + 'x' + document.getElementById('pic').naturalHeight`)
	if err != nil || got != "7x9" {
		t.Fatalf("natural size = %q (err %v), want 7x9 after an expired earlier wave", got, err)
	}
}
