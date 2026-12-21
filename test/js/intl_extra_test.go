package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestIntlCollatorPluralRulesAndRelativeTimeFormat(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	defer rt.Close()

	got, err := rt.Evaluate(`(function() {
		var out = [];

		var numCol = new Intl.Collator("en", { numeric: true });
		out.push(["item10", "item2", "item1"].sort(numCol.compare).join(","));
		out.push(new Intl.Collator("en", { sensitivity: "base" }).compare("a", "A"));
		out.push(Object.prototype.toString.call(numCol));
		out.push(numCol.resolvedOptions().numeric);

		var prCard = new Intl.PluralRules("en");
		out.push([0, 1, 2].map(function(n) { return prCard.select(n); }).join(","));
		var prOrd = new Intl.PluralRules("en", { type: "ordinal" });
		out.push([1, 2, 3, 4, 11, 12, 13, 21, 22, 23].map(function(n) { return prOrd.select(n); }).join(","));
		out.push(Object.prototype.toString.call(prOrd));
		out.push(prOrd.resolvedOptions().type);

		var rtf = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
		out.push(rtf.format(-1, "day"));
		out.push(rtf.format(0, "day"));
		out.push(rtf.format(1, "day"));
		out.push(rtf.format(-2, "days"));
		out.push(rtf.format(3, "hours"));
		out.push(new Intl.RelativeTimeFormat("en", { numeric: "always" }).format(-1, "day"));
		out.push(new Intl.RelativeTimeFormat("en", { style: "short" }).format(5, "minutes"));
		out.push(Object.prototype.toString.call(rtf));
		var parts = new Intl.RelativeTimeFormat("en", { numeric: "always" }).formatToParts(-2, "day");
		out.push(parts.map(function(p) { return p.type + ":" + p.value; }).join(";"));

		var badUnit = false;
		try {
			rtf.format(1, "century");
		} catch (e) {
			badUnit = true;
		}
		out.push(badUnit);

		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "item1,item2,item10|0|[object Intl.Collator]|true|other,one,other|one,two,few,other,other,other,other,one,two,few|[object Intl.PluralRules]|ordinal|yesterday|today|tomorrow|2 days ago|in 3 hours|1 day ago|in 5 min.|[object Intl.RelativeTimeFormat]|integer:2;literal: days ago|true"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
