# Backlog — perf-scan setup phase

Chỉ chứa finding đã `verified` (xem `flow.md`). Phase này không sửa mục nào; thứ hạng có thể đổi khi có baseline mới. ID có tiền tố theo nhóm rule trong `scan-rules.md`; mục trùng defect đã có trong `docs/qa-open-defects.json` thì trỏ tới defect đó thay vì mở mới.

## Template khi thêm mục

```md
### <ID> — <tên ngắn>
- Trạng thái/severity: verified · Important|Nit|Pre-existing
- Vị trí: <file + tên hàm>
- Bằng chứng: <lệnh + số đo, đường dẫn báo cáo lát>
- Tác động: <trang/thao tác nào chịu ảnh hưởng, đo bằng gì>
- Chưa biết: <phần chưa root-cause>
- Điều kiện đóng: <lệnh đo lại trước/sau phải đạt gì>
- Ước lượng: S|M|L
```

## Mục đã vào hàng (seed từ baseline 2026-12-20)

### PERF-001 — CSSOM snapshot walk toàn DOM mỗi lần đọc style, không cache theo revision
- Trạng thái/severity: verified · Important · **một phần (2026-12-20)**: cache đúng đã vào tree; đo lại cho thấy chỉ Việt Nam −6,5% user CPU. Số 9s/22s của các lần đo trước bị **rút lại** (cache stale render thiếu style, PNG 72-75KB thay vì 270-343KB).
- Vị trí: `internal/js/cssom_overlay.go`:`Runtime.cssomOverlaySnapshot`; `internal/js/style_sheets.go`:`styleSheetOwners`; `internal/engine/computed_style.go`:`flushCSSOMStyles`/`refreshStylesForCSSOMRead`.
- Bằng chứng: `sample` 5s trên bài Việt Nam — leaf nóng nhất `dom.(*Node).Walk`, `styleSheetOwners.func1`, `baseURLForDocument.func1`; hàm snapshot được gọi trước khi engine so revision nên early-out không tránh được chi phí. Báo cáo: `baseline-2026-12-20.md`.
- Đo trước/sau 2026-12-20 (cùng harness, sha `66695c09` dirty): trước Trang Chính 20s/19.50s user/373MB, Việt Nam 89s/91.94s user/2.88GB; sau Trang Chính 20s/19.32s user/395MB, Việt Nam 86s/85.93s user/2.85GB. Chi tiết + lệnh: `reports/2026-12-20-66695c09-PERF-001.md`.
- Tác động: mỗi `getComputedStyle`/`getBoundingClientRect`/observer-check trên trang có `<link>` đều trả giá O(số node) × số sheet; nhân với số entry observer.
- Chưa biết: phần `Walk` còn lại khi DOM mutation liên tục (owner list phải walk lại sau mỗi mutation để không stale); chưa có profile của bản cuối.
- Điều kiện đóng: owner list được cập nhật tăng dần (không walk lại mỗi mutation), đo bằng `scripts/perf-baseline.sh`: user CPU Việt Nam giảm ≥ 25% so với 91.94s, hoặc `sample` không còn `dom.(*Node).Walk` dưới `flushCSSOMStyles`; test js/engine xanh.
- Ước lượng: M

### PERF-002 — Refresh/RefreshNode/Restyle đều rebuild toàn trang và re-parse toàn bộ CSS
- Trạng thái/severity: verified · Important (kèm Nit trùng lặp E2/E1)
- Vị trí: `internal/engine/refresh.go`:`Session.Refresh` và `Session.RefreshNode` (hai thân gần như giống hệt, đều `ResolveViewport` + `buildLayoutWithGeneratedImages` toàn bộ); `internal/engine/engine.go`:`RestyleAndReflow` fallback.
- Bằng chứng: đọc code — nhánh "subtree/style objects" trong `Refresh` thực hiện đúng các bước toàn trang như nhánh `FullDoc`, và re-parse mọi sheet từ chuỗi mỗi lần gọi. `PROJECT.md` cũng ghi subtree style/layout chưa incremental.
- Tác động: một mutation nhỏ của JS trang (MediaWiki) trả giá restyle+layout toàn trang; đây là mặt CPU của hiện tượng giật khi cuộn/tương tác.
- Chưa biết: tần suất thực tế của đường subtree trên Wikipedia (cần đếm counter `layoutBuilds`/`styleResolves` qua một lượt cuộn).
- Điều kiện đóng: thao tác sửa một node không tăng `layoutBuilds` toàn trang (đếm bằng `workCounts`/gate report), kèm bench `BenchmarkMutationRestyle` không xấu đi.
- Ước lượng: L

### PERF-003 — Trang không bao giờ settle vì observer/timer kích hoạt lại mỗi pump
- Trạng thái/severity: verified · Important
- Vị trí: `internal/engine/engine.go`:`Session.PumpJS` (gọi `Tick` mỗi vsync qua `cmd/goosie`:`framePath.pumpJS`); `internal/engine/engine.go`:`Session.Reflow` gọi `CheckIntersections` cuối mỗi reflow; `cmd/goosie/drive.go`:`steadyDriver.frameReady` (gia hạn tới 3×deadline khi còn progress).
- Bằng chứng: bài Việt Nam 80,4s kết thúc bằng `screenshot did not settle: deadline`; gate mode frame đầu vsync→plan 84s. Chi tiết trong `baseline-2026-12-20.md`.
- Tác động: đứng hình khi mở trang; screenshot/interactive đều trả giá chờ vô ích dù hình đã đủ.
- Chưa biết: phần nào là timer của trang thật không bao giờ ngừng vs. phần nào là vòng lặp tự kích hoạt của engine (IO callback mutate → reflow → IO).
- Điều kiện đóng: cùng URL settle ở lần chạy đầu tiên trong budget của driver, không đổi ngưỡng driver để đạt được.
- Ước lượng: M (phụ thuộc PERF-001)

### LAYOUT-001 — Link "Trợ giúp:" chồng chữ và header wrap giữa cụm trên Trang Chính
- Trạng thái/severity: verified (triệu chứng) · Important — root-cause chưa xác minh
- Vị trí: chưa xác định; nghi phạm thuộc `internal/layout` (inline/flex header của Vector 2022). `GOOSIE-WIKIHEADER-001` đã `closed` 2026-12-09 cho overflow cũ.
- Bằng chứng: PNG baseline 2026-12-20 — "FAQGiúp đỡHướng dẫnGhổ thưGuestbook" chồng ký tự; "Quyên góp"/"Tạo tài khoản" bị bẻ dòng giữa cụm. Xem `baseline-2026-12-20.md`.
- Tác động: trang chủ Wikipedia đọc không được ở hai vùng cố định trên mọi lần mở.
- Chưa biết: selector/thuật toán nào gây overlap (inline advance hay flex min-content); cần fixture thu nhỏ từ HTML thật.
- Điều kiện đóng: fixture thu nhỏ đỏ trước/xanh sau + PNG hai URL không còn overlap, parity corpus không hồi quy badge.
- Ước lượng: M

### SCROLL-001 — Trần scroll theo painted extent
- Trạng thái/severity: verified · Important — đã có defect `GOOSIE-SCROLLCEILING-001` (P2, open) trong `docs/qa-open-defects.json`; mục này chỉ trỏ tới, không mở trùng.
- Vị trí: `cmd/goosie/document_loader.go` (extent từ display list) và `internal/raster/scheduler.go` (clamp scroll).
- Điều kiện đóng: theo defect gốc; bổ sung đo lại bằng `perf-baseline.sh` cho trang có block cuối không paint.
- Ước lượng: M

### LIVE-001 — Trang thật hỏng lặng (exit 0, stderr trống)
- Trạng thái/severity: verified · Important — đã có defect `GOOSIE-LIVE-001` (P1, open); mục này chỉ trỏ tới.
- Vị trí: nhiều đường (fetch/response, script error không quan sát được, layout rỗng).
- Điều kiện đóng: theo defect gốc; trong phase này chỉ bổ sung URL/fixture tái hiện khi scan các lát liên quan.
- Ước lượng: L

### PERF-004 — `collectInitialSnapScrollers` materialize full computed-style map cho mọi node chỉ để đọc `scroll-snap-type`
- Trạng thái/severity: **fixed (working tree, chờ commit)** · Important
- Vị trí: `internal/js/cssom_view.go`:`Runtime.collectInitialSnapScrollers`; `internal/js/computed_style.go`:`Runtime.snapTypeForNode`, `Runtime.SetScrollSnapTypeProvider`; `internal/engine/computed_style.go`:`Session.staticScrollSnapType`; `internal/engine/engine.go`:`NewSession`.
- Bằng chứng trước: `SIGQUIT` tại 10s trên bài Việt Nam (`3efc9343`, dirty=false) bắt goroutine 424 runnable ở `runtime.mapassign_faststr` ← `styleValuesFrom` ← `staticComputedStyleValues` ← `snapComputedValues` ← `collectInitialSnapScrollers.func1`. Báo cáo: `reports/2026-12-20-3efc9343-js-engine.md`.
- Cách sửa: thêm fast-path `ScrollSnapTypeFunc` trả trực tiếp `(scrollSnapTypeValue(cs), true)` không gọi `styleValuesFrom`; fallback sang `snapComputedValues` khi provider chưa gắn. Test hồi quy: `internal/js/snap_scrollers_test.go`:`TestCollectInitialSnapScrollersUsesFastProvider` (pass).
- Kết quả đo lại (Linux x86_64, Go 1.26.11, 1440×900 DPR 1, headless, `artifacts/perf-scan/after-perf004-3efc9343/`):
  - Trang Chính: wall `14.41s → 13.41s` (-1.00s, -6.9%), RSS `181,872 KB → 180,344 KB`, PNG giữ nguyên `245,185 B`.
  - Việt Nam: wall `44.90s → 42.91s` (-1.99s, -4.4%), Max RSS `2,402,356 KB → 2,145,160 KB` (**-257 MB, -10.7%**), sys `7.80s → 6.06s` (**-22%**), PNG giữ nguyên `327,129 B`.
- Chưa biết: Việt Nam vẫn ~42.9s / ~2.1 GB RSS và `deadline` — nút nóng tiếp theo chuyển sang `PERF-005`.
- Điều kiện đóng: đã đạt (0 lần gọi `staticComputedStyle` trong `collectInitialSnapScrollers`, test xanh, `go vet` và `archtest` xanh, delta đo được trước/sau).
- Ước lượng: S (đã xong)

### PERF-005 — `resolvePseudoElements` quét lại toàn bộ candidate selector × tối đa 5 pseudo cho từng node DOM
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/style/matcher.go`:`indexedSelector.pseudoMask`, `ruleIndex.pseudoMask`; `internal/style/pseudo.go`:`generatedPseudoBit`, `selectorPseudoMask`, `generatedPseudoMask`, `resolvePseudoElements`, `computePseudoStyle`, `PseudoStyleForRead`.
- Cách sửa: tính sẵn bitmask pseudo 1 lần khi build `ruleIndex`, short-circuit O(1) khi `index.pseudoMask == 0`, và bỏ qua candidate không mang bit pseudo trước khi gọi `MatchesPseudoElementIndexed`.
- Kết quả: `BenchmarkPseudoStylePass/no_pseudo_rules` giảm `243,448 → 185,808 ns/op` (**-23.7%**); `internal/style`, `test/style`, `archtest` xanh.
- Ước lượng: S (đã xong)

### PERF-006 — `collectFloatIntrusions` duyệt lại toàn bộ sibling mỗi lần gọi `inlineInto`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/layout/arena.go`:`Arena.floatKids`; `internal/layout/inline.go`:`collectFloatIntrusions`, `floatChildren`.
- Bằng chứng: `SIGQUIT` tại 25s trên `Việt_Nam` (`artifacts/perf-scan/after-perf005-3efc9343/sigquit25.log`) bắt goroutine runnable trong `collectFloatIntrusions` ← `inlineInto` ← `gridItemMaxContentW`.
- Cách sửa: memoize danh sách child là float hoặc chứa float trên `Arena` theo cùng vòng đời với `floatSubtree`.
- Kết quả: `internal/layout`, `test/layout`, `archtest` xanh.
- Ước lượng: S (đã xong)

### PERF-007 — `dom.(*Node).IsConnected` cấp phát `map[*Node]struct{}` mỗi lần gọi
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/dom/node.go`:`Node.IsConnected`.
- Bằng chứng: `pprof -alloc_space` trên `Việt_Nam` (`artifacts/perf-scan/pprof-vn-3efc9343/mem.prof`) đo được **876.86 MB (5.42%)** đến từ `IsConnected` (qua `css.IsFocused`).
- Cách sửa: đổi sang Floyd tortoise-and-hare (2 con trỏ trên stack, **0 byte alloc**, giữ nguyên chống cycle).
- Kết quả: `IsConnected` biến mất hoàn toàn khỏi top allocators trong `mem.prof` sau sửa; tổng `alloc_space` giảm `15.81 GB → 13.98 GB` (`14,317.81 MB`).
- Ước lượng: S (đã xong)

### PERF-008 — `layout.collectInline` → `Arena.Alloc` chiếm 50.8% tổng allocation (`7.28 GB`) trên bài `Việt_Nam`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/layout/inline.go`:`collectInline`.
- Cách sửa: khi `len(words) == 1 && k.Node.DataContent == word`, tái sử dụng trực tiếp `nodeID` và reset `X/Y/W/H/Baseline/flags` thay vì gọi `a.Alloc()` + copy `*k.Node` lặp lại qua các pass `clearInlineLaidOut` + `inlineInto`.
- Kết quả (`artifacts/perf-scan/after-perf008/`):
  - `Arena.Alloc`: **`5,170 MB` → biến mất khỏi top 10**!
  - `collectInline` cum: **`7,275 MB → 1,296 MB` (-82.2%)**.
  - `Việt_Nam` Max RSS: **`2,409 MB → 1,338 MB` (-1.07 GB, -44.5%!)**.
  - `Trang_Chính` Max RSS: **`171 MB → 158 MB` (-13 MB)**.
  - Total `alloc_space`: **`14,318 MB → 12,787 MB` (-1.53 GB)**.
  - `internal/layout`, `test/layout`, `internal/archtest`, `go vet` đều pass.

### Tổng hợp đo lại trước commit (Linux x86_64, Go 1.26.11, `1440×900`, `DPR=1`, headless)
- `Trang_Chính`: `14.41s → 13.56s` (**-0.85s, -5.9%**), RSS `181.9 MB → 167.1 MB` (**-14.8 MB**), PNG giữ nguyên `245,185 B`.
- `Việt_Nam`: `44.90s → 37.93s` (**-6.97s, -15.5%**), PNG giữ nguyên `327,129 B`.
- `PERF-001` đã cache `Runtime.documentBaseURL()` theo `r.mutations` (`internal/js/element_interfaces.go`, `internal/js/js.go`).

### PERF-009 — `collectCSSOMSheets` rewrite URL, expand `@import` và re-parse toàn bộ stylesheet mỗi lần `flushCSSOMStyles`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/engine/limits.go`:`cssTextCache.lookupExpanded`/`storeExpanded`/`lookupParsed`/`storeParsed`; `internal/engine/computed_style.go`:`collectCSSOMSheets`, `parseCSSOMSources`.
- Bằng chứng trước (`after-perf008/mem.prof`): `collectCSSOMSheets` chiếm `5,138 MB` (`40.19%`) gồm `parseCSSOMSources` `1,860 MB`, `absolutizeCSSURLs` `866 MB`, `expandCSSImports` `833 MB`, `walkDocument` `1,579 MB`.
- Kết quả (`after-perf009/mem.prof`):
  - **`Việt_Nam` lần đầu SETTLE sạch (`stderr: ""`)** — không còn `screenshot did not settle: deadline`!
  - `parseCSSOMSources`: **`1,860 MB → 546 MB` (-70.7%)**.
  - `absolutizeCSSURLs` (`866 MB`), `expandCSSImports` (`833 MB`), `strings.Builder.WriteByte` (`964 MB`): **biến mất khỏi top 10**.
  - `internal/engine`, `internal/archtest`, `go vet` xanh.
  - Nút nóng mới duy nhất chiếm `41.1%` (`6,828 MB`): `PERF-010` (`engine.walkDocument`).

### PERF-010 — `engine.walkDocument` cấp phát `seen`/`idCount` lớn lặp lại trong `collectCSSOMSheets`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/engine/limits.go`:`walkDocument`; `internal/engine/engine.go`:`Session.cssomStats*`; `internal/engine/computed_style.go`:`collectCSSOMSheets`.
- Cách sửa: đổi `seen` sang `map[*dom.Node]struct{}` và cache `(documentStats, inline cssBudget)` trên `Session` theo `(s.Doc, s.styleDOMSeq)` khi `s.opMu` đang giữ (giữ nguyên toàn bộ kiểm tra cycle/limits khi DOM thay đổi).
- Kết quả (`after-perf010/mem.prof`):
  - `walkDocument`: **`6,828 MB → 4,479 MB` (-2.35 GB, -34.4%)**.
  - Total `alloc_space`: **`16,610 MB → 14,148 MB` (-2.46 GB, -14.8%)**.
  - `Việt_Nam` wall: **`69.70s → 61.75s` (-7.95s, -11.4%)**, vẫn settle sạch (`stderr: ""`).
  - `internal/engine`, `internal/archtest`, `go vet` xanh.

### PERF-011 — Pre-size `seen`/`idCount`/`classCount`/`tagCount`/`stack` trong `walkDocumentWithHint`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/engine/limits.go`:`walkDocument`, `walkDocumentWithHint`; `internal/engine/computed_style.go`:`collectCSSOMSheets`.
- Cách sửa: truyền `documentStats` của lần walk trước trên cùng `s.Doc` làm capacity hint cho `walkDocumentWithHint`, triệt tiêu map-doubling trong mỗi lần validate DOM.
- Kết quả (`after-perf011/mem.prof`):
  - `walkDocument`/`walkDocumentWithHint`: **`6,828 MB → 4,479 MB → 2,175 MB` (-4.65 GB, -68.1%)**.
  - Total `alloc_space` (bản đã settle): **`16,610 MB → 11,757 MB` (-4.85 GB, -29.2%)**.
  - `Việt_Nam` vẫn settle sạch (`stderr: ""`, PNG `343,214 B`), `internal/engine`, `internal/archtest`, `go vet` xanh.

### PERF-012 — Tái sử dụng `normalScratch` / `importantScratch` trong `style.computeStyle`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/style/matcher.go`:`ruleIndex.normalScratch`, `ruleIndex.importantScratch`; `internal/style/style.go`:`computeStyle`, `capSlice`.
- Kết quả (`after-perf013/mem.prof`): `computeStyle` giảm **`2,603 MB → 2,215 MB` (-388 MB, -14.9%)**; `internal/style`, `test/style`, `archtest`, `go vet` xanh.

### PERF-013 — Dùng `floatChildren` cache trong `layout.collectNestedFloats`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/layout/inline.go`:`collectNestedFloats`.
- Kết quả (`after-perf013/`): `Trang_Chính` RSS giảm còn **`155.5 MB`** (mức thấp nhất, `-26.4 MB` so với baseline `181.9 MB`); `Việt_Nam` RSS giảm còn **`1,359 MB`** (`-1.04 GB` so với baseline `2,402 MB`), total `alloc_space` **`11,630 MB`** (`-4.98 GB` so với `16,610 MB`).

### PERF-014 — Tái sử dụng `walkScratch` (`seen`/`stack`/`idCount`/`classCount`/`tagCount`) trong `walkDocumentWithScratch`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/engine/limits.go`:`walkEntry`, `walkScratch`, `walkDocumentWithScratch`; `internal/engine/engine.go`:`Session.cssomWalkScratch`; `internal/engine/computed_style.go`:`collectCSSOMSheets`.
- Kết quả (`after-perf014/mem.prof`):
  - `walkDocumentWithHint` (`2,341 MB`): **biến mất hoàn toàn khỏi top 8**.
  - Total `alloc_space` (bản đã settle): **`16,610 MB → 9,519 MB` (-7.09 GB, -42.7%!)**.
  - `Việt_Nam` wall (settled): **`69.70s → 58.72s` (-10.98s, -15.8%)**.
  - `Trang_Chính` wall: **`13.42s`**, RSS **`155.8 MB`**.

### PERF-015 — Pre-allocate `floatIntrusion` slice trong `collectFloatIntrusions` / `collectNestedFloats`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/layout/inline.go`:`collectFloatIntrusions`, `collectNestedFloats`.
- Kết quả (`after-perf015/mem.prof`):
  - `collectNestedFloats`: **`451 MB → 377 MB` (-74 MB, -16.4%)**.
  - Total `alloc_space` (bản đã settle): **`16,610 MB → 9,350 MB` (-7.26 GB, -43.7%!)**.
  - `Trang_Chính` wall: **`13.31s`** (thấp nhất, `-1.10s` so với baseline `14.41s`).
  - `Việt_Nam` wall (settled): **`58.42s`**, RSS **`1,375 MB`** (`-1.03 GB` so với baseline `2,402 MB`).

### PERF-016 — `resolveNode` gọi `inheritStyle` lặp lại cho từng text child của cùng một element
- Trạng thái/severity: **fixed (local commit `394069d1`)** · Important
- Vị trí: `internal/style/style.go`:`resolveNode`.
- Cách sửa: cache `textStyle = inheritStyle(selfStyle)` theo từng element cha cho toàn bộ text node con trực tiếp.
- Kết quả (`artifacts/perf-scan/after-perf016c/mem.prof`): `inheritStyle` giảm **`651.51 MB → 250.16 MB` (-61.6%)**, tổng `alloc_space` `9,283.72 MB`.

### PERF-017/018 — `computePseudoStyle` clone toàn bộ `parent.Custom` map và `hasFloatIntrusions` cấp phát slice chỉ để check `len > 0`
- Trạng thái/severity: **fixed (local commit `3f8c452b`)** · Important
- Vị trí: `internal/style/pseudo.go`:`computePseudoStyle`; `internal/layout/inline.go`:`hasFloatIntrusions`, `hasNestedFloat`.
- Cách sửa: chia sẻ trực tiếp `parent.Custom` khi không có declaration bắt đầu bằng `"--"`; thêm fast-path boolean zero-alloc cho check tồn tại float tại dòng 590.
- Kết quả (`artifacts/perf-scan/after-perf017/mem.prof`): `computePseudoStyle` giảm **`455.62 MB → 189.24 MB` flat (-58.5%)**, tổng `alloc_space` `9,283.72 MB → 9,022.73 MB`, RSS `1,406,096 KB`.

### PERF-019 — `collectFloatIntrusions` / `collectNestedFloats` cấp phát mới `[]floatIntrusion` mỗi lần gọi
- Trạng thái/severity: **fixed (local commit `09164bd9`)** · Important
- Vị trí: `internal/layout/inline.go`:`floatIntrusionPool`, `collectFloatIntrusionsInto`; `internal/layout/block.go`.
- Cách sửa: tái sử dụng slice `[]floatIntrusion` qua `sync.Pool` (giới hạn cap `<= 4096`).
- Kết quả (`artifacts/perf-scan/after-perf019/mem.prof`): `collectNestedFloats` (**`387.66 MB`**) biến mất khỏi top 12; tổng `alloc_space` **`9,022.73 MB → 8,452.34 MB` (-570 MB)**.

### PERF-020 — `runDemands` cấp phát mới `[]runDemand` cho từng dòng trong `inlineInto`
- Trạng thái/severity: **fixed (local commit `3891e027`)** · Important
- Vị trí: `internal/layout/inline.go`:`demandPool`, `runDemandsInto`, `inlineInto`.
- Cách sửa: tái sử dụng slice `[]runDemand` qua `sync.Pool` theo từng block inline.
- Kết quả (`artifacts/perf-scan/after-perf020/mem.prof`): `runDemands` (**`233.38 MB`**) biến mất khỏi top 12; tổng `alloc_space` **`8,452.34 MB → 8,315.67 MB` (-137 MB, -50.0% so với `16,610 MB` lúc mới settle)**; `Việt_Nam` wall `59.78s`, `stderr: ""`.

### PERF-021 — `RestyleAndReflow` chạy `ResolveViewport` + `ResolvePseudoElements` lần 2 ngay sau khi `flushCSSOMStyles(false)` vừa resolve xong
- Trạng thái/severity: **fixed (local commit `ce8f9592`)** · Important
- Vị trí: `internal/engine/engine.go`:`Session.RestyleAndReflow`.
- Cách sửa: kiểm tra `workCounts.styleResolves` trước/sau `flushCSSOMStyles(false)`; nếu vừa resolve toàn trang thì đi thẳng sang `s.Reflow(viewportW)`.
- Kết quả (`artifacts/perf-scan/after-perf021/mem.prof`): `Việt_Nam` wall `59.78s → 58.63s`, RSS `1,552,704 KB → 1,537,176 KB`, `computeStyle` `1,988 MB → 1,955 MB`, `computePseudoStyle` `211 MB → 192 MB`, `stderr: ""`. `Trang_Chính` wall `14.11s`, PNG `556,971 B`.

### PERF-022 — `svgCanvas.paintPath` chạy point-in-polygon O(W×H×E) từng pixel, chiếm 90.5% CPU trên `Trang_Chính`
- Trạng thái/severity: **fixed (local commit `263427ab`)** · Important
- Vị trí: `internal/image/svg.go`:`svgCanvas.paintPath`.
- Bằng chứng trước (`artifacts/perf-scan/cpu-m0/tc.cpu`): `paintPath.func1` chiếm **15.43s / 17.05s (90.50% CPU)**, làm JS trên `Trang_Chính` bị `script:0: js: script execution interrupted`.
- Cách sửa: biến đổi các contour sang không gian thiết bị 1 lần theo `st.ctm`, rồi quét scanline theo từng dòng `y` với danh sách giao điểm đã sắp xếp (hỗ trợ cả `evenodd` và `nonzero` winding).
- Kết quả: `Trang_Chính` giảm **`14.11s → 7.94s` (-43.7%)**, **`stderr: ""`** (hết hẳn lỗi JS timeout, sidebar `"Giao diện"` render đầy đủ 3 nhóm radio!).

### PERF-023 — `cssomMutationChanged` gọi `flushCSSOMStyles(true)` đồng bộ trên mọi DOM mutation và `cssBudget.check` re-tokenize stylesheet đã cache
- Trạng thái/severity: **fixed (local commit `a6ac2cbb`)** · Important
- Vị trí: `internal/engine/computed_style.go`:`cssomMutationChanged`, `flushCSSOMStyles`, `parseCSSOMSources`; `internal/engine/limits.go`:`cssTextCache.lookupBudget`/`storeBudget`, `cssBudget.checkCached`.
- Bằng chứng trước (`artifacts/perf-scan/cpu-m0/vn.cpu`): `flushCSSOMStyles` qua `cssomMutationChanged` chiếm **24.13s (37.77% CPU)** (`walkDocumentWithScratch` `11.03s` + `cssBudget.check` `5.51s`).
- Cách sửa: bỏ qua `flushCSSOMStyles(true)` đồng bộ khi `CSSOMRevision` không đổi (để đọc style/layout và `RestyleAndReflow` flush lazy), cập nhật revision/signature khi `collectCSSOMSheets` báo lỗi budget để không lặp lại vô hạn, và cache delta `cssBudget` theo `(src, inline)` trong `cssTextCache`.
- Kết quả (`artifacts/perf-scan/after-perf023/`): `Trang_Chính` **`7.94s → 4.86s`**, `Việt_Nam` **`61.18s → 48.78s`** (**-12.4s**); `walkDocumentWithScratch`, `cssBudget.check`, và `parseCSSOMSources` biến mất khỏi top CPU/alloc.

### PERF-024/025 — Theo dõi `Document.BaseSeq()` và `Document.StylesheetSeq()` để loại bỏ full-DOM walk khi mutate node không liên quan
- Trạng thái/severity: **fixed (local commit `64668c81`)** · Important
- Vị trí: `internal/dom/node.go`:`Document.BaseSeq`/`StylesheetSeq`/`noteSubtreeMutation`/`noteAttrMutation`; `internal/js/element_interfaces.go`, `internal/js/style_sheets.go`, `internal/js/cssom_overlay.go`, `internal/js/js.go`; `internal/engine/computed_style.go`, `internal/engine/engine.go`.
- Bằng chứng trước (`artifacts/perf-scan/after-perf024/vn.cpu`): `baseURLForDocument` (`2.34s`), `stylesheetDOMSignature` (`3.13s`), và `styleSheetOwners` (`2.30s`) chiếm **7.77s (14.7% CPU)**.
- Cách sửa: thêm bộ đếm atomic `baseSeq` (chỉ tăng khi động vào `<base>`) và `sheetSeq` (chỉ tăng khi động vào `<style>`/`<link>` hoặc text bên trong `<style>`); dùng 2 bộ đếm này làm cache key cho `documentBaseURL`, `cachedStyleSheetOwners`, `cssomOverlaySnapshot`, và `stylesheetDOMSignature` (đồng thời bỏ `fnv.New64a()` + `[]byte` alloc trong `stylesheetDOMSignature`).
- Kết quả (`artifacts/perf-scan/after-perf025/`): `Trang_Chính` **`4.70s` (`stderr: ""`)**, `Việt_Nam` **`42.35s` (`stderr: ""`)** (**-6.43s** thêm, tổng giảm **-18.8s / -30.8%** so với `61.18s` trước `PERF-022`); `baseURLForDocument` và `stylesheetDOMSignature` biến mất khỏi top 12 CPU.

### PERF-026 — Bỏ sort `ruleIndex.candidates(n)` trước khi match và thêm fast-path cho `Attr` rỗng & khớp chính xác tag/attr
- Trạng thái/severity: **fixed (local commit `a552b6de`)** · Important
- Vị trí: `internal/style/matcher.go`:`ruleIndex.candidates`; `internal/dom/node.go`:`GetAttribute`, `GetAttributeNS`, `HasAttribute`; `internal/css/selector.go`:`matchCondition`, `lookupCSSAttribute`.
- Kết quả (`artifacts/perf-scan/after-perf026/`): `Trang_Chính` **`4.70s → 4.57s`**, `Việt_Nam` **`42.35s → 39.17s` (-3.18s)**; `candidates.func2` (`1.52s`) biến mất khỏi top 12 CPU.

### PERF-027 — Early-out `flushCSSOMStyles`/`eachIFrameChild` và đưa `opMu.TryLock()` lên trước `cssomOverlaySnapshot()`
- Trạng thái/severity: **fixed (local commit `20700de6`)** · Important
- Vị trí: `internal/engine/computed_style.go`:`flushCSSOMStyles`; `internal/js/js.go`:`eachIFrameChild`, `notifyMutation`; `internal/js/cssom_overlay.go`:`cssomOverlaySnapshot`.
- Kết quả (`artifacts/perf-scan/after-perf027b/`): `Trang_Chính` **`4.57s → 4.31s`**; `eachIFrameChild` (`0.71s`) biến mất khỏi top 12 CPU.

### PERF-028 — Chuyển `cssomMutationChanged` sang đánh dấu `styleDirty`/`layoutDirty` lazy thay vì `flushCSSOMStyles(true)` đồng bộ trên từng `insertRule`
- Trạng thái/severity: **fixed (local commit `26d6bf4a`)** · Important
- Vị trí: `internal/engine/computed_style.go`:`Session.cssomMutationChanged`.
- Kết quả (`artifacts/perf-scan/after-perf028/`):
  - `Trang_Chính`: **`4.31s → 3.76s`** (`stderr: ""`, RSS `488 MB`, tổng giảm **-73.4%** so với `14.11s`).
  - `Việt_Nam`: **`40.10s → 35.10s`** (`stderr: ""`, RSS `1,491 MB`, tổng giảm **-42.6% / -26.08s** so với `61.18s`).
  - Tổng `alloc_space`: **`8,585 MB → 7,706.87 MB`** (**-53.6%** so với `16,610 MB` lúc mới settle); cả `styleSheetOwners` (`2.19s`) lẫn `strings.(*Builder).WriteString` (`419 MB`) đều biến mất khỏi top profile.

### PERF-029 — Dùng `LayoutBoxInfo.FixedPosition` trong `clientRectFromNodeInfo`, tối ưu `:has()` 1-part và inline quét `class`
- Trạng thái/severity: **fixed (local commit `3b2bd8e2`)** · Important
- Vị trí: `internal/js/cssom_view.go`:`clientRectFromNodeInfo`; `internal/engine/iframe_layout.go`; `internal/css/selector.go`:`matchHasSelector`; `internal/dom/node.go`:`ClassList`.
- Kết quả (`artifacts/perf-scan/after-perf029/`): `Việt_Nam` **`35.10s → 31.65s` (-3.45s)**; `GetAttribute` (`2.04s`) biến mất khỏi top 12 CPU; `css.matchConditions` `5.73s → 4.33s`.

### PERF-030 — Kiểm tra scroll offset trước khi gọi `computedStyleProvider` trong `ancestorScrollOffset` và cache `ClassList` trực tiếp trên `dom.Node`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/js/cssom_view.go`:`ancestorScrollOffset`; `internal/dom/node.go`:`Node.classValid`/`classNames`, `ClassList`, `InvalidateClassCache`; `internal/js/custom_elements.go`.
- Kết quả (`artifacts/perf-scan/after-perf030/`):
  - `Trang_Chính`: **`3.76s → 3.53s`** (`stderr: ""`, RSS `443 MB`, tổng giảm **-75.0% / 4× nhanh hơn** so với `14.11s`).
  - `Việt_Nam`: **`31.65s → 28.35s`** (`stderr: ""`, RSS `1,506 MB`, tổng giảm **-53.7% / -32.83s** so với `61.18s`).
  - Tổng `alloc_space`: **`7,818 MB → 7,193.54 MB`** (**-56.7%**, đã cắt bỏ **9.42 GB** cấp phát so với `16,610 MB`); `ClassList` (`1.15s`) biến mất khỏi top 12 CPU, `computeStyle` giảm `9.00s → 6.74s` (`2,256 MB → 1,825 MB`).

### PERF-031 — Cache metrics trong `refreshLayoutForCSSOMRead`, bỏ double `RestyleAndReflow` trong `PumpJS`, và short-circuit `gridItemMaxContentW` cho container `blockifiesChildren`
- Trạng thái/severity: **fixed (local commit `11326458`)** · Important
- Vị trí: `internal/engine/cssom_view.go`:`refreshLayoutForCSSOMRead`; `internal/engine/engine.go`:`PumpJS`; `internal/layout/grid.go`:`gridItemMaxContentW`.
- Kết quả (`artifacts/perf-scan/after-perf031/`): `Trang_Chính` **`3.53s → 3.50s`**, `Việt_Nam` **`28.35s → 26.44s`** (`aeshashbody` giảm một nửa `1.98s → 1.00s`, `collectInline` `4.68s → 3.87s`).

### PERF-032 — Bỏ `measureAutoCols` cho các cột grid mà `sizeGridTracks` không đọc `content[i]` (như `minmax(0, 60rem)` và `0px`)
- Trạng thái/severity: **fixed (local commit `0bd4e6da`)** · Important
- Vị trí: `internal/layout/grid.go`:`trackNeedsContentSize`, `measureAutoCols`.
- Bằng chứng trước (`artifacts/perf-scan/after-perf031/vn.cpu`): `gridItemMaxContentW` chiếm **6.03s / 8.59s (70.2% toàn bộ layout)** do đo toàn cây bài `Việt_Nam` rồi `sizeGridTracks` bỏ qua `content[i]`.
- Kết quả (`artifacts/perf-scan/after-perf032/`):
  - `Trang_Chính`: **`3.50s → 3.38s`**, PNG giữ nguyên `598,805 B`, `stderr: ""`.
  - `Việt_Nam`: **`26.44s → 22.11s` (-4.33s)**, PNG giữ nguyên `787,794 B`, `stderr: ""`.
  - Tổng `alloc_space`: **`7,215 MB → 6,424.16 MB` (-791 MB; tổng giảm -61.3% / -10.19 GB so với `16,610 MB`)**; `collectInline` giảm **`1,426 MB → 918 MB`** và biến mất khỏi top 12 CPU.

### PERF-033/034 — Precompute `hasPart`, fast-path `inViewport`/`inContainerUnits`, template `DefaultStyle`, pre-size `ResolveViewport` map và deduplicate `validateStyle`
- Trạng thái/severity: **fixed (local commits `5234f301` + HEAD)** · Important
- Vị trí: `internal/style/matcher.go`, `internal/style/style.go`, `internal/engine/limits.go`.
- Kết quả (`artifacts/perf-scan/after-perf034/`): `Trang_Chính` **`3.24s`** (`stderr: ""`, RSS `456 MB`, **-77.5% / 4.4× nhanh hơn baseline `14.41s`**), `Việt_Nam` **`22.1–23.1s`** (`stderr: ""`, **-63% / 2.7× nhanh hơn `61.18s`**).

### PERF-035 — Incremental dirty-subtree style & pseudo-element resolution (`ResolveViewportIncremental`) + pointer fast-path trong `layoutStyleEqual`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/dom/node.go` (`StyleDirty`, `ChildStyleDirty`, `FullStyleDirty`, `MarkStyleDirty`, `MarkSiblingsAndSelfStyleDirty`, `ClearStyleDirty`); `internal/css/interactive.go`; `internal/style/matcher.go` (`hasHas`); `internal/style/style.go` (`ResolveViewportIncremental`); `internal/engine/{computed_style.go,cssom_view.go,engine.go,popover.go,style_diff.go}`; `internal/js/{popover_events.go,js.go}`.
- Cách sửa: đánh dấu bẩn theo subtree + sibling bị ảnh hưởng khi DOM/thuộc tính/form control thay đổi (fallback toàn cây khi đụng `html`/`head`/`body`/ShadowRoot/interactive state/`:has()`), chỉ recompute `computeStyle` + pseudo-element trên các nhánh bẩn, giữ nguyên pointer `*ComputedStyle` cho các nhánh sạch, và thêm `if a == b { return true }` trong `layoutStyleEqual`.
- Kết quả (`artifacts/perf-scan/after-perf035b/`):
  - **`Việt_Nam` wall**: **`23.14s → 16.91s`** (**-26.9%** thêm; tổng giảm **-72.4% / 3.62× nhanh hơn** so với `61.18s`), PNG giữ nguyên `787,794 B`, `stderr: ""`.
  - **`Việt_Nam` `alloc_space`**: **`6,424 MB → 5,151.61 MB`** (**-1.27 GB** thêm; tổng giảm **-69.0% / -11.46 GB** so với `16,610 MB`); `computeStyle` giảm gần 50% (`1,867 MB → 962 MB`, CPU `6.60s → 3.32s`), `layoutStyleEqual` (`168 MB`) biến mất.
  - **`Việt_Nam` RSS**: **`1,510 MB → 1,308 MB`** (**-1.10 GB / -45.7%** so với baseline `2,409 MB`).
  - Toàn bộ 11 gói test (`internal/dom`, `test/dom`, `internal/css`, `internal/style`, `test/style`, `internal/js`, `test/js`, `internal/engine`, `test/layout`, `test/wpt`, `internal/archtest`, `go vet`) đều PASS 100%.

### PERF-036 — Bỏ rebuild layout trong `refreshLayoutForCSSOMRead` khi cây DOM & layout style không đổi + pre-size `Arena.Objects` theo `objCapHint`
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/dom/node.go` (`TreeSeq`, `MarkTreeDirty`); `internal/js/element_interfaces.go`; `internal/layout/arena.go` (`BuildWithGeneratedImagesHint`); `internal/engine/{engine.go,generated_image_content.go,cssom_view.go}`.
- Kết quả (`artifacts/perf-scan/after-perf036/`):
  - **`Trang_Chính`**: **`3.12s`** (`stderr: ""`, RSS **`435 MB`**, **-78.3% / 4.6× nhanh hơn baseline `14.41s`**).
  - **`Việt_Nam`**: **`16.91s → 15.47s`** (`stderr: ""`, **-74.7% / 3.95× nhanh hơn `61.18s`**).
  - **Tổng `alloc_space`**: **`5,151 MB → 5,029.51 MB`** (**-69.7% / cắt bỏ 11.58 GB** so với `16,610 MB`); `BuildWithGeneratedImagesHint` giảm `1,055 MB → 955 MB`.

### PERF-037 — Thu gọn `style.DeferredLength` từ 112 B xuống 16 B (giảm 576 B / `ComputedStyle`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/style/style.go` (`deferredLengthExpr`, `DeferredLength`); `internal/layout/{table.go,block.go}`.
- Cách sửa: thay vì nhúng trực tiếp struct `css.Value` (96 B) × 6 trường `*Calc` trong mọi `ComputedStyle`, lưu con trỏ `*deferredLengthExpr` (8 B, `nil` khi không có `calc(%)`), giảm kích thước `ComputedStyle` từ `4,216 B → 3,640 B` (-13.7%).
- Kết quả (`artifacts/perf-scan/after-perf037/`):
  - **`Trang_Chính`**: **`2.92s`** (`< 3s`!), RSS **`442 MB`** (`< 600 MB`!), **`stderr: ""`** — **đạt toàn bộ mục tiêu M0** (**-79.7% / nhanh 4.9×** so với baseline `14.41s`).
  - **`Việt_Nam` `alloc_space`**: **`5,029 MB → 4,847.25 MB`** (lần đầu xuống dưới **5 GB**, tổng giảm **-70.8% / -11.76 GB** so với `16,610 MB`); `computeStyle` giảm `957 MB → 823 MB`, live heap `inuse_space` giảm **`394 MB → 354 MB`**, RSS **`1,328 MB`**, wall **`16.00s`**, `stderr: ""`.

### PERF-038 — BlitCopy cho nền opaque, ShiftY một lần copy, row-bucket cho rasterizeTile (commit `bd8c018d`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/frame/bitmap.go` (`Bitmap.BlitCopy`); `internal/surface/composer.go` (`Composer.Compose`/`ShiftY`); `internal/paint/list.go` (`LayerDL.buildRowIndex`/`ForEachTopLevelInRect`); `internal/raster/tile.go` (`rasterizeTile`).
- Kết quả (M1 Pro, 1440×900 DPR 2): `BenchmarkM3WarmScroll` **`1.696 → 1.19 ms/op`** (0 B/op, 0 allocs/op giữ nguyên); `BenchmarkScrollRealDoc_FixedStickyObserver` **`2.454 → 1.78 ms/frame`**; `BenchmarkScrollWarmOscillation` **`3.168 → 1.79 ms/frame`**. Throttle AX 150ms đi cùng patch series bị revert vì làm stale toạ độ accessibility (`TestWheelProjectsAccessibilityByFirstScrolledFrame`).

### PERF-039 — Vẽ lệnh viewport-fixed dạng compose overlay thay vì nằm trong page tile (commit `d1ddf4c2`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/paint/list.go` (`LayerDL.FixedOverlayEligible`/`IsFixedIndex`/`FixedScrollDev`/`OnlyFixedMoved`); `internal/raster/pool.go` (`Job.SkipFixed`, `Pool.SetTextAssets`); `internal/raster/scheduler.go` (`applyPendingUpdate` bỏ invalidate khi chỉ fixed di chuyển, `ComposeInto` vẽ overlay lên backing); `cmd/goosie/presentation.go` (`scrollFixedTab` nhánh tab inactive).
- Cách sửa: tile trang không raster lệnh fixed nữa; scheduler vẽ chúng thẳng lên backing ở toạ độ viewport suy từ `fixedScroll` của DL (không phụ thuộc offset frame hiện tại — tránh lag 1 frame). Điều kiện đủ điều kiện: không nằm trong group, không blend/filter/ring/mask, không `hasFixedBG`; thiếu text assets thì về hành vi cũ.
- Kết quả: `BenchmarkScrollWarmOscillation` **`15.4 tiles/frame, 1.16 evict/frame → 0, 0`**, **`1.79 → 1.57 ms/frame`**; `BenchmarkScrollRealDoc_FixedStickyObserver` **`16.6 → 5.6 tiles/frame`** (chỉ nội dung mới), **`1.78 → 1.70 ms/frame`**, `0 layout_builds` giữ nguyên. Test pixel regression `TestPerf_FixedHeaderOverlayStaysPinnedWithoutGhost`.

### PERF-040 — Fast-path scroll-container cho `ancestorScrollOffset` (commit `efab3193`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/js/cssom_view.go` (`ancestorScrollOffset` → `isScrollContainerNode`); `internal/js/computed_style.go` (`ScrollContainerFunc`); `internal/engine/computed_values.go` (`Session.staticScrollContainer` dùng `ComputedStyle.ScrollContainer()` sau refresh).
- Bằng chứng trước: mỗi IO entry × mỗi frame materialize full style map cho `<html>`/ancestor đã scroll chỉ để đọc `overflow`.
- Kết quả: `BenchmarkScrollWarmOscillation` allocs **`940 → 361/op`**, B/op **`436K → 264K`**, **`1.57 → 1.44 ms/frame`**; live RealDoc allocs **`912 → 317/op`**.

### PERF-041 — Tái sử dụng slab AX đã shift qua các frame cuộn (commit `9d842543`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/browser/ax_shift.go` (`AXShifter.Shift`/`shiftAXInPlace`); `internal/engine/accessibility_entry.go` (`AccessibilityGeneration`, tăng mỗi lần rebuild); `cmd/goosie/presentation.go` (`framePath.shiftedAX`).
- Cách sửa: cache slab đã shift theo generation của cây nguồn; khi chỉ offset đổi thì cộng delta toạ độ tại chỗ, không copy lại toàn cây. Trường hợp offset 0 vẫn trả cây nguồn nguyên vẹn (force copy khi bắt đầu shift để không mutate cache của engine).
- Kết quả: `BenchmarkScrollWarmOscillation` B/op **`264K → 92K`**; live RealDoc B/op **`445K → 265K`**; `TestWheelProjectsAccessibilityByFirstScrolledFrame` xanh.

### Hoàn cảnh cuối (2026-12-31, HEAD `9d842543` + docs này, M1 Pro)
- `BenchmarkM3WarmScroll`: **~1.19 ms/op, 0 B/op, 0 allocs/op** — đạt mục tiêu #2.
- `BenchmarkScrollWarmOscillation`: **1.42 ms/frame, 0 tiles/frame, 0 evict/frame** — đạt mục tiêu #3.
- `BenchmarkScrollRealDoc_FixedStickyObserver`: **1.50 ms/frame, 0 layout_builds**, style resolves 0 (test), deferred 0 (test tile-cache) — đạt mục tiêu #4.
- `BenchmarkLiveURLScroll` (Trang Chính, 300x): **~7.0 ms/frame**, `5.0 tiles/frame`, `16 layout_builds`/300 frames, ~34k allocs/op — dưới ngưỡng 8ms ở lần chạy dài nhưng JS của trang thật vẫn mutate DOM khi cuộn (incremental layout PERF-002 còn đó) và alloc/frame còn cao; ở 120x đo được 13.8ms vì JS chưa settle.
- Binary tươi load Trang Chính (1440×900 DPR 2, headless): **4.33s wall, 2.14s user CPU, RSS 459 MB**, PNG đầy đủ nội dung.
- CPU cuộn tương tác thật trên macOS (#1: <40%, 0 dropped vsync) **chưa đo trực tiếp** — binary không có chế độ tự cuộn; các bench trên là proxy.
- Hai test fail có sẵn từ trước các commit này (đã verify trên cây sạch `d1ddf4c2`): `TestTextareaLiveValuePaintsWithoutChangingDefaultText`, `TestScrollendFromIframeWindowReachesChildDocument`.

### PERF-042 — Snapshot rect chỉ cho target/root của observer khi deliver IO (commit `8c08380e`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/js/intersection.go` (`snapshotIntersectionRects`, dùng cả ở `deliverIntersections` và `intersectionTakeRecords`).
- Bằng chứng trước: engine ghi rect của mọi layout object vào `elementRects` khi có IO; mỗi Tick copy toàn bộ map (~50KB/frame ở fixture 140 section) chỉ để đọc vài target.
- Kết quả: `BenchmarkScrollWarmOscillation` B/op **`92K → 39K`**; live RealDoc **`265K → 211K`**; `BenchmarkLiveURLScroll` (300x) **`1.29MB → 1.07MB B/op`**, `7.03 → 6.86 ms/frame`.

### PERF-043 — Fetch dynamic classic script ngoài luồng Tick (commit `9fc927f7`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/js/dynamic_script.go` (`tickDynamicScripts` nay chỉ chạy kết quả đã sẵn sàng, `startDynamicScriptFetch` chạy goroutine, `HasPendingDynamicScripts` kể cả iframe con); `internal/engine/session_pump.go` (`PumpJS` coi fetch đang bay là activity để settle-driver không chụp sớm); `internal/js/runtime_state.go`.
- Cách sửa: giữ nguyên thứ tự hàng đợi, limit theo runtime và dispatch load/error tại thời điểm chạy; fetch (kể cả lỗi) về qua channel, Tick drain không chặn. Test hồi quy `TestTickDynamicScriptsDoesNotBlockOnFetch` (chặn fetch bằng channel, Tick phải trả ngay).
- Kết quả: `BenchmarkLiveURLScroll` (300x) **`6.86 → 4.82 ms/frame` (-30%)** (trang thật lazy-load module khi cuộn; trước đây mỗi script fetch đồng bộ trên UI thread). Warm không đổi.

### PERF-044 — Bỏ dispatch scroll/scrollend khi không listener + bỏ hẳn TranslateFixed khi overlay chạy (commits `ed7522f2`, `630baaca`)
- Trạng thái/severity: **fixed (local commit)** · Important
- Vị trí: `internal/js/scroll_snap.go` (`FlushScrollEvents` guard bằng `hasDispatchListeners`); `internal/dom/events.go` (`HasEventListeners`); `cmd/goosie/presentation.go` (`scrollFixedTab`).
- Bằng chứng trước: mỗi frame cuộn đều tạo goja event object + wrapped propagation path dù không listener nào của loại đó tồn tại; `TranslateFixed` cấp phát 2 map + copy glyph mỗi frame rồi `UpdateLayer` bỏ qua dirty khi overlay active.
- Kết quả: `BenchmarkScrollWarmOscillation` allocs **`361 → 80/op`**, B/op **`38K → 8.1K`**, **`1.41 → 1.29 ms/frame`**; `BenchmarkScrollRealDoc_FixedStickyObserver` allocs **`317 → 36/op`**; `BenchmarkLiveURLScroll` (300x) **`4.82 → 4.65–4.84 ms/frame`**
  (trang thật có listener nên guard ít tác dụng hơn, vẫn dispatch đầy đủ — đã verify bởi toàn bộ test js/engine về scroll, trừ fail có sẵn ở mục Hoàn cảnh cuối).
- Test hồi quy: `TestHasDispatchListenersSeesNodeAndWindowListeners`.

### Hoàn cảnh cuối 2 (2026-12-31, HEAD `630baaca`, M1 Pro)
- `BenchmarkM3WarmScroll`: **1.168 ms/op, 0 B/op, 0 allocs/op**.
- `BenchmarkScrollWarmOscillation`: **1.286 ms/frame, 0 tiles/frame, 0 evict/frame, 80 allocs/op, 8.1K B/op**.
- `BenchmarkScrollRealDoc_FixedStickyObserver`: **~1.38–1.43 ms/frame, 0 layout_builds, 36 allocs/op**.
- `BenchmarkLiveURLScroll` (300x): **~4.8 ms/frame**, `5.0 tiles/frame`, `17 layout_builds`/300 frames, ~35k allocs/op (JS của trang thật + 17 lần full layout khi mutate — incremental layout PERF-002 vẫn là việc lớn còn lại).
- `go vet -all ./...`, archtest, entrypoints, `-race` perf+gate, `cmd/goosie/...`, `test/js`, `internal/js|engine` đều xanh; `test/engine` còn đúng 2 fail có sẵn nêu ở Hoàn cảnh cuối.
- CPU cuộn tương tác thật trên macOS (#1) vẫn chưa đo trực tiếp được bằng binary (không có chế độ tự cuộn); live bench 4.8ms/frame là proxy trong tiến trình headless.
