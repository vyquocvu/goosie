package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/surface"
)

func revealDriver(reveal func() (time.Duration, bool)) *steadyDriver {
	f := &framePath{window: &stubWindow{events: make(chan surface.Event)}}
	d := newSteadyDriver(f, 8)
	d.watchIdle(func() bool { return true })
	d.watchProgress(func() (int64, int64) { return 10, 0 })
	d.watchReveal(reveal)
	return d
}

func tickReady(d *steadyDriver, started time.Time) bool {
	d.mu.Lock()
	d.sent++
	d.mu.Unlock()
	return d.ready(started)
}

// qc:BR-283
func TestSteadyWaitsForStartupTimer(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return 200 * time.Millisecond, true })
	started := time.Now()
	for i := 0; i < 40; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run settled at frame %d while a 200ms startup timer was pending", d.sent)
		}
	}
	d.watchReveal(func() (time.Duration, bool) { return 0, false })
	if tickReady(d, started) {
		t.Fatal("the run settled on the first idle frame after the reveal")
	}
	if !tickReady(d, started) {
		t.Fatalf("the run did not settle on the second idle frame, settled=%d", d.settled)
	}
}

// qc:BR-283
func TestSteadyDoesNotWaitForLateStartupTimer(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return 600 * time.Millisecond, true })
	started := time.Now()
	for i := 0; i < 7; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run ended before the floor, at frame %d", d.sent)
		}
	}
	if tickReady(d, started) {
		t.Fatalf("the run settled at frame %d on one idle frame", d.sent)
	}
	if !tickReady(d, started) {
		t.Fatalf("a timer past the horizon held the run, settled=%d sent=%d", d.settled, d.sent)
	}
}

// qc:BR-283
func TestSteadyRevealWaitSpendsOnlyOneHorizon(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return time.Millisecond, true })
	started := time.Now()
	for i := 0; i < 10; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run settled before it had spent the reveal budget, at frame %d", d.sent)
		}
	}
	d.mu.Lock()
	d.revealStart = time.Now().Add(-steadyRevealHorizon - time.Millisecond)
	d.mu.Unlock()
	if tickReady(d, started) {
		t.Fatal("the run settled on one idle frame once the budget was spent")
	}
	if !tickReady(d, started) {
		t.Fatal("the run refused to settle after the reveal budget was spent")
	}
}

// qc:BR-283
func TestSteadyRevealEnteringTheHorizonRestartsTheSettleCount(t *testing.T) {
	due, pending := 900*time.Millisecond, true
	d := revealDriver(func() (time.Duration, bool) { return due, pending })
	started := time.Now()
	for i := 0; i < 8; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run settled at frame %d on a page still 900ms from its reveal", d.sent)
		}
	}
	if d.settled != 1 {
		t.Fatalf("settled = %d after the floor and one quiet frame, want 1", d.settled)
	}
	due = 200 * time.Millisecond
	if tickReady(d, started) {
		t.Fatal("the run wrote its frame the moment the reveal entered the horizon")
	}
	if d.settled != 0 {
		t.Fatalf("settled = %d during the wait, want the count restarted", d.settled)
	}
	pending = false
	if tickReady(d, started) {
		t.Fatal("the run settled on the first idle frame after the reveal")
	}
	if !tickReady(d, started) {
		t.Fatalf("the run did not settle on the second idle frame after the reveal, settled=%d", d.settled)
	}
}

func TestSteadyWaitsForOverdueStartupTimer(t *testing.T) {
	due, pending := -time.Second, true
	d := revealDriver(func() (time.Duration, bool) { return due, pending })
	d.mu.Lock()
	d.revealStart = time.Now().Add(-2 * steadyRevealHorizon)
	d.mu.Unlock()
	started := time.Now().Add(-time.Hour)
	for i := 0; i < 40; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run settled at frame %d while an overdue startup timer was still queued", d.sent)
		}
	}
	d.mu.Lock()
	d.revealPumps = steadyRevealPumpBudget - 1
	d.mu.Unlock()
	if tickReady(d, started) {
		t.Fatal("the run settled while an overdue startup timer was still queued inside the pump budget")
	}
	pending = false
	if !tickReady(d, started) {
		t.Fatalf("the run did not settle once the overdue reveal fired, settled=%d", d.settled)
	}
}

func TestSteadyDeadlineWaitsWhileJsProgresses(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return 0, false })
	d.mu.Lock()
	d.lastProgressAt = time.Now()
	d.mu.Unlock()
	started := time.Now().Add(-d.deadline - time.Second)
	for i := 0; i < 20; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run settled at frame %d past the deadline while script work was still landing", d.sent)
		}
	}
	d.mu.Lock()
	d.lastProgressAt = time.Now().Add(-d.stallBudget - time.Second)
	d.mu.Unlock()
	if !tickReady(d, started) {
		t.Fatalf("the run did not settle past the deadline once script work stopped, settled=%d", d.settled)
	}
}

func TestSteadyDeadlineDeferralIsBounded(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return 0, false })
	d.mu.Lock()
	d.lastProgressAt = time.Now()
	d.mu.Unlock()
	started := time.Now().Add(-3*d.deadline - time.Second)
	for i := 0; i < 7; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run ended before the floor, at frame %d", d.sent)
		}
	}
	if !tickReady(d, started) {
		t.Fatalf("the run refused to settle past three deadlines, settled=%d sent=%d", d.settled, d.sent)
	}
}

func TestSteadyOverdueStartupTimerSpendsPumpBudget(t *testing.T) {
	d := revealDriver(func() (time.Duration, bool) { return -time.Second, true })
	d.mu.Lock()
	d.revealPumps = steadyRevealPumpBudget
	d.mu.Unlock()
	started := time.Now()
	for i := 0; i < 7; i++ {
		if tickReady(d, started) {
			t.Fatalf("the run ended before the floor, at frame %d", d.sent)
		}
	}
	if tickReady(d, started) {
		t.Fatal("the run settled on one idle frame")
	}
	if !tickReady(d, started) {
		t.Fatalf("the run refused to settle after the pump budget was spent, settled=%d sent=%d", d.settled, d.sent)
	}
}

func writeRevealPage(t *testing.T, delayMS int) string {
	t.Helper()
	page := `<!doctype html><html><head><meta charset="utf-8"></head><body style="margin:0">` +
		`<div id="d" style="display:none"><div style="width:400px;height:300px;margin:20px;background:rgb(200,0,0)"></div></div>` +
		`<script>setTimeout(function(){document.getElementById('d').style.display='block'}, ` + strconv.Itoa(delayMS) + `);</script>` +
		`</body></html>`
	path := filepath.Join(t.TempDir(), "reveal.html")
	if err := os.WriteFile(path, []byte(page), 0o600); err != nil {
		t.Fatalf("write page: %v", err)
	}
	return "file://" + path
}

func ink(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open screenshot: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode screenshot: %v", err)
	}
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bb, a := img.At(x, y).RGBA()
			if a != 0 && (r != 0xFFFF || g != 0xFFFF || bb != 0xFFFF) {
				n++
			}
		}
	}
	return n
}

// qc:BR-283
func TestScreenshotCapturesStartupReveal(t *testing.T) {
	out := filepath.Join(t.TempDir(), "reveal.png")
	if err := run([]string{"-screenshot", "-url", writeRevealPage(t, 200), "-out", out,
		"-backend", "headless", "-width", "600", "-height", "400", "-dpr", "1"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := ink(t, out); got < 100_000 {
		t.Fatalf("ink = %d px, want the revealed 400x300 box (120,000 px measured in Chromium)", got)
	}
}

// qc:BR-283
func TestScreenshotDoesNotWaitForLateReveal(t *testing.T) {
	out := filepath.Join(t.TempDir(), "late.png")
	if err := run([]string{"-screenshot", "-url", writeRevealPage(t, 3000), "-out", out,
		"-backend", "headless", "-width", "600", "-height", "400", "-dpr", "1"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := ink(t, out); got != 0 {
		t.Fatalf("ink = %d px, want a blank page captured before a 3s reveal", got)
	}
}

func TestScreenshotCapturesQueuedStartupReveal(t *testing.T) {
	page := `<!doctype html><html><head><meta charset="utf-8"></head><body style="margin:0">` +
		`<div id="d" style="display:none"><div style="width:400px;height:300px;margin:20px;background:rgb(200,0,0)"></div></div>` +
		`<script>for(var i=0;i<300;i++){setTimeout(function(){},0);}` +
		`setTimeout(function(){document.getElementById('d').style.display='block'},0);</script>` +
		`</body></html>`
	path := filepath.Join(t.TempDir(), "queued.html")
	if err := os.WriteFile(path, []byte(page), 0o600); err != nil {
		t.Fatalf("write page: %v", err)
	}
	out := filepath.Join(t.TempDir(), "queued.png")
	if err := run([]string{"-screenshot", "-url", "file://" + path, "-out", out,
		"-backend", "headless", "-width", "600", "-height", "400", "-dpr", "1"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := ink(t, out); got < 100_000 {
		t.Fatalf("ink = %d px, want the revealed 400x300 box behind 300 queued timers", got)
	}
}

// qc:BR-283
func TestScreenshotOfStaticPageIsUnaffected(t *testing.T) {
	out := filepath.Join(t.TempDir(), "static.png")
	page := `<!doctype html><html><body style="margin:0"><div style="width:400px;height:300px;margin:20px;background:rgb(200,0,0)"></div></body></html>`
	path := filepath.Join(t.TempDir(), "static.html")
	if err := os.WriteFile(path, []byte(page), 0o600); err != nil {
		t.Fatalf("write page: %v", err)
	}
	if err := run([]string{"-screenshot", "-url", "file://" + path, "-out", out,
		"-backend", "headless", "-width", "600", "-height", "400", "-dpr", "1"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := ink(t, out); got < 100_000 {
		t.Fatalf("ink = %d px, want the 120,000 px box the page paints without any JS", got)
	}
}
