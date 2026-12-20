package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/media"
)

var mp3Body = append([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}, make([]byte, 64)...)

const audioHTML = `<html><body><audio id="a" controls src="tone.mp3"></audio></body></html>`

func audioNode(t *testing.T, doc *dom.Document) *dom.Node {
	t.Helper()
	nodes := doc.ElementsByTagName("audio")
	if len(nodes) == 0 {
		t.Fatal("the fixture has no <audio> element")
	}
	return nodes[0]
}

func TestAudioControllerPlaysWithoutFrames(t *testing.T) {
	b, f := newFakeBackend(), newFakeFetcher()
	f.body = mp3Body
	sess := newMediaSession(t, audioHTML, b, f)
	c := sess.MediaController(audioNode(t, sess.Doc))
	if c == nil {
		t.Fatal("no controller for the audio element")
	}

	if _, err := c.Play(); !errors.Is(err, media.ErrNotAllowed) {
		t.Fatalf("Play without activation = %v, want ErrNotAllowed", err)
	}
	if got := f.starts(); got != 0 {
		t.Fatalf("a refused play started %d downloads", got)
	}
	_ = c.Events()

	c.Load()
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePreparing })
	p := b.nth(0)
	if p == nil {
		t.Fatal("the backend was never asked to open the downloaded audio")
	}
	if path := b.path(0); !strings.HasSuffix(path, ".mp3") {
		t.Fatalf("the backend path = %q, want an .mp3 lease", path)
	}
	if got := f.requested(); len(got) != 1 || got[0] != "https://example.com/tone.mp3" {
		t.Fatalf("fetcher saw %v, want the audio resolved against the document", got)
	}

	p.set(func(s *media.Snapshot) {
		s.State = media.StateReady
		s.Duration = 3.0
	})
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StateReady })

	snap := c.Snapshot()
	if snap.Duration != 3.0 || snap.Width != 0 || snap.Height != 0 || snap.Pixels != nil {
		t.Fatalf("audio metadata = %+v, want a 3s asset with no frame and no video size", snap)
	}
	ev := c.Events()
	for _, want := range []media.EventKind{media.EvLoadedMetadata, media.EvLoadedData, media.EvCanPlay} {
		if !hasKind(ev, want) {
			t.Fatalf("events %v are missing %v", kinds(ev), want)
		}
	}

	sess.SetMediaActivation(true)
	op, err := c.Play()
	if err != nil {
		t.Fatalf("Play with activation: %v", err)
	}
	sess.SetMediaActivation(false)
	if got := p.playOps(); len(got) != 1 || got[0] != op {
		t.Fatalf("player saw play ops %v, want exactly [%d]", got, op)
	}

	p.set(func(s *media.Snapshot) { s.State = media.StatePlaying; s.DoneOp = op; s.Position = 0.4 })
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePlaying })
	if ev := c.Events(); !hasKind(ev, media.EvPlaying) || !hasKind(ev, media.EvPlayResolved) {
		t.Fatalf("events %v are missing EvPlaying/EvPlayResolved", kinds(ev))
	}

	c.Seek(1.5)
	ops := p.seekOps()
	if len(ops) != 1 || ops[0].seconds != 1.5 {
		t.Fatalf("player saw seeks %v, want exactly one to 1.5", ops)
	}
	p.set(func(s *media.Snapshot) { s.State = media.StatePaused; s.Position = 1.5; s.DoneOp = ops[0].op })
	pumpUntil(t, sess, func() bool { return hasKind(c.Events(), media.EvSeeked) })
	if got := c.Snapshot().Position; got != 1.5 {
		t.Fatalf("position after the seek settled = %v, want 1.5", got)
	}

	c.Pause()
	if got := c.Snapshot().State; got != media.StatePaused {
		t.Fatalf("state after Pause = %v, want StatePaused", got)
	}

	p.set(func(s *media.Snapshot) { s.State = media.StateEnded; s.Position = 3.0 })
	pumpUntil(t, sess, func() bool { return hasKind(c.Events(), media.EvEnded) })
	if got := c.Snapshot().State; got != media.StateEnded {
		t.Fatalf("state after the asset ended = %v, want StateEnded", got)
	}
}

func TestAudioSourceChildSelection(t *testing.T) {
	html := `<html><body><audio controls>` +
		`<source src="a.webm" type="video/webm">` +
		`<source src="b.mp3" type="audio/mpeg; codecs=mp3">` +
		`<source src="c.mp3" type="audio/mpeg">` +
		`</audio></body></html>`
	b, f := newFakeBackend(), newFakeFetcher()
	f.body = mp3Body
	sess := newMediaSession(t, html, b, f)
	c := sess.MediaController(audioNode(t, sess.Doc))
	if c == nil {
		t.Fatal("no controller for the audio element")
	}
	c.Load()
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePreparing })

	if got := f.requested(); len(got) != 1 || got[0] != "https://example.com/b.mp3" {
		t.Fatalf("fetcher saw %v, want only the first playable source", got)
	}
	if got := c.CurrentSrc(); got != "https://example.com/b.mp3" {
		t.Fatalf("currentSrc = %q, want the selected audio source", got)
	}
}

func TestVideoSourceChildAcceptsAudioType(t *testing.T) {
	html := `<html><body><video controls>` +
		`<source src="a.webm" type="video/webm">` +
		`<source src="b.m4a" type="audio/mp4">` +
		`</video></body></html>`
	b, f := newFakeBackend(), newFakeFetcher()
	sess := newMediaSession(t, html, b, f)
	c := sess.MediaController(videoNode(t, sess.Doc))
	if c == nil {
		t.Fatal("no controller for the video element")
	}
	c.Load()
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePreparing })
	if got := f.requested(); len(got) != 1 || got[0] != "https://example.com/b.m4a" {
		t.Fatalf("fetcher saw %v, want the audio/mp4 source", got)
	}
}

func TestAudioDownloadAdmitsAudioContainers(t *testing.T) {
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVE"), make([]byte, 32)...)
	aiff := append([]byte("FORM\x00\x00\x00\x24AIFF"), make([]byte, 32)...)
	ogg := append([]byte("OggS"), make([]byte, 32)...)
	flac := append([]byte("fLaC"), make([]byte, 32)...)
	frameSync := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 32)...)
	for _, tc := range []struct {
		name string
		body []byte
		ext  string
	}{
		{"mp3 with an ID3 header", mp3Body, ".mp3"},
		{"mp3 frame sync", frameSync, ".mp3"},
		{"wav", wav, ".wav"},
		{"aiff", aiff, ".aiff"},
		{"flac", flac, ".flac"},
		{"ogg", ogg, ".ogg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, f := newFakeBackend(), newFakeFetcher()
			f.body = tc.body
			sess := newMediaSession(t, audioHTML, b, f)
			c := sess.MediaController(audioNode(t, sess.Doc))
			c.SetSource("tone.bin")
			c.Load()
			pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePreparing })
			if got := b.openCount(); got != 1 {
				t.Fatalf("the backend opened %d players, want 1", got)
			}
			if path := b.path(0); !strings.HasSuffix(path, tc.ext) {
				t.Fatalf("the backend path = %q, want the %s extension", path, tc.ext)
			}
		})
	}

	t.Run("an HTML error page is still refused", func(t *testing.T) {
		b, f := newFakeBackend(), newFakeFetcher()
		f.body = []byte("<!doctype html><title>404</title>not found")
		sess := newMediaSession(t, audioHTML, b, f)
		c := sess.MediaController(audioNode(t, sess.Doc))
		c.SetSource("tone.mp3")
		c.Load()
		if got := failCode(t, sess, c); got != media.CodeUnsupported {
			t.Fatalf("failure code = %v, want CodeUnsupported", got)
		}
		if got := b.openCount(); got != 0 {
			t.Fatalf("an inadmissible body still opened %d players", got)
		}
	})
}

func TestMediaControllerCeilingCountsAudioAndVideo(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<html><body>")
	for i := 0; i < 9; i++ {
		sb.WriteString("<audio controls></audio>")
	}
	for i := 0; i < 8; i++ {
		sb.WriteString("<video controls></video>")
	}
	sb.WriteString("</body></html>")

	b, f := newFakeBackend(), newFakeFetcher()
	sess := newMediaSession(t, sb.String(), b, f)
	audios := sess.Doc.ElementsByTagName("audio")
	videos := sess.Doc.ElementsByTagName("video")
	if len(audios) != 9 || len(videos) != 8 {
		t.Fatalf("fixture has %d audio and %d video elements, want 9 and 8", len(audios), len(videos))
	}
	for i := 0; i < 8; i++ {
		if c := sess.MediaController(audios[i]); c == nil {
			t.Fatalf("audio element %d got no controller inside the ceiling", i)
		}
		if c := sess.MediaController(videos[i]); c == nil {
			t.Fatalf("video element %d got no controller inside the ceiling", i)
		}
	}
	if c := sess.MediaController(audios[8]); c != nil {
		t.Fatal("a seventeenth media element got a controller past the ceiling")
	}
}

func TestAudioPlayGateThroughJS(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.com/page"})
	if err != nil {
		t.Fatal(err)
	}
	b, f := newFakeBackend(), newFakeFetcher()
	f.body = mp3Body
	sess, err := engine.NewSession(audioHTML, nil, 800,
		engine.WithMetrics(&fixedMetrics{advance: 7}),
		engine.WithMedia(b, f.Fetch, "https://example.com/page"),
		engine.WithJS(rt),
	)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(sess.Close)

	eval := func(src string) string {
		t.Helper()
		got, err := sess.EvaluateJS(src)
		if err != nil {
			t.Fatalf("EvaluateJS(%s): %v", src, err)
		}
		return got
	}
	eval(`var a = document.getElementById('a');
		var seen = [];
		['play','playing','pause','ended','seeked','canplay','loadeddata','loadedmetadata'].forEach(function(n){
			a.addEventListener(n, function(){ seen.push(n); });
		});
		var playState = 'pending';
		a.play().then(function(){ playState = 'resolved'; }, function(e){ playState = 'rejected:' + e.name; });
		playState`)
	sess.PumpJS(800)
	if got := eval(`playState`); got != "rejected:NotAllowedError" {
		t.Fatalf("play() without activation settled as %q, want rejected:NotAllowedError", got)
	}
	if got := f.starts(); got != 0 {
		t.Fatalf("a refused play started %d downloads", got)
	}

	sess.SetUserActivation(true)
	eval(`playState = 'pending';
		a.play().then(function(){ playState = 'resolved'; }, function(e){ playState = 'rejected:' + e.name; });
		playState`)
	sess.SetUserActivation(false)

	c := sess.MediaController(audioNode(t, sess.Doc))
	if c == nil {
		t.Fatal("no controller for the audio element")
	}
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePreparing })
	p := b.nth(0)
	if p == nil {
		t.Fatal("the backend was never asked to open the audio")
	}

	p.set(func(s *media.Snapshot) { s.State = media.StateReady; s.Duration = 2.5 })
	pumpUntil(t, sess, func() bool { return len(p.playOps()) == 1 })
	op := p.playOps()[0]
	p.set(func(s *media.Snapshot) { s.State = media.StatePlaying; s.DoneOp = op; s.Position = 0.25 })
	pumpUntil(t, sess, func() bool { return c.Snapshot().State == media.StatePlaying })
	sess.PumpJS(800)

	if got := eval(`playState`); got != "resolved" {
		t.Fatalf("play() with activation settled as %q, want resolved", got)
	}
	seen := eval(`JSON.stringify(seen)`)
	for _, want := range []string{`"play"`, `"loadedmetadata"`, `"loadeddata"`, `"canplay"`, `"playing"`} {
		if !strings.Contains(seen, want) {
			t.Fatalf("JS listeners saw %s, missing %s", seen, want)
		}
	}
	if got := eval(`a.duration`); got != "2.5" {
		t.Fatalf("duration = %q, want 2.5", got)
	}
	if got := eval(`a.readyState`); got != "4" {
		t.Fatalf("readyState = %q, want 4 for playable audio with no frames", got)
	}
	if got := eval(`a.videoWidth + '/' + a.videoHeight`); got != "0/0" {
		t.Fatalf("videoWidth/videoHeight = %q, want 0/0", got)
	}

	eval(`a.currentTime = 1.25`)
	ops := p.seekOps()
	if len(ops) != 1 || ops[0].seconds != 1.25 {
		t.Fatalf("the currentTime setter produced seeks %v, want exactly one to 1.25", ops)
	}
	p.set(func(s *media.Snapshot) { s.State = media.StatePaused; s.Position = 1.25; s.DoneOp = ops[0].op })
	pumpUntil(t, sess, func() bool {
		s := c.Snapshot()
		return s.State == media.StatePaused && s.Position == 1.25
	})
	sess.PumpJS(800)
	if got := eval(`a.currentTime`); got != "1.25" {
		t.Fatalf("currentTime after the seek settled = %q, want 1.25", got)
	}
	if got := eval(`a.paused`); got != "true" {
		t.Fatalf("paused after the seek settled = %q, want true", got)
	}
	if seen := eval(`JSON.stringify(seen)`); !strings.Contains(seen, `"seeked"`) {
		t.Fatalf("JS listeners saw %s, missing seeked", seen)
	}
}
