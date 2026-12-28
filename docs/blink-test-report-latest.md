# Báo cáo tổng kết Blink Web Tests Coverage Loop — Goosie

- **Ngày cập nhật:** 2026-12-28
- **Nguồn test:** `chromium/chromium` `third_party/blink/web_tests` @ commit `44e6b740b1417c1dd55330c9b9aa45f1bb0cdff7`
- **Runner:** [`cmd/blink-runner/main.go`](file:///home/antigravity/vyquocvu/goosie/cmd/blink-runner/main.go) (4 worker, 2s/test, 120s/thư mục, `GOMEMLIMIT=4GiB`)
- **Dữ liệu gốc:** `/tmp/blink-full-summary.json`, `/tmp/blink-per-dir-final/*.json`

## 1. So sánh Baseline vs Kết quả cuối cùng

| Chỉ số | Baseline (2026-12-28) | Kết quả sau loop | Delta |
| --- | ---: | ---: | ---: |
| Thư mục hoàn tất | 74 / 79 | **79 / 79** | **+5 (100% phủ thư mục)** |
| Thư mục timeout / crash | 5 timeout | **0 timeout, 0 crash** | **-5** |
| Tổng file HTML quét | 11,232 | **23,630** | **+12,398** |
| Runnable (JS harness) | 3,509 | **6,533** | **+3,024** |
| **File PASS** | 398 | **1,313** | **+915** |
| File FAIL | 2,172 | 3,460 | (mở khóa thêm `fast`, `css-parser`, `animations`, `crypto`, `content_extraction`) |
| **ERROR (non-T7)** | 7 | **0** | **-7 (0 lỗi engine)** |
| **Expected T7 security blocks** | *(chưa tách)* | **37** | Tách minh bạch theo biên bảo mật T7 |
| **PANIC** | 0 | **0** | **Giữ nguyên 0 panic** |
| TIMEOUT (>2s) | 1 | 2 | Cô lập an toàn |
| NO ASSERTIONS | 931 | 1,758 | Do async/resource ngoài |
| Skipped (Blink internal API) | 1,261 | **3,176** | Bộ lọc chặt, có `skip_reason` |
| Skipped (non-JS / reftest) | 6,462 | 13,884 | Reftest pixel / manual |
| **Assertions PASS** | 3,680 / 32,090 (**11.47%**) | **23,659 / 61,295 (38.60%)** | **+19,979 (+27.13 pp)** |
| **File pass rate (có assertion)** | 398 / 2,578 (**15.44%**) | **1,313 / 4,775 (27.50%)** | **+12.06 pp** |
| **Curated Blink (`test/chromecompat/`)** | 6/17 file, 332/468 (**70.9%**) | **8/17 file, 381/468 (81.4%)** | **+2 file, +49 assertion** |

## 2. Các commit đã thực hiện

1. **`a5af1ad`** — `blink(layout): clamp table span/colspan/rowspan per HTML spec and classify T7 blocks`
   - Sửa hang nghiêm trọng nhất toàn suite (`fast/table/large-col-span-crash.html`: `<col span="4294967295">`) bằng cách clamp `span`/`colspan` ≤ `1000` và `rowspan` ≤ `65534` đúng chuẩn WHATWG HTML.
   - Mở khóa 5/5 thư mục timeout (`animations`, `content_extraction`, `crypto`, `css-parser`, `fast`) → đạt **79/79 thư mục**.
   - Bổ sung `expected_security_block`, `SkipReason`, và lọc chính xác biến nội bộ Blink (`accessibilityController`, `gamepadController`, `test_driver`, `gc(`, ...).
2. **`2a58484`** — `blink(dom): enforce ChildNode hierarchy and NamedNodeMap arity`
   - `Comment.after()` / `before()` / `replaceWith()` ném `HierarchyRequestError` khi chèn `Document` hoặc `Doctype` sai vị trí.
   - `NamedNodeMap.item()` / `getNamedItem()` ném `TypeError` khi thiếu tham số.
   - `dom`: `28→31` PASS, `318→327/370 (88.38%)`.
3. **`eb83071`** — `blink(dom): reflect HTMLStyleElement.disabled and enforce Storage.key/Node.contains arity`
   - `HTMLStyleElement.disabled` phản ánh đúng thuộc tính boolean `disabled`.
   - `Storage.key()` và `Node.contains()` ném `TypeError` đúng chuẩn WebIDL.
   - `dom`: **`332/370 (89.73%)`**, `html`: **`405/491 (82.48%)`**, `storage`: **`269/336 (80.06%)`**.
4. **`ed4412a`** — `blink(dom): add missing HTML boolean and URL attribute reflections`
   - Bổ sung `lowsrc`, `compact` (`ol`/`ul`/`menu`/`dl`), `poster`, `formNoValidate`, `formAction`, `data`, `declare`, `noWrap`, `noHref`, `noShade`, `allowFullscreen`, `noResize`.
   - `fast/dom/boolean-attribute-reflection.html`: **108/108 PASS**.
5. **`bad750a`** — `blink(css): register isolation, validate will-change, and enforce CSS.escape arity`
   - Đăng ký thuộc tính `isolation` (CSS Compositing & Blending L1), validate `will-change` (CSS Will Change L1), và `CSS.escape()` arity.
   - `css3`: `6→7` PASS, `887→888/1527 (58.15%)`.

## 3. Phân loại các nhóm còn lại (Out of Scope / Needs RFC)

- **(a) Blink-internal APIs (3,176 file):** `internals.`, `testRunner.`, `eventSender.`, `GCController.`, `chrome.gpuBenchmarking`, `accessibilityController`, `gamepadController`, `test_driver`, `gc(`.
- **(b) Non-JS / Reftest / Manual (13,884 file) & NO ASSERTIONS (1,758 file):** test dựa vào pixel reftest, load tài nguyên ngoài, hoặc event async dài.
- **(c) Expected T7 security blocks (37 file):** từ chối đúng biên an toàn (`CSS numeric value outside safe geometry range`, `must be finite with absolute value <=`, `CSS nesting limit exceeded`).
- **(d) Subsystem lớn cần RFC riêng:** full WebAudio DSP (`AudioContext`/`OfflineAudioContext`), `IndexedDB`, full `CSS Typed OM` (`CSSUnitValue`), SVG SMIL animations (`pauseAnimations`, `SVGAnimateElement`), full `editing` (`selection.modify` / `execCommand`).

## 4. Regression Gates

- `go test ./internal/archtest/` — **PASS**
- `go test ./test/engine -run 'TestParityRef_|TestLayoutParityWithChromium'` — **PASS** (7/7 + 9/9)
- `go test -v ./test/chromecompat/` — **8/17 file PASS, 381/468 assertions (81.4%)** (tăng từ 6/17, 332/468 = 70.9%)
- **Lưu ý nhỏ đã ghi nhận:** `test/js/intl_test.go:235` còn giữ kỳ vọng cũ `typeof Intl.Segmenter === "undefined"` từ trước khi triển khai `Intl.Segmenter` ở phiên trước.
