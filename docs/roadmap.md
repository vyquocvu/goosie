# Goosie — Roadmap theo tầng chuẩn

- Cập nhật: 2026-12-07
- Thẩm quyền trạng thái: [`standards/status.json`](standards/status.json) (đúc bởi `scripts/standards-gate.py`)
- Thẩm quyền chuẩn và cổng: [`standards/README.md`](standards/README.md)
- Checklist thực thi từng tầng: [`standards/checklists/`](standards/checklists/)

Roadmap này thay thế bản P0–P3 cũ. Thứ tự làm việc giờ do **tầng** quyết định: tầng dưới phải `closed` trước khi tầng trên được tuyên bố hoặc được đo. Việc mới không được nhảy qua tầng chưa đóng; nếu làm, kết quả chỉ là `provisional` và không mở khoá gì.

## 1. Hiện trạng

| Tầng | Trạng thái | Ghi chú |
| --- | --- | --- |
| T0 Nền tảng kỹ thuật | `closed` | 5/5 gate pass trên commit `15201764`, 2026-11-28 18:44 (292s). Fuzz bắt một panic CSS đã sửa. |
| T1 Tiếp nhận tài liệu | `regressed` | WPT đầy đủ 74.9% (575/768), dưới floor 85%. Triage: [`standards/triage/T1.md`](standards/triage/T1.md). |
| T2 Cascade / layout | `closed` | Đóng 2026-12-07 trên code commit `faa79a3e`: WPT CSS **85.29%** (3675/4309), parity 131/131 fixture, trung bình 96.84%, 2 known gap. Report: [`standards/reports/T2/20261207T030325Z.json`](standards/reports/T2/20261207T030325Z.json). |
| T3 Scripting | `closed` | Đóng 2026-12-07 trên code commit `13f28493`: WPT scripting **98.1%** (359/366), `T3-G1`/`T3-G2` (pilot 8/8)/`T3-G4` xanh. Report: [`standards/reports/T3/20261207T032737Z.json`](standards/reports/T3/20261207T032737Z.json). Triage: [`standards/triage/T3.md`](standards/triage/T3.md). |
| T4 Điều hướng / mạng | `closed` | Đóng 2026-12-07 trên code commit `13f28493`: `T4-G1` (258 test PASS, 0 SKIP) và `T4-G2` (91 journey/E2E PASS) xanh lặp 2 lần liên tiếp, không flake. Report: [`standards/reports/T4/20261207T033154Z.json`](standards/reports/T4/20261207T033154Z.json). |
| T5 Paint / render | `closed` | Đóng 2026-12-07 trên code commit `13f28493`: parity **131/131** fixture, trung bình **96.84%**, **2** known gap (3 band), Chromium 131.0.6778.33 / Playwright 1.49.1 trên darwin/arm64. Report: [`standards/reports/T5/20261207T033438Z.json`](standards/reports/T5/20261207T033438Z.json). |
| T6 Tương tác / AX | `closed` | Đóng 2026-12-07 trên code commit `13f28493`: `T6-G1` 287 test PASS, đủ 7 fixture interaction parity (`01`–`07`) khớp reference Chromium 153.0.8010.12, AX role/name/value/href xanh, 5 journey form/find/tab PASS lặp 2 lần. Report: [`standards/reports/T6/20261207T033703Z.json`](standards/reports/T6/20261207T033703Z.json). |
| T7 Input không tin cậy | `closed` | Đóng 2026-12-07 trên code commit `00d1d966`: 5/5 gate passed, `skipped_external: []`, fuzz soak 300s × 4 entry point không panic. Lần soak đầu bắt lỗi depth khi foster phần tử định dạng sau `<tr>` lạc, đã sửa tại `00d1d966`. Report: [`standards/reports/T7/20261207T034630Z.json`](standards/reports/T7/20261207T034630Z.json). |
| T8 Phát hành | `unmeasured` | Chưa có ký CUA native; không thể đóng khi T0–T7 chưa đóng. |

T0 đã đóng trước đó; T2 đóng ngày 2026-12-07 theo `status.json`. Mọi con số dưới đây là bằng chứng nội bộ, không phải chứng nhận chuẩn.

Số liệu đếm trực tiếp từ repo ngày 2026-11-28:

- QA catalog [`qa-test-catalog.md`](qa-test-catalog.md): 339 case — 326 PASS, 5 BLOCKED (nửa CUA native), 7 DEFERRED, 1 NOT RUN (BR-180).
- Defect registry [`qa-open-defects.json`](qa-open-defects.json): 65 mở — P0: 0; P1: 4; P2: 46; P3: 15.
- Parity corpus: 131 fixture HTML trong `testdata/render`, floor 127.

## 2. Bốn P1 mở cần biết trước khi lên tầng

| ID | Ảnh hưởng tầng | Tóm tắt |
| --- | --- | --- |
| `GOOSIE-LIVE-001` | T5, T8 | Trên 9 trang thật, Goosie layout gần như rỗng nhưng vẫn exit 0 với stderr trống. |
| `GOOSIE-CIPARITY-001` | T2, T5 | Parity chạy trên CI Ubuntu fail 14/80 fixture; máy macOS 81/81. Kết quả chưa kiểm soát host/font. |
| `GOOSIE-SCROLLRANGE-001` | T2 | Dưới fold, layout dài và đông hơn Chromium nhiều lần. |
| `GOOSIE-LICENSE-001` | T8 | Xác nhận 2026-11-28: licence provenance đã phủ đủ 5 target và fail-closed. Phần còn mở — chưa chạy binary non-darwin, không có CI — thuộc phát hành, không thuộc cổng T0. |

## 3. Thứ tự làm việc

Mỗi bước là một điều kiện vào tầng kế tiếp. Không làm bước sau khi bước trước chưa xong.

### Bước 0 — Đóng T0 ✅ (2026-11-28)

- Commit toàn bộ code đang chờ, để cây code sạch. Thay đổi trong `docs/standards/` không tính là code.
- Đã commit code sạch, chạy `run T0`, và sửa hai test chờ đúng điều kiện (`TestQueueFullIsRefusedNotBlocked`, `TestLateTileNeverBlocksPresent`).
- `GOOSIE-LICENSE-001` được xác nhận là **không thuộc cổng T0**: licence provenance đã phủ đủ 5 target; phần còn mở là chưa chạy binary non-darwin và không có CI, thuộc T8.
- Report: `docs/standards/reports/T0/20261128T184424Z.json`. Điều kiện đóng: `docs/standards/checklists/T0.md`.

### Bước 1 — Đóng T1

- Allowlist đã có đủ 5 directory. Đo đầy đủ ngày 2026-11-28: **74.9%**, chưa đạt 85%; T1 vẫn mở.
- Đã sửa: class matching, `insertAdjacentText`, `queueMicrotask`, attribute presence, `moveBefore` validation. Scoped WPT xác nhận từng nhóm.
- Còn lại: `scrollend`/`scrolling` (24 file), `moveBefore` state (16), realm (9), DOM lẻ. Chi tiết và thứ tự ở [`standards/triage/T1.md`](standards/triage/T1.md).
- Trước khi đóng: chạy lại **T0** trên engine commit mới, rồi `run T1`.

Điều kiện đóng: `docs/standards/checklists/T1.md`.

### Bước 2 — Đóng T2 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T2` exit 0, `T2: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `faa79a3e`; report [`standards/reports/T2/20261207T030325Z.json`](standards/reports/T2/20261207T030325Z.json).
- Tuyên bố được phép: Cascade và layout đúng trên 9 fixture hình học (sai lệch ≤ 1px so Chromium) và đạt **85.29%** WPT CSS trong allowlist tại commit `11ae8c1…`; render corpus đạt fence 30/channel + 90% pixel trên 131 fixture (trung bình **96.84%**, **2** known gap), Chromium 131.0.6778.33 / Playwright 1.49.1.
- Không nới dung sai 1px, không thêm fixture vào known gap để qua cổng. `GOOSIE-SCROLLRANGE-001` vẫn là defect mở theo dõi, không thuộc cổng T2-G1..G4.

Điều kiện đóng: `docs/standards/checklists/T2.md`.

### Bước 3 — Đóng T3 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T3` exit 0, `T3: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `13f28493`; report [`standards/reports/T3/20261207T032737Z.json`](standards/reports/T3/20261207T032737Z.json).
- Tuyên bố được phép: Scripts chạy trên goja qua binding DOM của Goosie không lỗi trên fixture đã công bố; WPT scripting subset đạt **98.1%** (359/366) tại WPT commit `11ae8c1…`, goja `v0.0.0-20260926152631-39ec2650adc9` là runtime được dùng. Không tuyên bố tuân thủ ECMAScript, chạy mọi thư viện JS hay hỗ trợ Web Workers.
- Đã sửa: `getElementsByName` indexed access, inline `border-width`/`border-style`/`border-color` giữ một declaration (không expand 4 longhand, không nhân bản `attributeChanged` reaction), `-webkit-filter` alias sang `filter`, và đối tượng `HTMLSubmitButtonBehavior` tối thiểu với validate trong `attachInternals`.
- Còn lại ghi taxonomy ở [`standards/triage/T3.md`](standards/triage/T3.md): activation của submit behavior (click/implicit submission/`:default`/override), AX role/focus mặc định, `window.open` host proxy chưa có `document`, `WeakRef` thuộc ES semantics của goja, timeout GC của file held-strongly, và mã hoá multipart ISO-2022-JP. Lỗi ES semantics thuộc goja được ghi taxonomy riêng, không tính là lỗi binding.

Điều kiện đóng: `docs/standards/checklists/T3.md`.

### Bước 4 — Đóng T4 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T4` exit 0, `T4: closed`, 2/2 gate passed, `skipped_external: []`. Code commit `13f28493`; report [`standards/reports/T4/20261207T033154Z.json`](standards/reports/T4/20261207T033154Z.json).
- Tuyên bố được phép: Điều hướng, lịch sử, cookie và phiên hoạt động đúng trên **91** journey headless và bộ test mạng đối kháng (258 test ở `T4-G1`) tại commit code `13f28493`. Không tuyên bố duyệt web ổn định mọi trang, HTTP đầy đủ hay cache đúng.
- `T4-G1` và `T4-G2` chạy lặp 2 lần liên tiếp cùng xanh, 0 flake, 0 `--- SKIP` mới; `go vet -all ./...` và `go test -count=1 ./internal/archtest/` xanh. Live-URL sweep không được dùng làm bằng chứng đóng tầng.

Điều kiện đóng: `docs/standards/checklists/T4.md`.

### Bước 5 — Đóng T5 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T5` exit 0 (không `--skip-external`), `T5: closed`, 3/3 gate passed, `skipped_external: []`. Code commit `13f28493`; report [`standards/reports/T5/20261207T033438Z.json`](standards/reports/T5/20261207T033438Z.json).
- Tuyên bố được phép: Render đạt fence đã công bố (30/channel, ≥ 90% pixel) trên **131** fixture, trung bình **96.84%**, **2** known gap, với Chromium **131.0.6778.33** ghim / Playwright 1.49.1; goldens và tính xác định xanh. `make parity` chạy xác minh trước gate và trong gate cho cùng kết quả 131/131, không fixture mới vào known gap, không hạ ngưỡng.
- Phạm vi host: kết quả đo trên darwin/arm64 (macOS 27.2.0, go1.26.11). `GOOSIE-CIPARITY-001` vẫn là defect mở cho CI/đa nền tảng; không tuyên bố parity đa nền tảng.

Điều kiện đóng: `docs/standards/checklists/T5.md`.

### Bước 6 — Đóng T6 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T6` exit 0, `T6: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `13f28493`; report [`standards/reports/T6/20261207T033703Z.json`](standards/reports/T6/20261207T033703Z.json).
- Tuyên bố được phép: Thứ tự event, trạng thái form và accessibility tree khớp reference Chromium 153 trên **7** fixture tương tác và các journey form/find/tab tại commit code `13f28493`. Không tuyên bố "accessible", đạt WCAG, hay hoạt động như Chrome trên mọi bàn phím; không suy native CUA từ headless.
- `reference-meta.json` khớp pin `testdata/oracle-pins.json` (Playwright 1.63.0 / Chromium 153.0.8010.12), reference không sửa tay; mỗi fixture so cả thứ tự event lẫn trạng thái cuối. Journey `T6-G4` chạy lặp 2 lần cùng xanh.

Điều kiện đóng: `docs/standards/checklists/T6.md`.

### Bước 7 — Đóng T7 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T7` exit 0 (không `--skip-external`), `T7: closed`, 5/5 gate passed, `skipped_external: []`, `dirty: false`. Code commit `00d1d966`; report [`standards/reports/T7/20261207T034630Z.json`](standards/reports/T7/20261207T034630Z.json). `python3 scripts/standards-gate.py check` exit 0; `go vet -all ./...` và `go test -count=1 ./internal/archtest/` xanh.
- Tuyên bố được phép: Input vượt cap bị từ chối trước cấp phát; redirect, địa chỉ private, cookie, tên tệp tải xuống và decode ảnh nằm trong policy đã đo; fuzz 4 entry point × 300s không panic tại commit `00d1d966`. Không tuyên bố "an toàn", "chống được mọi tấn công", "CSP đầy đủ" hay "sandbox".
- Fuzz soak lần đầu (report `20261207T033816Z`, `T7: regressed`) bắt lỗi oracle ở `FuzzParseDocument`: `<tr>` lạc rồi 20 thẻ `<A>` bị từ chối depth 24 dù cây loose chỉ sâu 4, vì `allowNode` tính depth theo `len(openStack)` và phần tử foster đầu tiên bị push vào stack mà không vào cây khi không có `<table>` mở. Đã sửa tại `00d1d966` (đếm depth theo chuỗi parent thật; foster khi không có table dùng phần tử table-section mặc định ngoài cùng làm surrogate), thêm regression test `TestStrayTableRowFormattingElementsStayInTreeWithinDepthLimit` và corpus `test/dom/testdata/fuzz/FuzzParseDocument/f9ebaf9e38216a73`; không nới cap, không giảm `-fuzztime`. Chạy lại đủ 300s × 4 target: `FuzzParseDocument` 9.623.660 execs, `FuzzParseStylesheet` 37.172.034, `FuzzResolveCascade` 3.016.631, `FuzzInteractionSequence` 1.855.166 — không panic, không treo.
- Defect: `docs/qa-open-defects.json` không có P0 mở. Các P1 mở liên quan mạng/input/script-image (`GOOSIE-HISTORY-001`, `GOOSIE-IMAGE-001`, `GOOSIE-CSSOMTASK-001`, `GOOSIE-IOEXPORT-001`, `GOOSIE-LAZYIMG-001`, `GOOSIE-PUMP-001`, `GOOSIE-IMGLOAD-001`, `GOOSIE-FETCH-ABORT-001`) được đánh giá là không nằm trong phạm vi cổng `T7-G1`–`T7-G5` (đầy đủ chức năng của image/fetch/observers và hồ sơ history, không phải admission, address guard, redirect, cookie, download path, decode probe hay CSP/iframe), được ghi trong commit đóng T7.

Điều kiện đóng: `docs/standards/checklists/T7.md`.

### Bước 8 — Đóng T8 (phát hành)

- Release gate tươi, QA traceability, E2E, gate counters.
- Ký native macOS CUA bằng file trong `docs/standards/evidence/` trên đúng commit code. Nếu không có display thì T8 dừng ở `unmeasured`/`provisional`; không waiver.
- Nightly pacing trên host tĩnh.
- Mọi tầng T0–T7 phải cùng `commit` code.

Điều kiện đóng: `docs/standards/checklists/T8.md`.

## 4. Backlog ngoài cổng (không chặn tầng, nhưng không được quên)

Các defect P2/P3 mở (61 mục) không nằm trong cổng nào của thang. Chúng chỉ được đưa vào tầng khi:

- defect đó nằm trong phạm vi claim của một tầng cụ thể, và
- nó được đưa vào checklist của tầng đó bằng PR chính sách.

Khi một defect được sửa, cập nhật `qa-open-defects.json` và `qa-test-catalog.md` trong cùng commit.

## 5. Quy tắc giữ roadmap sống

- Chỉ thay đổi trạng thái tầng qua `scripts/standards-gate.py`. Không sửa tay `status.json`.
- Khi một tầng bị `regressed` hoặc `stale`, roadmap này không được viết lại để che. Ghi lý do vào `standards/status.json` qua `invalidate` và mở lại bước tương ứng.
- Mỗi lần đóng tầng, cập nhật bảng ở mục 1 cùng commit báo cáo.
- Không thêm mục "tính năng mới" vào roadmap nếu nó không thuộc claim của một tầng. Muốn thêm thì trước hết phải thêm claim, gate và non-goal vào `tiers.v1.json`, qua policy PR.

## 6. Ánh xạ từ roadmap cũ

Roadmap P0–P3 cũ đã bị xóa. Nội dung của nó được giữ lại dưới dạng yêu cầu của các tầng:

| Roadmap cũ | Tầng mới | Ghi chú |
| --- | --- | --- |
| P0 — Mở trang, điều hướng, tab | T4, T6 | Journey Back/Forward, Stop, Reload, tab được giữ trong `cmd/goosie` và checklist T4. |
| P1 — Bookmark, downloads, phiên, quyền riêng tư | T4 | Suite `test/bookmarks`, `test/download`, `test/session`, `test/history`. |
| P2 — Biểu mẫu, Find, zoom, IME | T6 | Gate form/focus/IME và journey form. |
| P3 — Tiện ích sản phẩm | T8 | Chỉ đưa vào sau khi T0–T7 đóng; hiện không có gate riêng. |
| Gate hiệu năng cũ (`v2-gate-check.sh`) | T8-G6 | Chỉ đo, không assert thời gian trong CI. |
