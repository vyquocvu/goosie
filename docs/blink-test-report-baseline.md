# Báo cáo kiểm thử Goosie với bộ test gốc Chromium Blink (`third_party/blink/web_tests`)

- **Ngày đo:** 2026-12-28
- **Nguồn test:** `chromium/chromium` (`third_party/blink/web_tests`) — commit `44e6b740b1417c1dd55330c9b9aa45f1bb0cdff7`
- **Runner:** [cmd/blink-runner/main.go](file:///home/antigravity/vyquocvu/goosie/cmd/blink-runner/main.go) (4 worker, timeout 2s/test, timeout 60s/thư mục, `GOMEMLIMIT=4GiB`, shim `testharness.js` / `js-test.js`)
- **Bộ test ghim trong repo:** 17 test gốc tại [manifest.json](file:///home/antigravity/vyquocvu/goosie/testdata/chromium-blink-tests/manifest.json) + adapter [blink_test.go](file:///home/antigravity/vyquocvu/goosie/test/chromecompat/blink_test.go)
- **Dữ liệu gốc:** `/tmp/blink-full-summary.json` và `/tmp/blink-per-dir/*.json`

---

## 1. Tổng quan toàn bộ suite

| Chỉ số | Giá trị | Ghi chú |
| --- | ---: | --- |
| Thư mục hoàn tất | **74 / 79** | 5 thư mục vượt ngưỡng 60s |
| Tổng file HTML đã quét | **11,232** | Đã loại `external/wpt`, `platform`, `virtual`, `http`, `inspector-protocol` |
| Runnable (dùng JS harness) | **3,509** | `testharness.js` hoặc `js-test.js` |
| — **PASS** | **398** | 100% assertion xanh |
| — **FAIL** | **2,172** | Ít nhất 1 assertion fail |
| — **ERROR** | **7** | Bao gồm 3 file bị chặn đúng theo ngưỡng an toàn T7 |
| — **PANIC** | **0** | **Không có panic nào trên toàn bộ 11,232 file** |
| — **TIMEOUT (>2s)** | **1** | Trong `css1` |
| — **NO ASSERTIONS** | **931** | Test async cần event/resource ngoài |
| Skipped (API nội bộ Blink) | **1,261** | Dùng `internals.`, `testRunner.`, `eventSender.`, ... |
| Skipped (non-JS / reftest) | **6,462** | Reftest pixel / manual test |
| **Tổng assertion PASS** | **3,680 / 32,090** | **11.47%** |
| **Tỷ lệ PASS theo file (có assertion)** | **398 / 2,578** | **15.44%** |

> **5 thư mục timeout (>60s):** `animations`, `content_extraction`, `crypto`, `css-parser`, `fast`.

---

## 2. Kết quả chi tiết theo nhóm chức năng chính

| Thư mục | Run | Pass | Fail | Err | Tout | NoAssert | Assertions PASS | Tỷ lệ |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `custom-elements` | 27 | 4 | 0 | 0 | 0 | 23 | 4 / 4 | **100.0%** |
| `paint` | 13 | 8 | 0 | 1 | 0 | 4 | 8 / 8 | **100.0%** |
| `idle-callback` | 1 | 1 | 0 | 0 | 0 | 0 | 2 / 2 | **100.0%** |
| `loader` | 2 | 1 | 0 | 0 | 0 | 1 | 1 / 1 | **100.0%** |
| `wasm` | 1 | 1 | 0 | 0 | 0 | 0 | 1 / 1 | **100.0%** |
| `dom` | 61 | 28 | 9 | 0 | 0 | 24 | 318 / 370 | **85.9%** |
| `html` | 44 | 23 | 18 | 0 | 0 | 3 | 402 / 491 | **81.9%** |
| `storage` | 230 | 4 | 13 | 0 | 0 | 213 | 269 / 337 | **79.8%** |
| `traversal` | 3 | 0 | 1 | 0 | 0 | 2 | 9 / 13 | **69.2%** |
| `scrollbars` | 18 | 8 | 5 | 0 | 0 | 5 | 8 / 13 | **61.5%** |
| `css3` | 97 | 6 | 31 | 3 | 0 | 57 | 887 / 1,527 | **58.1%** |
| `overflow` | 15 | 8 | 7 | 0 | 0 | 0 | 15 / 26 | **57.7%** |
| `shadow-dom` | 41 | 11 | 28 | 0 | 0 | 2 | 50 / 118 | **42.4%** |
| `cssom` | 8 | 0 | 7 | 0 | 0 | 1 | 40 / 152 | 26.3% |
| `transforms` | 17 | 0 | 17 | 0 | 0 | 0 | 52 / 561 | 9.3% |
| `svg` | 599 | 183 | 301 | 2 | 0 | 113 | 1,081 / 12,980 | 8.3% |
| `media` | 365 | 10 | 174 | 0 | 0 | 181 | 29 / 361 | 8.0% |
| `typedcssom` | 18 | 1 | 14 | 0 | 0 | 3 | 10 / 177 | 5.6% |
| `fragmentation` | 27 | 9 | 17 | 0 | 0 | 1 | 9 / 166 | 5.4% |
| `accessibility` | 286 | 7 | 196 | 1 | 0 | 82 | 27 / 626 | 4.3% |
| `editing` | 1,279 | 54 | 1,160 | 0 | 0 | 65 | 305 / 13,496 | 2.3% |
| `webaudio` | 154 | 0 | 97 | 0 | 0 | 57 | 1 / 213 | 0.5% |

> Các kết quả đối chiếu Chrome/Chromium khác đã chạy trên cùng VM:
> - **Interaction Parity** (`TestParityRef_`): **7/7 PASS**
> - **Layout Geometry Parity** (`TestLayoutParityWithChromium`): **9/9 PASS**
> - **Render Parity** (148 fixture `testdata/render/` vs `/usr/bin/google-chrome`, `800×600`, DPR 1, `±30/channel`, `≥ 90%`): **129/148 PASS**, trung bình **94.99%**
> - **Curated Blink suite** (`go test -v ./test/chromecompat/`): **6/17 file PASS**, **332/468 assertion PASS (70.9%)**

---

## 3. Phân loại nguyên nhân lỗi (mẫu lấy từ `/tmp/blink-per-dir/*.json`, tối đa 20 lỗi/thư mục)

### A. Lỗi spec thật của Goosie (ưu tiên sửa cao nhất)
1. **DOM (`dom`)**: `Comment.after()`, `Comment.before()`, `Comment.replaceWith()` chưa ném `HierarchyRequestError` khi truyền `Document` làm tham số.
2. **HTML (`html`)**:
   - `styleElement.disabled` trả `undefined` thay vì `false`.
   - `iframe.contentWindow.document.firstChild.firstChild` trả `null` trong `html/document_metadata/head-check.html`.
   - Parser/grouping `<main>` (`html/grouping_content/main-element.html`): `span2.parentNode` trả `DIV` thay vì `MAIN`.
3. **CSS3 & Flexbox (`css3`, `transforms`)**:
   - `isolation` (`css3/blending/isolation-parsing.html`): `setProperty("auto")` trả `""` thay vì `"auto"`.
   - `will-change`: chưa từ chối giá trị không hợp lệ.
   - `transforms`: `transform` chưa tạo containing block (`transforms/containing-block.html`), `webkitTransformOrigin` và `backface-visibility: initial` trả `undefined`.
   - `flex-flow` giữ giá trị cũ sau khi gán không hợp lệ; `align-items` trả `"auto"` thay vì `"normal"` (từ bộ 17 test ghim).
4. **CSSOM (`cssom`)**:
   - `cssimportrule-nested.html`: `cssRules[0].cssRules.length` trả `1` thay vì `0`.
   - Thiếu `CSSTranslate.toMatrix` / `DOMMatrix`.
5. **Shadow DOM (`shadow-dom`)**:
   - `activeElement` trong nested shadow tree và focus navigation qua shadow host trả sai node.
   - `<link>` stylesheet thay đổi `href` bên trong shadow tree chưa cập nhật lại style.
6. **Storage (`storage`)**:
   - `localStorage.key()` không ném lỗi khi thiếu tham số.
   - Thiếu `indexedDB.deleteDatabase`.
7. **Editing (`editing`)**:
   - Một số test cũ gán `document.body = ...` hoặc gọi `selection.modify(...)` (chưa hỗ trợ).

### B. Không phải lỗi engine (nhiễu từ test harness / API đặc thù Chrome)
- **Biến toàn cục nội bộ Blink** *(lọt qua bộ lọc tĩnh)*:
  - `accessibilityController` (16×), `internals` (9×), `test_driver` (6×), `gamepadController` (6×), `gc` (4×), `window.testRunner` (2×).
- **Web API lớn chưa nằm trong phạm vi Goosie hiện tại**:
  - Web Audio: `OfflineAudioContext` (19×), `AudioContext` (2×).
  - CSS Typed OM: `CSSUnitValue` (4×).
  - SVG SMIL animations: `pauseAnimations`, `SVGAnimateElement`.
- **Chính sách bảo mật / giới hạn tài nguyên T7 (hoạt động đúng thiết kế)**:
  - 3 lỗi `CSS numeric value outside safe geometry range` (ví dụ `line-height: 1e400px`, `flex: 1e38`).

---

## 4. Lộ trình đề xuất tiếp theo

1. **P0 — Đạt độ phủ 79/79 thư mục:** Tách chạy theo thư mục con cấp 2 cho 5 thư mục bị timeout (`fast`, `css-parser`, `animations`, `crypto`, `content_extraction`) và cô lập test gây treo vô hạn trong Go parser/layout.
2. **P1 — Siết bộ lọc Blink-only API trong `cmd/blink-runner`:** Lọc thêm `accessibilityController`, `gamepadController`, `test_driver`, `gc(` để tỷ lệ pass phản ánh đúng năng lực web engine thật.
3. **P1 — Sửa nhóm lỗi lõi có ROI cao nhất (`dom`, `html`, `css3`, `shadow-dom`, `storage`):**
   - `ChildNode` hierarchy check (`after`/`before`/`replaceWith`)
   - `HTMLStyleElement.disabled` & `localStorage.key()` arity check
   - `transform` containing block, `isolation`, `will-change`, `flex-flow`, `align-items`
   - `NamedNodeMap.getNamedItem()`/`item()` arity check & boolean/URL reflection
4. **P2 — Đồng bộ vào CI/regression:** Khi từng nhóm lỗi được sửa, ghim các file Blink tương ứng vào `testdata/chromium-blink-tests/manifest.json` để chống hồi quy.
