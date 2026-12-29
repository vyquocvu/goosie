# Project: Goosie Browser

## Architecture

Goosie is a browser engine written in Go. It implements its own web front end — a
real DOM, a CSS cascade, style resolution, and layout — and renders through a fixed
256px tile frame path: a CPU tile rasterizer with a worker pool, a damage-blit
composer, and a vsync-paced UI loop.

The engine pipeline is **Parse → Style → Layout → Paint**, wired in
`internal/engine/engine.go`. `engine.NewSession` in that file runs it end to end:

1. **Admission + parse** — byte cap checked, then `dom.ParseBounded` under node,
   depth, and attribute caps enforced by the engine limits.
2. **Scripts** — `<script>` bodies execute in document order against the same DOM
   through the goja runtime in `internal/js`; `runParserScript` in
   `internal/engine/engine.go` keeps script errors non-fatal.
3. **Stylesheets** — `<style>`, inline `style=""`, and `<link rel=stylesheet>` are
   collected in one document walk, with linked sheets fetched concurrently into
   reserved slots so document-order cascade position survives (`checkedSheets` in `internal/engine/limits.go`);
   `@import` expands to depth 4.
4. **Fonts** — `@font-face` jobs are fetched and registered before style resolution,
   or deferred for progressive paint (`loadFonts` in `internal/engine/engine.go`).
5. **Style / cascade** — a per-session `style.Resolver` prepends the UA sheet and
   keeps a key-bucketed rule index compiled for that stylesheet set; style and
   pseudo-element passes share it across interactions. It computes per-element
   style on each pass. Cascade entries sort by importance split, then origin,
   then specificity, then document order (`sortCascade` in `internal/style/resolver.go`).
6. **Images** — `<img src>` and CSS `background-image` refs are fetched under a worker
   and byte/pixel budget, each passing `image.Probe` admission before decode
   (`loadImages` in `internal/engine/engine.go`).
7. **Layout** — `Session.Reflow` in `internal/engine/engine.go` builds the box arena (`layout.Build`) and
   runs the passes in a fixed order: block, inline, float, flex, grid, table, then
   positioning for relative/absolute/fixed.
8. **Paint** — `Session.PaintChecked` in `internal/engine/paint.go` validates scale, arena, and document extent, then
   `paint.Builder` walks the arena into a frozen per-layer display list.
9. **Raster + composite** — `raster.Scheduler` plans tiles per frame, the worker pool
   rasterizes them, `surface.Composer` damage-blits into the backing store, and
   `surface.Loop` drives BeginFrame → Submit → ComposeInto → Present per vsync.

Post-load JS mutations flow through an invalidation batch; `PumpJS` resolves
styles for the full document when a script changes the DOM. Geometry-neutral
style results can reuse the current arena after updating its node style pointers,
provided it has no anonymous boxes; insertion/removal, layout-affecting style
changes, and anonymous boxes keep the full layout rebuild fallback. Same-value
attribute, `checked`, and `value` writes are suppressed so they do not trigger
that pipeline. `Session.Refresh` (non-full-doc plans) and `RefreshNode` first try
an incremental pass (`internal/engine/refresh.go`): when the author CSS and
viewport are unchanged and the DOM tree is stable, `ResolveViewportIncrementalDelta`
re-resolves only dirty subtrees, and paint-only results (per `layoutStyleEqual`)
refresh arena style pointers and placeholder styles in place — no layout rebuild.
Geometry changes, anonymous boxes, tree changes, or a different author CSS fall
back to the full rebuild. Scroll-only plans apply the new scroll offset and rerun
`layout.Positioning` only on an actual scroll delta; positioning records each
relative/sticky/offset-path shift per object and undoes it before re-applying, so
repeated scroll updates are idempotent. Single-line text input edits repaint
without layout when no synchronous input handler mutates the DOM; a fixed-size
(`width` and `height` both definite) textarea whose live single-line value still
fits its content box does the same, painting the live value over the stale
fragments, while auto-sized or wrapped textareas still run layout.

These are implemented subsets, not complete conformance. `docs/roadmap.md` holds the
current production-readiness review and the ordered release gates.

## Code Layout

### `internal/`

| Package | Responsibility |
| --- | --- |
| `archtest` | Mechanically enforces import boundaries, cgo confinement, gofmt, and the no-mutable-globals rule. No shipped binary imports it. |
| `atomicfile` | Atomic file write helper for durable local store persistence. |
| `ax` | Accessibility tree node types derived from a laid-out document. Zero dependencies so engine, surface, and platform share one node type. |
| `bookmarks` | Profile's starred pages as an ordered JSON list persisted to disk. |
| `browser` | Application layer extracted from `cmd/goosie`: internal-page presentation, document preparation, and navigation URL classification; download resume/page actions and profile construction; privacy clear-data and cookie-site operations; keyboard/pointer/IME routing decisions; chrome tab-shortcut, context-menu item, and bitmap damage decisions; browsing-context origin and `postMessage` policy; omnibox suggestion ranking; and startup/session-restore policy. Imports `ax`, `bookmarks`, `dom`, `download`, `flags`, `frame`, `history`, `js`, `net`, `perms`, `preferences`, `session`, `userscript`, and `viewsource` — never `raster`, platform, `surface`, `toolbar`, or `tabs`. Document navigation, window lifecycles, and platform wiring stay in `cmd/goosie`. |
| `css` | CSS tokenizer and stylesheet parser: selectors, values, `calc()`, `@keyframes`, `@font-face`, transitions, transforms, filters, `@media`/`@supports`, shadow-DOM CSS, and interactive `:hover`, pointer `:active`, `:focus`, `:focus-visible`, `:focus-within`, and form-state pseudo-classes. |
| `dom` | HTML parser building the `Document` tree with interned atoms, bounded parsing, and DOM events. |
| `download` | Decides whether a response must be saved instead of rendered; streams it to a temporary file with progress/cancellation, then finalizes it collision-free. |
| `engine` | Wires the front end into the frame path: `Session`, events, focus, forms, selection, IME, animations, transitions, invalidation, refresh, accessibility, and every admission limit. Session subsystem state is grouped in embedded value structs (`imageResourceState`, `styleCacheState`, `fontLoadState`, `focusKeyboardState`, `scriptSourceState`, `scriptRuntimeState`, `formInteractionState`, `pressSelectionState`, `dragInteractionState`, `touchState`, `scriptErrorState`, `viewportState`, `mixedContentState`, `navigationState`, `animationPendingState`, `pipelineState`, `sessionLockState`). |
| `frame` | Geometry, premultiplied bitmaps, tile grid, layers, plans, bitmap pool, frame recorder, glyph value types plus the `FontSource` contract, and shared antialiased line/dot drawing primitives. The dependency leaf: it imports nothing from the rest of the engine. |
| `history` | Profile's global visit log, capped and persisted. |
| `image` | Image decode admission: `Probe` and `Decode` under hard size, dimension, and pixel limits. |
| `js` | Per-document JavaScript runtime on goja with DOM bindings, fetch/CORS/CSP, WebSocket, workers, storage, Canvas 2D, custom elements, shadow DOM, observers, URL, TextEncoding, FormData, AbortController, crypto, and performance. Media queries, event bindings, data transfer, node attributes, and serialization have focused same-package files; range, selection/execCommand/deletion editing, character data, URL resolution, DOMTokenList, NamedNodeMap, reflection, image loading, input controls, constructors, event handlers, anchor interface, node/HTML accessors, cross-origin and cross-realm iframe handling, and custom-element registry/parser/lifecycle/form state are also grouped in same-package files; font, CSSOM wrapper, and scroll fields live in embedded value state. Per-document API state belongs to its `Runtime`. |
| `layout` | Builds a flat arena of positioned boxes from a styled DOM tree: block, inline, float, flex, grid, table, positioning, anonymous block wrapping. Flex row/column sizing, vertical block flow, and table column/cell sizing are grouped in same-package modules; intrinsic/flex-intrinsic/replaced sizing, inline reflow, percentage-height quirks, box sizing, flow classification, margin collapse, percentage/gap resolution, and table caption/row/structure/intrinsic helpers are also grouped by responsibility. The large `layoutTable` and `blockIntoInner` algorithms remain single functions pending runtime-verified decomposition. |
| `net` | HTTP transport, bounded document responses, streaming top-level responses, response cache, cookie jar, HTTP/2 config, and a dial-time private-address guard. Policy-free by design — the engine supplies the predicate. |
| `paint` | The display list: a frozen, flat sequence of drawing commands per compositing layer. Also the synthetic benchmark scene generator. |
| `platform` | Chooses and constructs the window backend. `platform/headless` is a `surface.Window` with no display; `platform/darwin` is an NSWindow paced by CVDisplayLink and is the only place cgo is allowed. |
| `raster` | Turns frozen paint lists into tile pixels: glyph atlas, per-tile CPU rasterizer, worker pool, and the `Scheduler` that sequences one frame. |
| `session` | Persists open tabs across restarts. |
| `style` | Style resolution and the CSS cascade: UA stylesheet, rule index, cascade ordering, inheritance, presentational hints, custom properties and `var()`, pseudo-elements, gradients, custom fonts. Computed style types, resolver/cascade, keyword serialization, and font, background, box, and transition helpers are grouped by responsibility; container queries, custom-property expansion, property inheritance, border colors, logical sizing, presentational hints, cascade wide keywords, inline/calc helpers, default style/UA sheet, compute helpers, length resolution, keyword/flex/color/background/list/text-decoration/custom-font parsers, and split property-application handlers (layout, content/size, margin/border, inset/background, font/text, flex/grid, effects) are in focused same-package files. |
| `surface` | The presentation boundary: the window contract platforms implement, the event vocabulary that crosses it, the damage-blit `Composer`, and the UI-thread `Loop`. Depends on no platform code. |
| `tabs` | Tab-strip chrome: `TabManager`, per-tab session/layer/scroll, tab layout and drawing. It uses the frame font contract rather than depending on the raster package. |
| `toolbar` | Browser toolbar chrome: address-bar input, per-tab navigation history, layout and drawing. It uses the frame font contract rather than depending on the raster package. |

### `cmd/`

| Binary | Responsibility |
| --- | --- |
| `goosie` | The browser binary: the document engine behind a window. It keeps navigation and window orchestration plus platform wiring; download/profile/privacy data operations, interaction routing, chrome decisions, and omnibox ranking live in `internal/browser`. Interactive, `-gate`, and `-bench` modes share one code path. |
| `goosie-headless` | Renders an HTML file to a PNG through the same pipeline. |
| `wpt-runner` | Runs curated Web Platform Tests, driven by `testdata/wpt-config.json`. |
| `dump-url`, `dump-layout`, `dump-paint`, `dump-fonts`, `debug-layout`, `test_colors` | Diagnostics for parity and rendering work. |

## Import Rules

The full allowed-imports table lives in `internal/archtest/rules.go` and is
enforced by `go test ./internal/archtest/`. Anything absent from the table is a
violation, and an internal package with no entry has no engine imports allowed at all —
a new package must be added deliberately. `test/` and `cmd/` are free: they may reach
anything.

Two layering chains run through the table:

- **Frame path**: `frame` ← `paint` ← `surface` ← `raster`. Platform backends depend on
  `frame` and `surface`; `toolbar` depends on `frame` and `surface`; `tabs` depends on
  `frame`, `toolbar`, `engine`, and `manifest`. Shipped command binaries wire the
  raster package into the frame path; internal platform, toolbar, and tabs packages do
  not import `raster`.
- **Front end**: `dom` ← `css` ← `style` ← `layout`, all feeding `paint` and `engine`.
  `engine` may import `ax`, `dom`, `css`, `style`, `layout`, `paint`, `frame`, `image`,
  `js`, `media`, and `userscript`. `tabs` may import `engine`.

The `browser` package may import `internal/ax`, `internal/bookmarks`, `internal/dom`, `internal/download`, `internal/flags`, `internal/frame`, `internal/history`, `internal/js`, `internal/net`, `internal/perms`, `internal/preferences`, `internal/session`, `internal/userscript`, and `internal/viewsource`; navigation, window lifecycles, and platform wiring stay in `cmd/goosie`, and `browser` never imports `raster`, platform, `surface`, `toolbar`, or `tabs`. Also enforced:
cgo appears in exactly one directory (`internal/platform/darwin`),
including via `//go:build` cgo tags; every `.go` file is gofmt-clean; `internal/` has no
mutable package-level globals (`cmd/` is exempt — a binary keeps its own flags and
counters); and no banned GUI toolkit is linked (`fyne.io`).

## Interface Contracts

### `surface.Window`
Platform backends implement `surface.Window`. The surface package knows nothing about
platforms; a backend satisfies the interface.

### `surface.Scheduler`
`Loop` depends on a scheduler *interface*, so `surface` never imports `raster`.

### `raster.Scheduler`
The scheduler reports the content version its tiles were painted at. A version bump
retries a tile that failed under the old one.

### `frame.Recorder`
Records frame plans and reports counters (style passes, layout passes, allocs) that the
gate suite asserts on.

### `frame.FontSource`
Defines the glyph and line-metric contract used by toolbar and tab-strip drawing.
`raster.Fonts` implements it; glyph masks and color layers are frame value types.

### `Session.PaintChecked`
Binaries processing untrusted input must call `PaintChecked`, not `Paint`. It validates
scale, arena, and document extent before painting. `cmd/goosie` and `cmd/goosie-headless`
both use it; only the `cmd/dump-paint` diagnostic calls unchecked `Paint`.
`test/entrypoints/limits_test.go` guards this contract.

## Resource Limits

Per-document admission caps are declared by `MaxDocumentBytes`, `MaxDocumentNodes`,
`MaxDocumentDepth`, `MaxCSSBytes`, `MaxLayoutObjects`, `MaxDocumentTiles`, and
`MaxTileCacheBytes` in `internal/engine/limits.go`; image decode caps are
`MaxImageDimension` and `MaxDecodedImagePixels` in `internal/image/decode.go`.
Notable ones: `MaxDocumentBytes` 16 MiB,
`MaxDocumentNodes` 1000000, `MaxDocumentDepth` 128, `MaxCSSBytes` 4 MiB,
`MaxLayoutObjects` 4194304, `MaxDocumentTiles` 524288, `MaxTileCacheBytes` 64 MiB,
`MaxImageDimension` 8192, `MaxDecodedImagePixels` 16 M. Image data is probed for encoded
size, dimensions, and pixel count *before* full decode, then re-checked after.

Network access additionally goes through a private-address guard
(`internal/net/address_guard.go`, `engine.AddressBlocked`) that rejects local hosts for
public initiators and https→http downgrades.

## Testing

```bash
go test ./...                            # everything
go test -race ./...                      # race detector
go test ./internal/archtest/             # import, cgo, gofmt, globals rules
go test ./test/gate -run TestGate -v     # gate suite
make gate bench wpt-pilot                # see Makefile
```

All tests pass on a machine with no display. Gates and surface tests run against
`platform/headless`, which exercises the same loop, scheduler, composer, and `Present`
path a real window does. Timing budgets are gated only on the macOS nightly
(`scripts/v2-gate-check.sh`), deliberately not on CI.

`test/` holds one directory per unit under test, mirroring `internal/`, plus five special
suites: `domtest` (fixture builder under engine resource caps), `entrypoints` (the
checked-paint contract for the binaries), `gate` (frame-path exit criteria, asserted on
counters rather than durations), `gatecheck` (tests the gate script itself), and `wpt`
(curated Web Platform Tests against a pinned upstream commit).

Supporting assets: `testdata/render/` is the HTML fixture corpus scored against
Chromium/Playwright references; `testdata/interaction-parity/` holds event fixtures with
a Chromium `reference-events.json` for interaction parity; `scripts/` holds the Playwright
verification scripts, the WPT and parity runners, and the footprint/release smoke checks.

## Visual Verification

Pure backend changes with no user-visible output require the automated tests above. When
UI features are added, visual verification through headless comparison against a
reference browser is required before the work can be considered complete.
