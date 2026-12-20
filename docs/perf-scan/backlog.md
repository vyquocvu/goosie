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
