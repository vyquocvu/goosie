package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestDataTransferItemGetAsStringString(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`
		window.calls = [];
		var dt = new DataTransfer();
		dt.setData('text/plain', 'hello');
		dt.items[0].getAsString(function(data) {
			'use strict';
			window.calls.push([data, arguments.length, this === undefined].join('|'));
		});
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, err := r.Evaluate(`window.calls.length`); err != nil || got != "0" {
		t.Fatalf("callback ran synchronously: %q, err %v", got, err)
	}
	r.Tick()
	if got, err := r.Evaluate(`window.calls.join(';')`); err != nil || got != "hello|1|true" {
		t.Fatalf("callback = %q, err %v", got, err)
	}
}

func TestDataTransferItemGetAsStringEmptyString(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`
		window.empty = 'unset';
		var dt = new DataTransfer();
		dt.setData('text/x-empty', '');
		dt.items[0].getAsString(function(data) { window.empty = JSON.stringify(data); });
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r.Tick()
	if got, err := r.Evaluate(`window.empty`); err != nil || got != `""` {
		t.Fatalf("empty callback = %q, err %v", got, err)
	}
}

func TestDataTransferItemGetAsStringFileItem(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`
		window.fileCalls = 0;
		window.fileKind = '';
		var dt = new DataTransfer();
		dt.items.add(new File(['x'], 'a.txt', {type: 'text/plain'}));
		var item = dt.items[0];
		window.fileKind = item.kind + '/' + item.type;
		item.getAsString(function() { window.fileCalls++; });
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r.Tick()
	if got, err := r.Evaluate(`window.fileKind`); err != nil || got != "file/text/plain" {
		t.Fatalf("file item kind/type = %q, err %v", got, err)
	}
	if got, err := r.Evaluate(`window.fileCalls`); err != nil || got != "0" {
		t.Fatalf("file callback count = %q, err %v", got, err)
	}
}

func TestDataTransferItemGetAsStringArgumentValidation(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`
		function capture(fn) { try { fn(); return 'ok'; } catch (error) { return error.name; } }
		var dt = new DataTransfer();
		dt.setData('text/plain', 'x');
		var fileDt = new DataTransfer();
		fileDt.items.add(new File(['x'], 'a.txt'));
		window.validation = [
			capture(function() { dt.items[0].getAsString(); }),
			capture(function() { dt.items[0].getAsString(undefined); }),
			capture(function() { dt.items[0].getAsString(null); }),
			capture(function() { dt.items[0].getAsString('nope'); }),
			capture(function() { dt.items[0].getAsString(0); }),
			capture(function() { dt.items[0].getAsString({}); }),
			capture(function() { fileDt.items[0].getAsString('nope'); })
		].join('|');
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, err := r.Evaluate(`window.validation`); err != nil || got != "TypeError|ok|ok|TypeError|TypeError|TypeError|TypeError" {
		t.Fatalf("validation = %q, err %v", got, err)
	}
}

func TestDataTransferItemGetAsStringCapturesDataAtCallTime(t *testing.T) {
	r := newRuntime(t, js.Options{URL: "https://example.test/"})
	if err := r.Run(`
		window.captured = 'unset';
		var dt = new DataTransfer();
		dt.setData('text/plain', 'first');
		var item = dt.items[0];
		item.getAsString(function(data) { window.captured = data; });
		dt.setData('text/plain', 'second');
		dt.clearData();
	`, "inline"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r.Tick()
	if got, err := r.Evaluate(`window.captured`); err != nil || got != "first" {
		t.Fatalf("captured = %q, err %v", got, err)
	}
}
