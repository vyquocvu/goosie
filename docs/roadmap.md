# Goosie — Roadmap theo tầng chuẩn

- Cập nhật: 2026-12-07
- Thẩm quyền trạng thái: [`standards/status.json`](standards/status.json) (đúc bởi `scripts/standards-gate.py`)
- Thẩm quyền chuẩn và cổng: [`standards/README.md`](standards/README.md)
- Checklist thực thi từng tầng: [`standards/checklists/`](standards/checklists/)

Roadmap này thay thế bản P0–P3 cũ. Thứ tự làm việc giờ do **tầng** quyết định: tầng dưới phải `closed` trước khi tầng trên được tuyên bố hoặc được đo. Việc mới không được nhảy qua tầng chưa đóng; nếu làm, kết quả chỉ là `provisional` và không mở khoá gì.

## 1. Hiện trạng

| Tầng | Trạng thái | Ghi chú |
| --- | --- | --- |
| T0 Nền tảng kỹ thuật | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32` cùng T1–T7: 5/5 gate passed, `skipped_external: []` (lần đóng trước trên `5c343557` ngày 2026-12-07 cũng bắt được panic `CanonicalComputedColor` đã sửa tại `b3b27d84`). Report: [`standards/reports/T0/20261209T174205Z.json`](standards/reports/T0/20261209T174205Z.json). |
| T1 Tiếp nhận tài liệu | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: WPT document **87.6%** (673/768 runnable), trên floor 85%. Triage: [`standards/triage/T1.md`](standards/triage/T1.md). Report: [`standards/reports/T1/20261209T174801Z.json`](standards/reports/T1/20261209T174801Z.json). |
| T2 Cascade / layout | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: WPT CSS **85.9%** (3701/4309 runnable), parity 135/135 fixture, trung bình 96.80%, 1 known gap (2 band). Report: [`standards/reports/T2/20261209T174957Z.json`](standards/reports/T2/20261209T174957Z.json). |
| T3 Scripting | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: WPT scripting **98.1%** (359/366), `T3-G1`/`T3-G2`/`T3-G4` xanh. Report: [`standards/reports/T3/20261209T175515Z.json`](standards/reports/T3/20261209T175515Z.json). Triage: [`standards/triage/T3.md`](standards/triage/T3.md). |
| T4 Điều hướng / mạng | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: 2/2 gate passed (`T4-G1` suite mạng/history/tab/session/download, `T4-G2` journey/E2E). Report: [`standards/reports/T4/20261209T175650Z.json`](standards/reports/T4/20261209T175650Z.json). |
| T5 Paint / render | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: parity **135/135** fixture, trung bình **96.80%**, **1** known gap (2 band), Chromium 131.0.6778.33 / Playwright 1.49.1 trên darwin/arm64. Report: [`standards/reports/T5/20261209T175707Z.json`](standards/reports/T5/20261209T175707Z.json). |
| T6 Tương tác / AX | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: 4/4 gate passed, interaction parity khớp reference Chromium 153.0.8010.12, AX role/name/value/href xanh, journey form/find/tab xanh. Report: [`standards/reports/T6/20261209T175859Z.json`](standards/reports/T6/20261209T175859Z.json). |
| T7 Input không tin cậy | `closed` | Đóng lại 2026-12-09 trên code commit `b817bd32`: 5/5 gate passed, `skipped_external: []`, fuzz soak 300s × 4 entry point không panic (1211s). Report: [`standards/reports/T7/20261209T175915Z.json`](standards/reports/T7/20261209T175915Z.json). |
| T8 Phát hành | `unmeasured` | T0–T7 đã `closed` trên cùng `b817bd32` và `plan T8 --strict-commits` exit 0 (kiểm chứng lại 2026-12-09); còn thiếu ký CUA native `T8-G5` của người thật trên commit đó. Không đóng T8 khi chưa có chữ ký đó. |

T0–T7 đóng lại lần nữa ngày 2026-12-11 trên cùng code commit `72480f999ade` theo `status.json` (các lần đóng trước: `b817bd32` ngày 2026-12-09, `5c343557` ngày 2026-12-07): T1 WPT document **89.45%** (687/831), T2 WPT CSS **86.35%** (3721/4635), T3 scripting **98.09%** (359/368), T5 parity **148/148** fixture trung bình **97.08%**, T7 fuzz soak 300s × 4 sạch (1215s); T8 vẫn `unmeasured` vì thiếu chữ ký CUA native của người thật. Các dòng bảng phía trên giữ số đo của lần đóng `b817bd32`; `status.json` là thẩm quyền. Mọi con số là bằng chứng nội bộ, không phải chứng nhận chuẩn.

Số liệu đếm trực tiếp từ repo, cập nhật 2026-12-09 (catalog đếm ngày 2026-11-28, registry đếm lại 2026-12-09 sau khi đóng `GOOSIE-QUIRKSLAYOUT-001`, `GOOSIE-SCRIPTCSS-001`, `GOOSIE-CSSIMPORTRULE-001`, `GOOSIE-STYLETEXTRULES-001`, `GOOSIE-LINKSHEET-001`, `GOOSIE-WIKIHEADER-001`, `GOOSIE-LIVE-005`, `GOOSIE-LIVE-007`, `GOOSIE-SCROLLRANGE-001`):

- QA catalog [`qa-test-catalog.md`](qa-test-catalog.md): 339 case — 326 PASS, 5 BLOCKED (nửa CUA native), 7 DEFERRED, 1 NOT RUN (BR-180).
- Defect registry [`qa-open-defects.json`](qa-open-defects.json): 56 mở — P0: 0; P1: 3; P2: 41; P3: 12.
- Parity corpus: 131 fixture HTML trong `testdata/render`, floor 127.

## 2. Ba P1 mở cần biết trước khi lên tầng

| ID | Ảnh hưởng tầng | Tóm tắt |
| --- | --- | --- |
| `GOOSIE-LIVE-001` | T5, T8 | Trên 9 trang thật, Goosie layout gần như rỗng nhưng vẫn exit 0 với stderr trống. |
| `GOOSIE-CIPARITY-001` | T2, T5 | Parity chạy trên CI Ubuntu fail 14/80 fixture; máy macOS 81/81. Kết quả chưa kiểm soát host/font. |
| `GOOSIE-LICENSE-001` | T8 | Xác nhận 2026-11-28: licence provenance đã phủ đủ 5 target và fail-closed. Phần còn mở — chưa chạy binary non-darwin, không có CI — thuộc phát hành, không thuộc cổng T0. |

`GOOSIE-SCROLLRANGE-001` đã đóng 2026-12-09: cơ chế gốc (cộng offset flex item hai lần khi đo inline content lồng nhau) đã sửa từ `7f7776f6`, nay có test chốt đỏ-xanh và số đo live mới (ink tại y=921 còn 1.56× Chromium); phần extent còn thiếu thuộc `GOOSIE-SCROLLCEILING-001`.

## 3. Thứ tự làm việc

Mỗi bước là một điều kiện vào tầng kế tiếp. Không làm bước sau khi bước trước chưa xong.

### Bước 0 — Đóng T0 ✅ (2026-11-28)

- Commit toàn bộ code đang chờ, để cây code sạch. Thay đổi trong `docs/standards/` không tính là code.
- Đã commit code sạch, chạy `run T0`, và sửa hai test chờ đúng điều kiện (`TestQueueFullIsRefusedNotBlocked`, `TestLateTileNeverBlocksPresent`).
- `GOOSIE-LICENSE-001` được xác nhận là **không thuộc cổng T0**: licence provenance đã phủ đủ 5 target; phần còn mở là chưa chạy binary non-darwin và không có CI, thuộc T8.
- Report: `docs/standards/reports/T0/20261128T184424Z.json`. Điều kiện đóng: `docs/standards/checklists/T0.md`.

### Bước 1 — Đóng T1 ✅ (2026-12-07)

- Đã đóng bằng gate: `python3 scripts/standards-gate.py run T1` exit 0, `T1: closed`, 3/3 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T1/20261207T045107Z.json`](standards/reports/T1/20261207T045107Z.json).
- Tuyên bố được phép: Tiếp nhận tài liệu đạt WPT document subset **85.8%** (659/768) tại WPT commit `11ae8c1…`, trên floor 85%. Dòng `regressed` 74.9% cũ trong roadmap là số đo 2026-11-28 đã lỗi thời, không còn khớp `status.json`.
- Còn lại ngoài cổng: `scrollend`/`scrolling`, `moveBefore` state, realm, DOM lẻ. Chi tiết và thứ tự ở [`standards/triage/T1.md`](standards/triage/T1.md).

Điều kiện đóng: `docs/standards/checklists/T1.md`.

### Bước 2 — Đóng T2 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T2` exit 0, `T2: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T2/20261207T045809Z.json`](standards/reports/T2/20261207T045809Z.json). Lần chạy đầu trên commit này trúng Go test cache cho WPT; đã xoá test cache và chạy lại tươi (3674/4309) trước khi chốt report này.
- Tuyên bố được phép: Cascade và layout đúng trên 9 fixture hình học (sai lệch ≤ 1px so Chromium) và đạt **85.26%** WPT CSS trong allowlist tại commit `11ae8c1…`; render corpus đạt fence 30/channel + 90% pixel trên 131 fixture (trung bình **96.84%**, **2** known gap), Chromium 131.0.6778.33 / Playwright 1.49.1.
- Không nới dung sai 1px, không thêm fixture vào known gap để qua cổng. `GOOSIE-SCROLLRANGE-001` vẫn là defect mở theo dõi, không thuộc cổng T2-G1..G4.

Điều kiện đóng: `docs/standards/checklists/T2.md`.

### Bước 3 — Đóng T3 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T3` exit 0, `T3: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T3/20261207T045405Z.json`](standards/reports/T3/20261207T045405Z.json).
- Tuyên bố được phép: Scripts chạy trên goja qua binding DOM của Goosie không lỗi trên fixture đã công bố; WPT scripting subset đạt **98.1%** (359/366) tại WPT commit `11ae8c1…`, goja `v0.0.0-20260926152631-39ec2650adc9` là runtime được dùng. Không tuyên bố tuân thủ ECMAScript, chạy mọi thư viện JS hay hỗ trợ Web Workers.
- Các sửa chữa binding trước đó (`getElementsByName` indexed access, inline `border-width`/`border-style`/`border-color` giữ một declaration, `-webkit-filter` alias sang `filter`, đối tượng `HTMLSubmitButtonBehavior` tối thiểu) vẫn nằm trong cây tại `5c343557` và được gate này xác nhận lại.
- Còn lại ghi taxonomy ở [`standards/triage/T3.md`](standards/triage/T3.md): activation của submit behavior (click/implicit submission/`:default`/override), AX role/focus mặc định, `window.open` host proxy chưa có `document`, `WeakRef` thuộc ES semantics của goja, timeout GC của file held-strongly, và mã hoá multipart ISO-2022-JP. Lỗi ES semantics thuộc goja được ghi taxonomy riêng, không tính là lỗi binding.

Điều kiện đóng: `docs/standards/checklists/T3.md`.

### Bước 4 — Đóng T4 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T4` exit 0, `T4: closed`, 2/2 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T4/20261207T045526Z.json`](standards/reports/T4/20261207T045526Z.json).
- Tuyên bố được phép: Điều hướng, lịch sử, cookie và phiên hoạt động đúng trên journey headless và bộ test mạng đối kháng của `T4-G1`/`T4-G2` tại commit code `5c343557`. Không tuyên bố duyệt web ổn định mọi trang, HTTP đầy đủ hay cache đúng.
- `go vet -all ./...` và `go test -count=1 ./internal/archtest/` xanh trong `T0-G1` trên cùng commit. Live-URL sweep không được dùng làm bằng chứng đóng tầng.

Điều kiện đóng: `docs/standards/checklists/T4.md`.

### Bước 5 — Đóng T5 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T5` exit 0 (không `--skip-external`), `T5: closed`, 3/3 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T5/20261207T045539Z.json`](standards/reports/T5/20261207T045539Z.json).
- Tuyên bố được phép: Render đạt fence đã công bố (30/channel, ≥ 90% pixel) trên **131** fixture, trung bình **96.84%**, **2** known gap, với Chromium **131.0.6778.33** ghim / Playwright 1.49.1; goldens và tính xác định xanh. `make parity` chạy xác minh trước gate và trong gate cho cùng kết quả 131/131, không fixture mới vào known gap, không hạ ngưỡng.
- Phạm vi host: kết quả đo trên darwin/arm64 (macOS 27.2.0, go1.26.11). `GOOSIE-CIPARITY-001` vẫn là defect mở cho CI/đa nền tảng; không tuyên bố parity đa nền tảng.

Điều kiện đóng: `docs/standards/checklists/T5.md`.

### Bước 6 — Đóng T6 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T6` exit 0, `T6: closed`, 4/4 gate passed, `skipped_external: []`. Code commit `5c343557`; report [`standards/reports/T6/20261207T045721Z.json`](standards/reports/T6/20261207T045721Z.json).
- Tuyên bố được phép: Thứ tự event, trạng thái form và accessibility tree khớp reference Chromium 153 trên các fixture tương tác và journey form/find/tab tại commit code `5c343557`. Không tuyên bố "accessible", đạt WCAG, hay hoạt động như Chrome trên mọi bàn phím; không suy native CUA từ headless.
- `reference-meta.json` khớp pin `testdata/oracle-pins.json` (Playwright 1.63.0 / Chromium 153.0.8010.12), reference không sửa tay; mỗi fixture so cả thứ tự event lẫn trạng thái cuối.

Điều kiện đóng: `docs/standards/checklists/T6.md`.

### Bước 7 — Đóng T7 ✅ (2026-12-07)

- Đã đóng lại bằng gate: `python3 scripts/standards-gate.py run T7` exit 0 (không `--skip-external`), `T7: closed`, 5/5 gate passed, `skipped_external: []`, `dirty: false`. Code commit `5c343557`; report [`standards/reports/T7/20261207T050352Z.json`](standards/reports/T7/20261207T050352Z.json). `python3 scripts/standards-gate.py check` exit 0; `go vet -all ./...` và `go test -count=1 ./internal/archtest/` xanh trong `T0-G1`.
- Tuyên bố được phép: Input vượt cap bị từ chối trước cấp phát; redirect, địa chỉ private, cookie, tên tệp tải xuống và decode ảnh nằm trong policy đã đo; fuzz 4 entry point × 300s không panic tại commit `5c343557`. Không tuyên bố "an toàn", "chống được mọi tấn công", "CSP đầy đủ" hay "sandbox".
- Fuzz soak trên `b3b27d84` (report `20261207T043454Z`, `T7: regressed`) bắt lỗi oracle depth ở `FuzzParseDocument`: 19 thẻ `<A>`, `<A0>`, `<A>`, `<p>0` — text chèn vào `<p>` ở depth transient 25 nên bị từ chối đúng theo cap tại thời điểm chèn, rồi `</A>` theo adoption agency chuyển `<p>` lên depth 21 và clone thẻ `<a>` vào trong nó (cây cuối sâu 24, trong tight limit). Đã sửa oracle tại `5c343557`: depth refusal khi cây loose vẫn trong mọi tight bound được phân loại `refusalDropped` transient giống node-limit trên clone AAA (vẫn bị cap 6.25% trong `TestParsePathCoverage`), thêm regression test `TestAdoptionAgencyShallowingAfterTextInsertionExceedsTightDepthTransiently` và corpus `test/dom/testdata/fuzz/FuzzParseDocument/b726b92d4a52ee8b`; parser giữ nguyên enforce theo chuỗi parent tại thời điểm chèn, không nới cap, không giảm `-fuzztime`. Chạy lại đủ 300s × 4 target trên `5c343557`: `FuzzParseDocument` 10.640.802 execs, `FuzzParseStylesheet` 37.799.832, `FuzzResolveCascade` 3.124.689, `FuzzInteractionSequence` 1.862.297 — không panic, không treo.
- Defect: `docs/qa-open-defects.json` không có P0 mở (P1: 4 — `GOOSIE-LIVE-001`, `GOOSIE-CIPARITY-001`, `GOOSIE-LICENSE-001`, `GOOSIE-SCROLLRANGE-001` — đều thuộc phạm vi đã ghi ở mục 2, không nằm trong cổng `T7-G1`–`T7-G5`).

Điều kiện đóng: `docs/standards/checklists/T7.md`.

### Bước 8 — Đóng T8 (phát hành)

- Điều kiện vào đã đủ trên code commit `5c343557` (2026-12-07): T0–T7 đều `closed` trên cùng commit, `python3 scripts/standards-gate.py check` exit 0, `python3 scripts/standards-gate.py plan T8 --strict-commits` exit 0, `docs/qa-open-defects.json` không có P0 mở.
- 5 gate tự động đã được chạy xác minh trực tiếp trên `5c343557` ngày 2026-12-07 (không qua `run T8`, để T8 không bị đánh dấu `regressed` vì thiếu gate manual):
  - `T8-G1` PASS: `scripts/release-gate.sh -out artifacts/standards/T8/release-gate` exit 0, `status=pass`, `failed=0`, `no_verdict=0` (4 lệnh: full suite, vet, archtest, gate suite).
  - `T8-G2` PASS: `go test -count=1 ./test/qc/` ok.
  - `T8-G3` PASS: `go test -count=1 -run '^TestE2E|^TestJourney' ./cmd/goosie` ok 2 lần liên tiếp, 0 flake.
  - `T8-G4` PASS: `go test -count=1 -run TestGate ./test/gate/` ok; `make parity` exit 0, 131/131 fixture, trung bình 96.84%, 2 known gap — không hồi quy so với T5.
  - `T8-G6` PASS trên artifact đo thật: lệnh trống `scripts/v2-gate-check.sh` exit 2 đúng thiết kế (script yêu cầu artifact gate), sau đó đã tạo artifact bằng `go run ./cmd/goosie -gate -frames 600 -out artifacts/standards/T8/gate.json` (backend darwin native, 600 frames) và chạy `scripts/v2-gate-check.sh artifacts/standards/T8/gate.json` exit 0 — `mean_ms` 1.478 (budget 16), `p99_ms` 2.168 (budget 33), `style_passes`/`layout_passes` 0, `startup_ms` 147.789 (reported), tile 744.000/749.000 MiB (reported, không gated). Số đo trên host darwin/arm64 hiện tại, không phải host nightly chuyên dụng; các ngưỡng đều đạt với biên lớn.
- Ký native macOS CUA bằng file trong `docs/standards/evidence/` trên đúng commit code (`T8-G5`, manual) — **chưa làm**: file `docs/standards/evidence/T8-native-cua.md` chưa tồn tại và phải do người thật ký (`Approved-by` là người thật; agent không tự ký và không tạo file thay). Nếu không có display thì T8 dừng ở `unmeasured`/`provisional`; không waiver. Sau khi người thật ký trên đúng `5c343557`, mới chạy `python3 scripts/standards-gate.py run T8 --strict-commits` để đóng T8.
- Nightly pacing trên host tĩnh (`T8-G6`).
- Mọi tầng T0–T7 phải cùng `commit` code; T8 chỉ đóng bằng `run T8 --strict-commits` sau khi người thật ký `T8-G5` trên đúng commit đó.

Điều kiện đóng: `docs/standards/checklists/T8.md`.

## 4. Backlog ngoài cổng (không chặn tầng, nhưng không được quên)

Các defect P2/P3 mở (53 mục) không nằm trong cổng nào của thang. Chúng chỉ được đưa vào tầng khi:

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
