package js

import "testing"

func TestIntlDisplayNames(t *testing.T) {
	r, err := New(Options{})
	if err != nil {
		t.Fatalf("New runtime: %v", err)
	}
	res, err := r.Evaluate(`(function() {
		var lang = new Intl.DisplayNames(['en'], { type: 'language' });
		var reg = new Intl.DisplayNames('en-US', { type: 'region' });
		var cur = new Intl.DisplayNames('en', { type: 'currency', style: 'narrow' });
		var noneFb = new Intl.DisplayNames('en', { type: 'region', fallback: 'none' });
		var opts = lang.resolvedOptions();
		return JSON.stringify({
			vi: lang.of('vi'),
			us: reg.of('us'),
			vnd: cur.of('VND'),
			unknownCode: reg.of('ZZ'),
			unknownNone: noneFb.of('ZZ') === undefined,
			type: opts.type,
			style: opts.style,
			fallback: opts.fallback,
			tag: Object.prototype.toString.call(lang),
			supported: Intl.DisplayNames.supportedLocalesOf(['en-US'])
		});
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := `{"vi":"Vietnamese","us":"United States","vnd":"₫","unknownCode":"ZZ","unknownNone":true,"type":"language","style":"long","fallback":"code","tag":"[object Intl.DisplayNames]","supported":["en-US"]}`
	if res != want {
		t.Fatalf("got %s, want %s", res, want)
	}
}

func TestIntlSegmenter(t *testing.T) {
	r, err := New(Options{})
	if err != nil {
		t.Fatalf("New runtime: %v", err)
	}
	res, err := r.Evaluate(`(function() {
		var wordSeg = new Intl.Segmenter('en', { granularity: 'word' });
		var segs = Array.from(wordSeg.segment('Hello, world!'));
		var words = segs.filter(function(s) { return s.isWordLike; }).map(function(s) { return s.segment + '@' + s.index; });
		var hit = wordSeg.segment('Hello, world!').containing(7);
		var sentSeg = new Intl.Segmenter('en', { granularity: 'sentence' });
		var sents = Array.from(sentSeg.segment('Hi! Bye.')).map(function(s) { return s.segment; });
		var graphSeg = new Intl.Segmenter('en');
		var graphs = Array.from(graphSeg.segment('ab')).map(function(s) { return s.segment; });
		return JSON.stringify({
			words: words,
			hit: hit.segment,
			hitWord: hit.isWordLike,
			sents: sents,
			graphs: graphs,
			gran: wordSeg.resolvedOptions().granularity,
			tag: Object.prototype.toString.call(wordSeg)
		});
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := `{"words":["Hello@0","world@7"],"hit":"world","hitWord":true,"sents":["Hi! ","Bye."],"graphs":["a","b"],"gran":"word","tag":"[object Intl.Segmenter]"}`
	if res != want {
		t.Fatalf("got %s, want %s", res, want)
	}
}
