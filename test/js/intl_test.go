package js_test

import (
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestIntlNumberFormatDecimal(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		var f = new Intl.NumberFormat('en-US');
		var detached = f.format;
		var results = [
			f.format(1234567.89),
			f.format(1234567.8912),
			f.format(-1234.5),
			f.format(0),
			f.format(NaN),
			f.format(Infinity),
			f.format(-Infinity),
			new Intl.NumberFormat('en-US', {useGrouping: false}).format(1234567.89),
			new Intl.NumberFormat('en-US', {minimumIntegerDigits: 3}).format(5),
			new Intl.NumberFormat('en-US', {minimumFractionDigits: 2, maximumFractionDigits: 2}).format(1234.5),
			new Intl.NumberFormat('en-US', {minimumFractionDigits: 2, maximumFractionDigits: 2}).format(1234.567),
			new Intl.NumberFormat('en-US', {maximumFractionDigits: 0}).format(2.5),
			new Intl.NumberFormat('en-US', {maximumFractionDigits: 0}).format(3.5),
			detached(1234.56),
			f.format('1234.5'),
			String(f.format === detached),
			String(f instanceof Intl.NumberFormat)
		];
		results.join('|');
	`)
	want := "1,234,567.89|1,234,567.891|-1,234.5|0|NaN|∞|-∞|1234567.89|005|1,234.50|1,234.57|2|4|1,234.56|1,234.5|true|true"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlNumberFormatPercentAndCurrency(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		var results = [
			new Intl.NumberFormat('en-US', {style: 'percent'}).format(0.5),
			new Intl.NumberFormat('en-US', {style: 'percent'}).format(0.1234),
			new Intl.NumberFormat('en-US', {style: 'percent', minimumFractionDigits: 1}).format(0.5),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD'}).format(1234.56),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD'}).format(-1234.56),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'EUR'}).format(1234.56),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'GBP'}).format(1234.56),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'VND'}).format(1234567.89),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'JPY'}).format(1234.56),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'usd'}).format(1.5),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD', currencyDisplay: 'code'}).format(1234.56)
		];
		results.join('|');
	`)
	want := "50%|12%|50.0%|$1,234.56|-$1,234.56|€1,234.56|£1,234.56|₫1,234,568|¥1,235|$1.50|USD 1,234.56"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlNumberFormatResolvedOptionsAndLocales(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		var decimal = new Intl.NumberFormat('en-US').resolvedOptions();
		var currency = new Intl.NumberFormat('en-US', {style: 'currency', currency: 'vnd'}).resolvedOptions();
		var results = [
			JSON.stringify(decimal),
			currency.locale, currency.style, currency.currency, currency.currencyDisplay,
			String(currency.minimumFractionDigits), String(currency.maximumFractionDigits),
			new Intl.NumberFormat('fr-FR').resolvedOptions().locale,
			new Intl.NumberFormat('xx-YY').resolvedOptions().locale,
			Intl.getCanonicalLocales(['EN-us', 'en_US', 'xx-YY']).join(','),
			Intl.getCanonicalLocales('en-US').join(','),
			Intl.NumberFormat.supportedLocalesOf(['en-GB', 'fr-FR', 'en']).join(','),
			Intl.DateTimeFormat.supportedLocalesOf(['de-DE']).join(',')
		];
		results.join('|');
	`)
	want := `{"locale":"en-US","numberingSystem":"latn","style":"decimal","minimumIntegerDigits":1,"minimumFractionDigits":0,"maximumFractionDigits":3,"useGrouping":true,"notation":"standard","roundingMode":"halfEven","roundingIncrement":1,"signDisplay":"auto"}|en-US|currency|VND|symbol|0|0|en-US|en-US|en-US,xx-YY|en-US|en-GB,en|`
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlNumberFormatErrorsAndParts(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		function check(fn) {
			try { fn(); return 'none'; } catch (e) {
				if (e instanceof RangeError) return 'RangeError';
				if (e instanceof TypeError) return 'TypeError';
				return 'other';
			}
		}
		function partsText(parts) {
			return parts.map(function (p) { return p.type + '=' + p.value; }).join('|');
		}
		var results = [
			check(function () { new Intl.NumberFormat('en-US', {maximumFractionDigits: 101}); }),
			check(function () { new Intl.NumberFormat('en-US', {minimumFractionDigits: -1}); }),
			check(function () { new Intl.NumberFormat('en-US', {minimumIntegerDigits: 0}); }),
			check(function () { new Intl.NumberFormat('en-US', {style: 'unit'}); }),
			check(function () { new Intl.NumberFormat('en-US', {style: 'currency'}); }),
			check(function () { new Intl.NumberFormat('en-US', {style: 'currency', currency: 'US'}); }),
			check(function () { Intl.getCanonicalLocales('not a locale!!'); }),
			check(function () { Intl.NumberFormat('en-US'); }),
			check(function () { Intl.NumberFormat.prototype.format; }),
			partsText(new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD'}).formatToParts(1234.56)),
			partsText(new Intl.NumberFormat('en-US', {style: 'percent'}).formatToParts(0.5)),
			partsText(new Intl.NumberFormat('en-US').formatToParts(-1234.5))
		];
		results.join('|');
	`)
	want := "RangeError|RangeError|RangeError|RangeError|TypeError|RangeError|RangeError|TypeError|TypeError|currency=$|integer=1|group=,|integer=234|decimal=.|fraction=56|integer=50|percentSign=%|minusSign=-|integer=1|group=,|integer=234|decimal=.|fraction=5"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlDateTimeFormat(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		var instant = Date.UTC(2024, 0, 15, 13, 5, 9);
		var results = [
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', year: 'numeric', month: 'long', day: 'numeric'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', month: 'short', day: '2-digit', year: '2-digit'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', weekday: 'long', month: 'long', day: 'numeric', year: 'numeric'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', hour: 'numeric', minute: '2-digit', second: '2-digit'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', hour: 'numeric', minute: '2-digit', hourCycle: 'h23'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', hour: 'numeric', minute: '2-digit', hour12: false}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', dateStyle: 'medium'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', dateStyle: 'short', timeStyle: 'medium'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', dateStyle: 'long', timeStyle: 'short'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'Asia/Ho_Chi_Minh', hour: 'numeric', minute: '2-digit'}).format(instant),
			new Intl.DateTimeFormat('en-US', {timeZone: 'Nope/Nowhere', year: 'numeric', month: 'numeric', day: 'numeric'}).format(instant)
		];
		results.join('|');
	`)
	want := "1/15/2024|January 15, 2024|Jan 15, 24|Monday, January 15, 2024|1:05:09 PM|13:05|13:05|Jan 15, 2024|1/15/24, 1:05:09 PM|January 15, 2024, 1:05 PM|8:05 PM|1/15/2024"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlDateTimeFormatPartsResolvedAndErrors(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		function check(fn) {
			try { fn(); return 'none'; } catch (e) {
				if (e instanceof RangeError) return 'RangeError';
				if (e instanceof TypeError) return 'TypeError';
				return 'other';
			}
		}
		var instant = new Date(Date.UTC(2024, 0, 15, 13, 5, 9));
		var df = new Intl.DateTimeFormat('en-US', {timeZone: 'UTC', year: 'numeric', month: '2-digit', day: 'numeric', hour: 'numeric', minute: '2-digit'});
		var detached = df.format;
		var ro = df.resolvedOptions();
		var results = [
			df.formatToParts(instant).map(function (p) { return p.type + '=' + p.value; }).join('|'),
			ro.locale, ro.numberingSystem, ro.timeZone, ro.calendar, ro.year, ro.month, ro.day, ro.hour, ro.hourCycle, ro.minute,
			detached(instant),
			String(df instanceof Intl.DateTimeFormat),
			check(function () { df.format(NaN); }),
			check(function () { Intl.DateTimeFormat('en-US'); }),
			check(function () { Intl.DateTimeFormat.prototype.format; }),
			String(df.format() !== '')
		];
		results.join('|');
	`)
	want := "month=01|literal=/|day=15|literal=/|year=2024|literal=, |hour=1|literal=:|minute=05|literal= |dayPeriod=PM|en-US|latn|UTC|gregory|numeric|2-digit|numeric|numeric|h12|2-digit|01/15/2024, 1:05 PM|true|RangeError|TypeError|TypeError|true"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlNumberFormatRoundingModes(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		function modeFormat(mode, value) {
			return new Intl.NumberFormat('en-US', {roundingMode: mode, maximumFractionDigits: 0}).format(value);
		}
		var results = [
			modeFormat('trunc', 1.9),
			modeFormat('ceil', 1.1),
			modeFormat('ceil', -1.9),
			modeFormat('floor', -1.1),
			modeFormat('expand', -1.1),
			modeFormat('halfExpand', 2.5),
			modeFormat('halfTrunc', 2.5),
			new Intl.NumberFormat('en-US', {signDisplay: 'always'}).format(5),
			new Intl.NumberFormat('en-US', {signDisplay: 'never'}).format(-5),
			new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD', signDisplay: 'always'}).format(5)
		];
		results.join('|');
	`)
	want := "1|2|-1|-2|-2|3|2|+5|5|+$5.00"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestIntlListFormatAndGlobals(t *testing.T) {
	r := newRuntime(t, js.Options{Timeout: 5 * time.Second, URL: "https://example.com"})
	out := evalString(t, r, `
		var lf = new Intl.ListFormat('en-US');
		var detached = lf.format;
		var results = [
			lf.format(['a', 'b', 'c']),
			lf.format(['a', 'b']),
			lf.format(['a']),
			lf.format([]),
			new Intl.ListFormat('en-US', {type: 'disjunction'}).format(['a', 'b']),
			new Intl.ListFormat('en-US', {type: 'disjunction'}).format(['a', 'b', 'c']),
			new Intl.ListFormat('en-US', {type: 'unit'}).format(['a', 'b', 'c']),
			detached(['x', 'y']),
			lf.formatToParts(['a', 'b', 'c']).map(function (p) { return p.type + '=' + p.value; }).join('|'),
			lf.resolvedOptions().locale, lf.resolvedOptions().type, lf.resolvedOptions().style,
			String(lf instanceof Intl.ListFormat),
			typeof Intl, typeof Intl.NumberFormat, typeof Intl.DateTimeFormat, typeof Intl.ListFormat,
			String(window.Intl === Intl),
			typeof Intl.Collator, typeof Intl.RelativeTimeFormat, typeof Intl.Segmenter
		];
		results.join('|');
	`)
	want := "a, b, and c|a and b|a||a or b|a, b, or c|a, b, c|x and y|element=a|literal=, |element=b|literal=, and |element=c|en-US|conjunction|standard|true|object|function|function|function|true|undefined|undefined|undefined"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}
