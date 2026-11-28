# Goosie — Standards Ladder (bộ chuẩn khung có cổng thoát)

- Trạng thái: **đề xuất chính sách**, cần con người duyệt trên nhánh nền trước khi dùng làm thẩm quyền.
- Cập nhật: 2026-11-28
- Manifest máy đọc: [`tiers.v1.json`](tiers.v1.json) · Trạng thái: [`status.json`](status.json) · Báo cáo: [`reports/`](reports/)
- Công cụ: [`scripts/standards-gate.py`](../../scripts/standards-gate.py) · Hợp đồng: [`test/standardsgate/`](../../test/standardsgate/)

Tài liệu này trả lời một câu hỏi khác với [`docs/roadmap.md`](../roadmap.md): **được phép tuyên bố điều gì, dựa trên bằng chứng nào, và tầng nào phải xanh trước khi chạm tầng trên.** Nó không lập kế hoạch tính năng. Thứ tự công việc do [`docs/roadmap.md`](../roadmap.md) quyết định; QA case vẫn do [`docs/qa-test-catalog.md`](../qa-test-catalog.md) quản lý; quy trình xác minh từng thay đổi vẫn do [`REVIEW.md`](../../REVIEW.md) và [`docs/verification/README.md`](../verification/README.md) quản lý.

## 1. Vấn đề và ranh giới

Một engine trình duyệt không có "chứng nhận đạt chuẩn" nhị phân. Nó có:

- nhiều tầng chuẩn chồng nhau (WHATWG, W3C/CSSWG, Ecma, IETF);
- nhiều loại oracle khác nhau (WPT, Chromium, golden, invariant nội bộ);
- nhiều mức trưởng thành khác nhau giữa các subsystem.

Trộn các loại bằng chứng đó thành một con số "parity" là lỗi phải tránh. Bộ khung này tách chúng ra, gán mỗi tầng một câu hỏi duy nhất, và chỉ cho phép tuyên bố tầng trên khi tầng dưới đã đóng bằng bằng chứng tươi.

**Ranh giới thẩm quyền:**

| Tài liệu | Quyết định điều gì | Không quyết định |
| --- | --- | --- |
| `docs/roadmap.md` | Làm gì tiếp theo, theo thứ tự tầng T0–T8 | Được tuyên bố gì, bằng chứng nào |
| `docs/standards/` (tài liệu này) | Được tuyên bố gì, cần bằng chứng nào, thứ tự tầng | Tính năng nào làm trước |
| `docs/qa-test-catalog.md` | Case kiểm thử cụ thể và trạng thái từng case | Thứ tự nâng tầng |
| `REVIEW.md` | Cách xác minh một thay đổi | Phạm vi tuân thủ của engine |

Bộ khung này là thẩm quyền duy nhất cho việc tuyên bố tầng chuẩn. Các tài liệu đánh giá và roadmap cũ đã bị xóa khỏi working tree; lịch sử vẫn còn trong git.

## 2. Bốn lớp bằng chứng

Mọi cổng trong thang thuộc đúng một lớp. Một lớp không thay thế lớp khác.

| Lớp | Câu hỏi | Oracle | Fail nghĩa là |
| --- | --- | --- | --- |
| **Safety floor** | Engine có vi phạm bất biến nội bộ hoặc crash dưới input xấu? | archtest, admission caps, race, fuzz, goldens | Lỗi kiến trúc hoặc an toàn, chặn mọi tuyên bố |
| **Conformance** | Engine cài đặt nền tảng web đúng không? | WPT upstream tại commit ghim | Một hành vi spec sai hoặc chưa hỗ trợ |
| **Regression** | Có làm hỏng thứ đã chạy đúng? | golden đã commit + unit/gate xác định | Đầu ra known-good đã đổi |
| **Parity** | Có giống trình duyệt tham chiếu? | Chromium/Playwright ghim phiên bản | Khác biệt thị giác/tương tác so với reference |

Quy tắc báo cáo của §5.6 được áp dụng nguyên vẹn: mọi con số công bố phải kèm **mẫu số và số skip**, **oracle và phiên bản**, **commit engine + ngày**, **lớp bằng chứng**, và **taxonomy lý do không hỗ trợ**. Thiếu một trường là không đủ để tuyên bố.

## 3. Mười quy tắc bất biến

1. **Cộng dồn, không nhảy cóc.** Tầng `Tn` chỉ được chạy khi `T(n-1)` đang `closed`. Không có ngoại lệ "chỉ lần này".
2. **Chỉ `closed` mới mở khoá.** `provisional` (cây bẩn hoặc thiếu gate external), `unmeasured`, `regressed`, `stale` đều không mở khoá tầng trên.
3. **Bằng chứng được đúc, không được gõ tay.** `status.json` chỉ được cập nhật bởi `scripts/standards-gate.py run`; sửa tay là vi phạm chính sách.
4. **Fail-closed.** Thiếu log, thiếu report, report sai digest, lệnh không chạy được, timeout — tất cả là fail, không phải skip. Mã thoát `2` nghĩa là từ chối đưa ra phán quyết.
5. **Ngưỡng là chính sách bảo vệ.** Không được hạ ngưỡng trong cùng thay đổi với mã sản phẩm. `check` đọc và chặn mọi lần hạ.
6. **Ratchet một chiều.** Ngưỡng đã ghi chỉ được siết, không được nới. WPT floor, parity tolerance, corpus floor, QA ratchet đều bị đọc từ file cấu hình và so với giá trị đã ghi.
7. **Claim gắn với commit code.** `commit` trong report là commit cuối cùng chạm bất kỳ file nào ngoài `docs/standards/` (`git log -1 --format=%H -- . ':(exclude)docs/standards'`), không phải `HEAD`. Nhờ vậy commit metadata không làm claim cũ đi; commit code mới thì có. `T8` yêu cầu mọi tầng cùng `commit`. Mọi thay đổi dưới `docs/standards/` **trừ** `tiers.v1.json` là metadata; `tiers.v1.json` là chính sách, sửa nó là policy change.
8. **Hạ tầng là lan truyền.** Một tầng fail hoặc bị invalidate làm mọi tầng trên `stale` ngay lập tức.
9. **Không đổi thứ đánh giá chính nó.** Thay đổi manifest, ngưỡng, hoặc gate là thay đổi chính sách bảo vệ, cần PR riêng và người duyệt; kết quả test của chính thay đổi đó không đủ để duyệt.
10. **Không có waiver cho gate tuyệt đối.** Manifest hiện tại đặt `waivable = false` cho mọi gate. Muốn waiver phải mở khoá bằng PR chính sách, nêu lý do, phạm vi, ngày hết hạn và người duyệt.

## 4. Thang tầng

| Tầng | Câu hỏi | Oracle chính | Mở khoá |
| --- | --- | --- | --- |
| **T0** | Engine có an toàn và xác định? | archtest, admission caps, race, fuzz, goldens | T1 |
| **T1** | Có tiếp nhận đúng HTML/DOM/CSS syntax? | WPT document subset + unit | T2 |
| **T2** | Cascade và layout có đúng? | WPT CSS subset + layout parity 1px | T3 |
| **T3** | Script và platform API có chạy? | WPT scripting subset + JS suite | T4 |
| **T4** | Điều hướng, mạng, trạng thái có đúng? | journey headless + adversarial net | T5 |
| **T5** | Paint có trung thực và ổn định? | Chromium render parity + goldens | T6 |
| **T6** | Tương tác và accessibility có khớp? | interaction parity + AX oracle | T7 |
| **T7** | Input xấu có bị chặn? | adversarial, address guard, fuzz soak | T8 |
| **T8** | Sản phẩm đã sẵn sàng phát hành? | toàn bộ + native CUA + nightly | — |

Mỗi tầng có một **câu hỏi duy nhất**. Nếu một gate không trả lời đúng câu hỏi của tầng, nó thuộc tầng khác.

## 5. Chi tiết từng tầng

[`tiers.v1.json`](tiers.v1.json) là nguồn sự thật về gate, lệnh và ngưỡng; các bảng dưới đây là bản đọc cho người. Khi hai bên lệch nhau, manifest thắng và `test/standardsgate/` phải đỏ.

Checklist thực thi từng bước nằm ở [`checklists/`](checklists/): [`T0`](checklists/T0.md), [`T1`](checklists/T1.md), [`T2`](checklists/T2.md), [`T3`](checklists/T3.md), [`T4`](checklists/T4.md), [`T5`](checklists/T5.md), [`T6`](checklists/T6.md), [`T7`](checklists/T7.md), [`T8`](checklists/T8.md).

### T0 — Nền tảng kỹ thuật và cổng tuyệt đối

**Câu hỏi:** engine có build được, giữ bất biến kiến trúc, từ chối input vượt cap trước khi cấp phát, và render xác định?

**Chuẩn quy chiếu:** `AGENTS.md`, `PROJECT.md`, `internal/archtest/rules.go`.

**Cổng ra:**

| Gate | Lệnh | Điều kiện pass |
| --- | --- | --- |
| `T0-G1` | `scripts/release-gate.sh -out artifacts/standards/T0/release-gate` | cả 4 lệnh con exit 0; log + `release-gate.json` được giữ |
| `T0-G2` | `go test -count=1 -run 'Rejects\|Bounds\|Stops\|Overdeep\|Oversized' ./test/entrypoints ./test/engine` | exit 0; test từ chối chạy thật, không skip |
| `T0-G3` | `go test -count=1 ./test/goldens/` | pixel-exact; `TestRenderIsDeterministic` xanh |
| `T0-G4` | `go test -race -count=1 -timeout 20m ./internal/engine ./test/engine ./internal/archtest ./internal/net ./test/net` | 0 data race |
| `T0-G5` | fuzz 20s × 4 target (DOM, CSS, cascade, interaction) | không panic, không timeout, corpus không bị nhiễm |

**Không claim:** bất kỳ hành vi web nào. T0 xanh chỉ nói engine không tự phá mình.

### T1 — Tiếp nhận tài liệu

**Câu hỏi:** HTML/CSS/encoding có được tokenize, tree-construct, phục hồi lỗi và dựng DOM đúng trong phạm vi đo?

**Chuẩn quy chiếu:** WHATWG HTML (parsing/tree construction), DOM, Infra, Encoding, MIME Sniffing; CSS Syntax L3.

**Cổng ra:** `T1-G1` unit DOM/CSS/style; `T1-G2` phục hồi lỗi + bound cấu trúc; `T1-G3` WPT subset `html/syntax/parsing`, `dom/nodes`, `dom/events`, text-level semantics, global attributes tại commit ghim, pass rate ≥ floor WPT.

**Không claim:** render CSS, quirks-mode layout. `T1-G3` là gate external: cần mạng và checkout WPT; chạy local với `--skip-external` chỉ cho ra `provisional`.

### T2 — Cascade, style và layout

**Câu hỏi:** cascade, computed value và hình học hộp có đúng trên corpus đã công bố?

**Chuẩn quy chiếu:** CSS 2.1 + các module Cascade, Selectors, Color, Fonts, Backgrounds, Box Model, Display, Flexbox, Grid, Tables, Position, Text.

**Cổng ra:** `T2-G1` style/layout/css suite; `T2-G2` layout parity so reference Chromium với dung sai 1px trên 9 fixture; `T2-G3` WPT CSS subset; `T2-G4` `make parity` fail-closed (corpus hiện tại 131 fixture, floor 127, ngưỡng 30/channel và 90% pixel).

**Không claim:** animation/transition, 3D transform, scroll-driven animation, logical property ngoài danh sách có oracle.

### T3 — Scripting và platform API

**Câu hỏi:** script chạy qua goja + binding DOM của Goosie có đúng và không lỗi trên fixture đã công bố?

**Chuẩn quy chiếu:** ECMA-262/402 **ủy thác cho goja ghim trong `go.mod`**; WHATWG DOM, HTML scripting, Fetch, Streams, Web Storage, Web Messaging, Console, File API, Custom Elements.

**Cổng ra:** `T3-G1` toàn bộ `test/js`; `T3-G2` hợp đồng harness WPT + pilot local; `T3-G3` WPT subset `custom-elements`, `webmessaging/message-channels`, `FileAPI`; `T3-G4` script timeout/interrupt/adversarial.

**Không claim:** tuân thủ ECMAScript của engine. ES semantics thuộc goja; báo cáo phải ghi version goja, không quy cho Goosie. Không claim Workers/Service Workers/WebAssembly.

### T4 — Điều hướng, mạng và trạng thái

**Câu hỏi:** URL, HTTP, redirect, cookie, lịch sử, phiên và tab có đúng trên journey thật?

**Chuẩn quy chiếu:** WHATWG URL, Fetch (network-or-cache subset), HTML navigation/session history; RFC 9110–9114; RFC 6265bis; RFC 8446.

**Cổng ra:** `T4-G1` net/toolbar/history/tabs/session/bookmarks/download; `T4-G2` toàn bộ journey + E2E headless.

**Không claim:** live-URL sweeps là bằng chứng phát hành; HTTP cache đầy đủ, HTTP/2 push, proxy auth.

### T5 — Paint và độ trung thực render

**Câu hỏi:** display list và raster có ổn định, và pixel có nằm trong fence parity đã công bố?

**Chuẩn quy chiếu:** CSS Color/Backgrounds/Images/Text Decoration/Box Shadow; PNG/JPEG/GIF; Chromium ghim.

**Cổng ra:** `T5-G1` paint/raster/goldens; `T5-G2` hợp đồng parity (corpus floor, drift, oracle pins); `T5-G3` `make parity`.

**Không claim:** pixel-identical với Chromium. Fence 30/channel + 90% pixel là **regression fence**, không phải conformance. SVG/WebGL/media ngoài phạm vi defect registry.

### T6 — Tương tác và accessibility

**Câu hỏi:** event order, trạng thái form, focus và accessibility tree có khớp reference?

**Chuẩn quy chiếu:** DOM Events, UI Events, HTML forms/constraint validation, ARIA 1.2, HTML-AAM, Pointer Events, Selection API, WCAG 2.2 (subset).

**Cổng ra:** `T6-G1` event/form/focus/select/IME; `T6-G2` 7 fixture interaction parity đối chiếu `reference-events.json` + `reference-state.json`; `T6-G3` AX role/name/value/href; `T6-G4` journey form/find/tab.

**Không claim:** native macOS CUA (thuộc T8), toàn bộ WCAG.

### T7 — Bảo mật và input không tin cậy

**Câu hỏi:** input xấu có bị chặn trước khi cấp phát, và các đường mạng/tệp có nằm trong policy?

**Chuẩn quy chiếu:** WHATWG Fetch (CORS/SOP), CSP3 (subset có oracle), HTML sandbox/iframe origin, RFC 6265bis, Private Network Access (draft) theo address guard.

**Cổng ra:** `T7-G1` adversarial/bounds/private network/script budget; `T7-G2` address guard, redirect, downgrade, cookie scope; `T7-G3` download path + image probe; `T7-G4` CSP/iframe/same-origin; `T7-G5` fuzz soak 300s × 4 (external/nightly).

**Không claim:** CSP3 đầy đủ, anti-fingerprinting, certificate pinning, OS sandbox.

### T8 — Sản phẩm và phát hành

**Câu hỏi:** có được phép gọi bản phát hành này là đạt chuẩn khung?

**Chuẩn quy chiếu:** `docs/roadmap.md`, QA catalog, `REVIEW.md`, verification layer, macOS nightly.

**Cổng ra:**

| Gate | Điều kiện |
| --- | --- |
| `T8-G1` | release gate tươi trên đúng release candidate |
| `T8-G2` | `go test ./test/qc/` xanh; catalog traceability và `expectedCaseCount` không hồi quy |
| `T8-G3` | toàn bộ E2E + journey trên candidate |
| `T8-G4` | gate counters + `make parity` |
| `T8-G5` | **manual**: file `docs/standards/evidence/T8-native-cua.md` có `Commit:` trùng HEAD và `Approved-by:` |
| `T8-G6` | `scripts/v2-gate-check.sh` trên host tĩnh (nightly) |

`T8` chỉ đóng khi `T0`–`T7` đóng **trên cùng commit**, không có P0 mở trong phạm vi, và native CUA đã ký. Đây là chỗ duy nhất mà một gate manual được chấp nhận, vì không có oracle headless nào thay thế được cửa sổ thật.

## 6. Vòng đời trạng thái và quy trình

### Trạng thái

| Trạng thái | Nghĩa | Mở khoá tầng trên? |
| --- | --- | --- |
| `unmeasured` | Chưa có report | Không |
| `provisional` | Có report nhưng cây bẩn hoặc thiếu gate external | Không |
| `closed` | Đủ gate, cây sạch, report khớp digest | Có |
| `regressed` | Có gate fail trong lần chạy gần nhất | Không |
| `stale` | Từng đóng nhưng bị hạ do tầng dưới hoặc policy đổi | Không |

### Nâng tầng

```sh
python3 scripts/standards-gate.py check          # manifest, digest, ratchet
python3 scripts/standards-gate.py plan T2        # từ chối nếu T0/T1 chưa closed
python3 scripts/standards-gate.py run T2         # đúc report + cập nhật status
```

1. `check` phải xanh.
2. `plan` phải in ra đúng bộ gate; exit `2` nghĩa là bị từ chối, không được bỏ qua.
3. Chạy trên cây sạch. `--allow-dirty` chỉ tạo `provisional`, không mở khoá.
4. Gate external (WPT, parity, fuzz soak) phải chạy thật để `closed`; `--skip-external` chỉ tạo `provisional`.
5. Review report + log, rồi commit `status.json` và file trong `reports/`.

Không ai được gõ `"state": "closed"` trực tiếp. `check` sẽ phát hiện report thiếu hoặc sai digest, và người review phải thấy lệnh đã chạy.

### Hạ tầng

```sh
python3 scripts/standards-gate.py invalidate T3 --reason "layout regression found in corpus"
```

Hoặc tự động: một lần `run` fail đặt tầng đó `regressed` và hạ mọi tầng trên xuống `stale`. Tầng `stale` giữ report cũ để tra cứu, nhưng không được dùng để tuyên bố.

### Waiver

Manifest hiện tại **không cho waiver** (`waivable: false` mọi gate). Muốn waiver:

1. PR chính sách riêng, sửa `waivable` cho đúng gate.
2. Ghi vào `status.json` mục `waivers` của tầng: `gate`, `reason` (≥ 8 ký tự), `expires` (ISO date), người duyệt.
3. Waiver hết hạn tự động bị bỏ qua; gate quay lại chặn.

Waiver không bao giờ hợp lệ cho `T0`, cho gate an toàn của `T7`, hoặc cho `T8-G5`.

### Ratchet

`check` đọc các ngưỡng từ nơi oracle thật sự dùng:

| Ngưỡng | File | Hướng |
| --- | --- | --- |
| WPT pass rate | `testdata/wpt-config.json` | ≥ 85% |
| WPT per-test threshold | `testdata/wpt-config.json` | ≥ 95% |
| Parity channel tolerance | `testdata/parity.py` | ≤ 30 |
| Parity pixel pass | `testdata/parity.py` | ≥ 90% |
| Parity corpus floor | `testdata/parity.py` | ≥ 127 |
| QA P0/P0+P1 tagged | `docs/qa-ratchet.json` | ≥ 20 / ≥ 225 |

Hạ một ngưỡng làm `check` đỏ. Siết ngưỡng là thay đổi chính sách: sửa file, chạy lại tầng bị ảnh hưởng, cập nhật `status.policy` bằng `run`.

## 7. Bằng chứng và báo cáo

Mỗi lần `run` tạo hai thứ:

- Log thô trong `artifacts/standards/<tier>/<utc>/` (bị gitignore, giữ trên máy/CI để điều tra).
- Report rút gọn trong `docs/standards/reports/<tier>/<utc>.json` (được commit).

Report chứa: `tier`, `state`, `commit` (code), `head` (HEAD lúc chạy), `dirty`, `metadata_dirty`, `environment` (Go, goja, OS, oracle pins), `started`/`finished`, `policy` (digest + giá trị từng ngưỡng), `skipped_external`, `waived`, và từng gate với `exit`, `seconds`, `log`, `log_sha256`. `status.json` trỏ tới report và ghi SHA-256 của nó.

Nhờ vậy, ba câu hỏi luôn trả lời được từ repo:

1. Tầng này đóng ở commit nào? → `status.json` + report.
2. Bằng chứng còn nguyên không? → digest khớp.
3. Ngưỡng có bị hạ lén không? → `check` so giá trị hiện tại với `status.policy`.

## 8. Trạng thái hiện tại

Đo ngày 2026-11-28. Đây là ảnh chụp có thể lỗi thời; `status.json` là nguồn sự thật.

| Tầng | Trạng thái | Ghi chú |
| --- | --- | --- |
| T0 | `provisional` | Lần chạy sạch 2026-11-28 10:37: cả 5 gate pass (82 + 7 + 2 + 91 + 89 = 272s). Report: [`reports/T0/20261128T103743Z.json`](reports/T0/20261128T103743Z.json). `provisional` vì cây còn thay đổi code chưa commit; muốn `closed` phải commit code rồi `run T0` lại. |
| T1–T7 | `unmeasured` | Gate local chạy được ngay; để `closed` cần WPT/Chromium external. |
| T8 | `unmeasured` | Chưa thể đóng: T0–T7 chưa đóng và chưa có ký nhận native CUA. |

Năm report T0 được giữ thay vì xoá: 07:46, 10:26 và 10:37 `provisional` (10:26 còn lỗi `environment.goja` đã sửa); 10:20 `regressed` vì `TestQueueFullIsRefusedNotBlocked` timeout dưới tải do một lệnh `go test` chạy song song; 10:31 `regressed` vì `test/standardsgate` đọc `scripts/standards-gate.py` đúng lúc nó đang được sửa. Cả hai bài học đã vào checklist T0 §7.

Lần chạy T0 đầu tiên dừng ở `provisional` vì cây bẩn — đúng thiết kế, không phải lỗi. Nó chứng minh thang chạy được end-to-end: report có digest, `status.json` được đúc bởi lệnh, và `plan T1` bị từ chối với lý do `T0 is provisional`.

Điều này **không** nói engine yếu; nó nói bộ khung mới bắt đầu được đo. Các con số của catalog (339 case) và defect registry vẫn là bằng chứng nội bộ, nhưng chưa phải report của thang này.

## 9. Ánh xạ công cụ hiện có

| Thành phần | Vai trò trong thang |
| --- | --- |
| `scripts/release-gate.sh` | T0-G1, T8-G1: go test + vet + archtest + gate suite, giữ log |
| `testdata/parity.py` | T2-G4, T5-G3: fence pixel fail-closed, corpus floor, known gaps |
| `test/gatecheck/` | Hợp đồng của harness: floor, drift, oracle pins, release gate |
| `testdata/wpt-config.json` + `scripts/run-wpt.sh` | T1/T2/T3 conformance tại commit ghim |
| `testdata/layout-parity/` | T2-G2: hình học 1px so Chromium |
| `testdata/interaction-parity/` | T6-G2: event order + trạng thái cuối so Chromium |
| `testdata/render-goldens/` + `test/goldens/` | T0-G3, T5-G1: regression pixel-exact |
| `test/qc/` + `docs/qa-ratchet.json` | T8-G2: traceability và ratchet case |
| `docs/verification/` | Nguồn của gate smoke/task/PR; không thay thế thang |

## 10. Kiểm soát thay đổi

- Manifest, ngưỡng, gate, và trạng thái là **chính sách bảo vệ**. Thay đổi cần PR riêng, người duyệt, và không được tự chứng minh bằng chính lần chạy của nó.
- Rà soát mỗi 30 ngày và mỗi lần phát hành: gate nào bắt được lỗi thật, gate nào vô dụng, ngưỡng nào lạc hậu. Ghi kết quả vào PR rà soát; chỉ nâng ngày rà soát sau khi rà soát thật.
- Thêm tầng hoặc gate mới phải chứng minh bằng một lỗi thật đã lọt qua thang hiện tại, không thêm vì "cho đủ".
- Xoá hoặc nới một gate phải kèm lý do, phạm vi mất mát, và người duyệt — cùng chuẩn với `docs/verification/flaky-log.md`.

## 11. Lệnh nhanh

```sh
python3 scripts/standards-gate.py check
python3 scripts/standards-gate.py status
python3 scripts/standards-gate.py plan T0
python3 scripts/standards-gate.py run T0
make standards          # check
make standards-plan TIER=T2
make standards-run TIER=T2
```

`run` trả `0` khi tầng đóng, `1` khi có gate fail, `2` khi bị từ chối vì tầng dưới chưa đóng hoặc cây bẩn.
