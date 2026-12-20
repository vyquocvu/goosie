package js_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestReportErrorExposedOnWindowAndGlobal(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM()})
	if err := r.Run(`
		window.reportErrorOnWindow = typeof window.reportError === 'function';
		window.reportErrorSameGlobal = window.reportError === reportError;
		window.reportErrorLength = reportError.length;
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"reportErrorOnWindow", "reportErrorSameGlobal"} {
		if got, ok := r.Global(name); !ok || !got.Bool {
			t.Fatalf("%s = %+v, want true", name, got)
		}
	}
	if got, ok := r.Global("reportErrorLength"); !ok || got.Num != 1 {
		t.Fatalf("reportError.length = %+v, want 1", got)
	}
}

func TestReportErrorDispatchesCancelableErrorEvent(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM()})
	if err := r.Run(`
		var thrown = {sentinel: true};
		var seen = null;
		var secondSawDefaultPrevented = false;
		window.addEventListener('error', function(event) {
			seen = {
				type: event.type,
				cancelable: event.cancelable,
				message: event.message,
				errorMatches: event.error === thrown,
				target: event.target === window,
				currentTarget: event.currentTarget === window,
				instance: event instanceof ErrorEvent
			};
			event.preventDefault();
		});
		window.addEventListener('error', function(event) {
			secondSawDefaultPrevented = event.defaultPrevented;
			event.preventDefault();
		});
		reportError(thrown);
		window.reportErrorEventResult = [
			seen.type, seen.cancelable, seen.errorMatches, seen.target,
			seen.currentTarget, seen.instance, seen.message, secondSawDefaultPrevented
		].join('|');
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.Global("reportErrorEventResult"); !ok || got.Str != "error|true|true|true|true|true|Uncaught [object Object]|true" {
		t.Fatalf("reportError event = %+v, want a cancelable ErrorEvent with the reported value and a canceled default", got)
	}
}

func TestReportErrorPreventDefaultSuppressesConsoleReport(t *testing.T) {
	var console bytes.Buffer
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM(), Console: &console})
	if err := r.Run(`reportError('boom');`, "inline"); err != nil {
		t.Fatal(err)
	}
	if output := console.String(); !strings.Contains(output, "Uncaught boom") {
		t.Fatalf("console output %q does not contain the reported error", output)
	}
	console.Reset()
	if err := r.Run(`
		window.addEventListener('error', function(event) { event.preventDefault(); });
		reportError('suppressed');
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	if output := console.String(); output != "" {
		t.Fatalf("console output %q after preventDefault, want none", output)
	}
}

func TestReportErrorAcceptsAnyValue(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM()})
	if err := r.Run(`
		var objectValue = {};
		var values = [];
		window.addEventListener('error', function(event) {
			values.push(event.error);
			event.preventDefault();
		});
		reportError('boom');
		reportError(objectValue);
		reportError();
		reportError(null);
		reportError(42);
		window.reportErrorValues = values.map(function(value) {
			if (value === objectValue) return 'object:identity';
			if (value === null) return 'null';
			if (value === undefined) return 'undefined';
			return typeof value + ':' + String(value);
		}).join(',');
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.Global("reportErrorValues"); !ok || got.Str != "string:boom,object:identity,undefined,null,number:42" {
		t.Fatalf("reportError values = %+v", got)
	}
}

func TestReportErrorFromInsideErrorListener(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM()})
	if err := r.Run(`
		var calls = 0;
		var nestedMessage = '';
		window.addEventListener('error', function(event) {
			calls++;
			if (calls === 1) {
				reportError('nested');
			} else {
				nestedMessage = event.message;
			}
			event.preventDefault();
		});
		reportError('outer');
		window.reportErrorNestedCalls = calls;
		window.reportErrorNestedMessage = nestedMessage;
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.Global("reportErrorNestedCalls"); !ok || got.Num != 2 {
		t.Fatalf("nested reportError calls = %+v, want 2", got)
	}
	if got, ok := r.Global("reportErrorNestedMessage"); !ok || got.Str != "Uncaught nested" {
		t.Fatalf("nested reportError message = %+v", got)
	}
}

func TestReportErrorDeliversLocationToOnError(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/", DOM: eventDOM()})
	if err := r.Run(`
		var thrown = {sentinel: true};
		var result = null;
		window.onerror = function(message, source, lineno, colno, error) {
			result = [message, source, lineno > 0, colno > 0, error === thrown].join('|');
			return true;
		};
		reportError(thrown);
		window.reportErrorOnErrorResult = result;
	`, "inline"); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.Global("reportErrorOnErrorResult"); !ok || got.Str != "Uncaught [object Object]|inline|true|true|true" {
		t.Fatalf("window.onerror reportError arguments = %+v", got)
	}
}
