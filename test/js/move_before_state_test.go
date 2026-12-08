package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func newMoveStateRuntime(t *testing.T, html string) *js.Runtime {
	t.Helper()
	r, err := js.New(js.Options{DOM: domtest.Parse(html), Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func runMoveStateScript(t *testing.T, r *js.Runtime, script string) {
	t.Helper()
	if err := r.Run(script, "move-before-state.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestMoveBeforeUpdatesLiveRangeAndIntersectsNode(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<div id="old_parent"><span id="start">RangeStartTarget</span><span id="middle">Middle</span><span id="end">RangeEndTarget</span></div>
	</body></html>`)
	runMoveStateScript(t, r, `
		const oldParent = document.getElementById("old_parent");
		const start = document.getElementById("start");
		const middle = document.getElementById("middle");
		const end = document.getElementById("end");
		const range = new Range();
		range.setStart(start, 0);
		range.setEnd(end, 0);
		if (!range.intersectsNode(middle)) throw new Error("range did not intersect middle before move");
		oldParent.moveBefore(start, null);
		if (range.startContainer !== oldParent) throw new Error("startContainer was not snapped to the old parent: " + range.startContainer.nodeName);
		if (range.endContainer !== end) throw new Error("endContainer changed: " + range.endContainer.nodeName);
		if (!range.intersectsNode(middle)) throw new Error("adjusted range no longer intersects middle");
	`)
}

func TestMoveBeforeSnapsRangeWhenAncestorMoves(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<div id="old_parent"><div id="movable"><span id="start">RangeStartTarget</span><span id="middle">Middle</span></div><span id="end">RangeEndTarget</span></div>
		<div id="new_parent"></div>
	</body></html>`)
	runMoveStateScript(t, r, `
		const oldParent = document.getElementById("old_parent");
		const movable = document.getElementById("movable");
		const middle = document.getElementById("middle");
		const end = document.getElementById("end");
		const range = new Range();
		range.setStart(document.getElementById("start"), 0);
		range.setEnd(end, 0);
		if (!range.intersectsNode(middle)) throw new Error("range did not intersect middle before move");
		document.getElementById("new_parent").moveBefore(movable, null);
		if (range.startContainer !== oldParent) throw new Error("startContainer did not snap to the old parent: " + range.startContainer.nodeName);
		if (range.endContainer !== end) throw new Error("endContainer changed: " + range.endContainer.nodeName);
		if (range.intersectsNode(middle)) throw new Error("range still intersects a node that moved outside it");
	`)
}

func TestMoveBeforeQueuesRemovalAndInsertionMutationRecords(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<div id="old_parent"><p id="target"></p></div>
		<div id="new_parent"></div>
	</body></html>`)
	runMoveStateScript(t, r, `
		const oldParent = document.getElementById("old_parent");
		const newParent = document.getElementById("new_parent");
		const target = document.getElementById("target");
		const observer = new MutationObserver(function() {});
		observer.observe(oldParent, {childList: true});
		observer.observe(target, {childList: true});
		observer.observe(newParent, {childList: true});
		newParent.moveBefore(target, null);
		const records = observer.takeRecords();
		if (records.length !== 2) throw new Error("record count: " + records.length);
		if (records[0].target !== oldParent) throw new Error("removal target: " + records[0].target.nodeName);
		if (records[0].removedNodes.length !== 1 || records[0].removedNodes[0] !== target) throw new Error("removedNodes did not contain the moved node");
		if (records[1].target !== newParent) throw new Error("insertion target: " + records[1].target.nodeName);
		if (records[1].addedNodes.length !== 1 || records[1].addedNodes[0] !== target) throw new Error("addedNodes did not contain the moved node");
		observer.disconnect();
	`)
}

func TestMoveBeforeRunsCustomElementReactionsInTreeOrder(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body><section id="section"></section></body></html>`)
	runMoveStateScript(t, r, `
		const reactions = [];
		class MoveFallback extends HTMLElement {
			disconnectedCallback() { reactions.push("outer disconnected:" + this.isConnected); }
			connectedCallback() { reactions.push("outer connected:" + this.isConnected); }
		}
		class MoveNested extends HTMLElement {
			disconnectedCallback() { reactions.push("inner disconnected:" + this.isConnected); }
			connectedCallback() { reactions.push("inner connected:" + this.isConnected); }
		}
		customElements.define("x-move-fallback", MoveFallback);
		customElements.define("x-move-nested", MoveNested);
		const outer = document.createElement("x-move-fallback");
		const inner = document.createElement("x-move-nested");
		outer.appendChild(inner);
		document.body.appendChild(outer);
		reactions.length = 0;
		document.getElementById("section").moveBefore(outer, null);
		const want = "outer disconnected:true|outer connected:true|inner disconnected:true|inner connected:true";
		if (reactions.join("|") !== want) throw new Error("reactions: " + reactions.join("|"));

		const moveOnly = [];
		class MoveAtomic extends HTMLElement {
			connectedMoveCallback() { moveOnly.push("move"); }
			connectedCallback() { moveOnly.push("connected"); }
			disconnectedCallback() { moveOnly.push("disconnected"); }
		}
		customElements.define("x-move-atomic", MoveAtomic);
		const atomic = document.createElement("x-move-atomic");
		document.body.appendChild(atomic);
		moveOnly.length = 0;
		document.getElementById("section").moveBefore(atomic, null);
		if (moveOnly.join("|") !== "move") throw new Error("atomic reactions: " + moveOnly.join("|"));
	`)
}

func TestMoveBeforePreservesModalDialogState(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<section id="old_parent"><dialog id="dialog"></dialog></section>
		<section id="new_parent"></section>
	</body></html>`)
	runMoveStateScript(t, r, `
		const dialog = document.getElementById("dialog");
		dialog.showModal();
		if (!dialog.matches(":modal")) throw new Error("dialog was not modal after showModal");
		document.getElementById("new_parent").moveBefore(dialog, null);
		if (!dialog.matches(":modal")) throw new Error("moveBefore cleared modal state");
	`)
}

func TestMoveBeforePreservesFullscreenElement(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<section id="old_parent"><div id="item"></div></section>
		<section id="new_parent"></section>
	</body></html>`)
	runMoveStateScript(t, r, `
		const item = document.getElementById("item");
		if (document.fullscreenElement !== null) throw new Error("fullscreenElement was not null initially");
		item.requestFullscreen();
		if (document.fullscreenElement !== item) throw new Error("requestFullscreen did not set fullscreenElement");
		document.getElementById("new_parent").moveBefore(item, null);
		if (document.fullscreenElement !== item) throw new Error("moveBefore cleared fullscreenElement");
		document.exitFullscreen();
		if (document.fullscreenElement !== null) throw new Error("exitFullscreen did not clear fullscreenElement");
	`)
}

func TestWindowNamedPropertyFollowsMovedElement(t *testing.T) {
	r := newMoveStateRuntime(t, `<!doctype html><html><head></head><body>
		<img name="target2" data-target2>
		<div id="host"></div>
	</body></html>`)
	runMoveStateScript(t, r, `
		const target = document.querySelector("[data-target2]");
		if (window.target2 !== target) throw new Error("window named property did not resolve the img: " + String(window.target2));
		const host = document.getElementById("host");
		const shadowRoot = host.attachShadow({mode: "open"});
		const div = document.createElement("div");
		shadowRoot.appendChild(div);
		div.moveBefore(target, null);
		if (window.target2 !== undefined) throw new Error("window named property still resolved an element inside a shadow root: " + String(window.target2));
		document.body.moveBefore(target, null);
		if (window.target2 !== target) throw new Error("window named property did not come back after moving into the document");
	`)
}
