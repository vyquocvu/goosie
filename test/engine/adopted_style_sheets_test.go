package engine_test

import (
	"fmt"
	"testing"
)

const adoptedBasePage = `<!doctype html><html><head>
<style id="base">#target { color: rgb(1, 2, 3); width: 40px; }</style>
%s
</head><body><div id="target">TARGET</div></body></html>`

func adoptedPage(script string) string {
	return fmt.Sprintf(adoptedBasePage, script)
}

func TestAdoptedStyleSheetsAssignedDuringParse(t *testing.T) {
	tests := []struct {
		name   string
		script string
		color  string
		width  int
	}{
		{
			name: "replaceSync",
			script: `<script>
				var sheet = new CSSStyleSheet();
				sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
				document.adoptedStyleSheets = [sheet];
			</script>`,
			color: "rgb(16, 26, 36)",
			width: 66,
		},
		{
			name: "insertRule",
			script: `<script>
				var sheet = new CSSStyleSheet();
				sheet.insertRule('#target { color: rgb(19, 29, 39); width: 69px; }');
				document.adoptedStyleSheets = [sheet];
			</script>`,
			color: "rgb(19, 29, 39)",
			width: 69,
		},
		{
			name: "multiple sheets keep adoption order",
			script: `<script>
				var first = new CSSStyleSheet();
				first.replaceSync('#target { color: rgb(10, 20, 30); width: 50px; }');
				var second = new CSSStyleSheet();
				second.replaceSync('#target { color: rgb(40, 50, 60); width: 55px; }');
				document.adoptedStyleSheets = [first, second];
			</script>`,
			color: "rgb(40, 50, 60)",
			width: 55,
		},
		{
			name: "multiple sheets reversed",
			script: `<script>
				var first = new CSSStyleSheet();
				first.replaceSync('#target { color: rgb(10, 20, 30); width: 50px; }');
				var second = new CSSStyleSheet();
				second.replaceSync('#target { color: rgb(40, 50, 60); width: 55px; }');
				document.adoptedStyleSheets = [second, first];
			</script>`,
			color: "rgb(10, 20, 30)",
			width: 50,
		},
		{
			name: "reassignment replaces earlier adoption",
			script: `<script>
				var first = new CSSStyleSheet();
				first.replaceSync('#target { color: rgb(10, 20, 30); width: 50px; }');
				var second = new CSSStyleSheet();
				second.replaceSync('#target { color: rgb(40, 50, 60); width: 55px; }');
				document.adoptedStyleSheets = [first];
				document.adoptedStyleSheets = [second];
			</script>`,
			color: "rgb(40, 50, 60)",
			width: 55,
		},
		{
			name: "removal restores document sheets",
			script: `<script>
				var sheet = new CSSStyleSheet();
				sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
				document.adoptedStyleSheets = [sheet];
				document.adoptedStyleSheets = [];
			</script>`,
			color: "rgb(1, 2, 3)",
			width: 40,
		},
		{
			name: "survives later stylesheet insertion",
			script: `<script>
				var sheet = new CSSStyleSheet();
				sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
				document.adoptedStyleSheets = [sheet];
			</script>
			<script>
				var style = document.createElement('style');
				style.textContent = '#target { height: 7px; }';
				document.head.appendChild(style);
			</script>`,
			color: "rgb(16, 26, 36)",
			width: 66,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sess := newCSSSession(t, newCSSRuntime(t), adoptedPage(test.script), nil)
			assertCSSOMMutationRender(t, sess, test.color, test.width)
		})
	}
}

func TestAdoptedStyleSheetsAssignedAfterLoad(t *testing.T) {
	sess := newCSSSession(t, newCSSRuntime(t), adoptedPage(""), nil)
	if _, err := sess.EvaluateJS(`(function(){
		var sheet = new CSSStyleSheet();
		sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
		document.adoptedStyleSheets = [sheet];
	})()`); err != nil {
		t.Fatalf("EvaluateJS: %v", err)
	}
	assertCSSOMMutationRender(t, sess, "rgb(16, 26, 36)", 66)
	if _, err := sess.EvaluateJS(`document.adoptedStyleSheets = []`); err != nil {
		t.Fatalf("EvaluateJS: %v", err)
	}
	assertCSSOMMutationRender(t, sess, "rgb(1, 2, 3)", 40)
}

func TestAdoptedStyleSheetsAssignedAfterLoadAppendToDocumentSheets(t *testing.T) {
	sess := newCSSSession(t, newCSSRuntime(t), adoptedPage(""), nil)
	if _, err := sess.EvaluateJS(`(function(){
		var first = new CSSStyleSheet();
		first.replaceSync('#target { color: rgb(10, 20, 30); width: 50px; }');
		var second = new CSSStyleSheet();
		second.replaceSync('#target { color: rgb(40, 50, 60); width: 55px; }');
		document.adoptedStyleSheets = [first, second];
	})()`); err != nil {
		t.Fatalf("EvaluateJS: %v", err)
	}
	assertCSSOMMutationRender(t, sess, "rgb(40, 50, 60)", 55)
	if _, err := sess.EvaluateJS(`document.adoptedStyleSheets = [document.adoptedStyleSheets[0]]`); err != nil {
		t.Fatalf("EvaluateJS: %v", err)
	}
	assertCSSOMMutationRender(t, sess, "rgb(10, 20, 30)", 50)
}

func TestAdoptedStyleSheetFromDeferredScript(t *testing.T) {
	script := `<script defer>
		var sheet = new CSSStyleSheet();
		sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
		document.adoptedStyleSheets = [sheet];
	</script>`
	sess := newCSSSession(t, newCSSRuntime(t), adoptedPage(script), nil)
	assertCSSOMMutationRender(t, sess, "rgb(16, 26, 36)", 66)
}

func TestAdoptedStyleSheetFromDOMContentLoaded(t *testing.T) {
	script := `<script>
		document.addEventListener('DOMContentLoaded', function () {
			var sheet = new CSSStyleSheet();
			sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
			document.adoptedStyleSheets = [sheet];
		});
	</script>`
	sess := newCSSSession(t, newCSSRuntime(t), adoptedPage(script), nil)
	assertCSSOMMutationRender(t, sess, "rgb(16, 26, 36)", 66)
}

func TestAdoptedStyleSheetVisibleToLaterParseScript(t *testing.T) {
	page := `<!doctype html><html><head>
<style id="base">#target { color: rgb(1, 2, 3); width: 40px; }</style>
</head><body><div id="target">TARGET</div>
<script>
var sheet = new CSSStyleSheet();
sheet.replaceSync('#target { color: rgb(16, 26, 36); width: 66px; }');
document.adoptedStyleSheets = [sheet];
window.__midParseColor = getComputedStyle(document.getElementById('target')).color;
</script>
<script>window.__laterParseColor = getComputedStyle(document.getElementById('target')).color;</script>
</body></html>`
	sess := newCSSSession(t, newCSSRuntime(t), page, nil)
	for _, name := range []string{"__midParseColor", "__laterParseColor"} {
		got, err := sess.EvaluateJS("window." + name)
		if err != nil {
			t.Fatalf("EvaluateJS: %v", err)
		}
		if got != "rgb(16, 26, 36)" {
			t.Fatalf("%s = %q, want rgb(16, 26, 36)", name, got)
		}
	}
	assertCSSOMMutationRender(t, sess, "rgb(16, 26, 36)", 66)
}
