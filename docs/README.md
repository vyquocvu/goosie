# Goosie — Tài liệu

Cập nhật: 2026-11-28.

## Đọc theo thứ tự này

1. **[`roadmap.md`](roadmap.md)** — việc tiếp theo, theo tầng chuẩn T0–T8.
2. **[`standards/README.md`](standards/README.md)** — thang tầng, cổng vào/ra, bằng chứng và ratchet.
3. **[`standards/checklists/`](standards/checklists/)** — checklist thực thi cho từng tầng.
4. **[`standards/status.json`](standards/status.json)** — trạng thái thật của từng tầng; nguồn sự thật duy nhất.

## Tài liệu tham chiếu

| Tài liệu | Dùng để |
| --- | --- |
| [`verification/README.md`](verification/README.md) | Quy trình xác minh một thay đổi, launcher, chính sách commit. |
| [`verification/reliability-checklist.md`](verification/reliability-checklist.md) | Checklist theo đặc điểm diff. |
| [`verification/feature-map.md`](verification/feature-map.md) | Journey và bề mặt cần bằng chứng riêng. |
| [`wpt-known-tradeoffs.md`](wpt-known-tradeoffs.md) | Tradeoff WPT đã biết; hiện ghi nhận mâu thuẫn thứ tự `DOMContentLoaded` với timer từ defer script. |
| [`qa-test-catalog.md`](qa-test-catalog.md) | 339 case kiểm thử, mỗi case có trạng thái và lệnh chạy. Được `test/qc` đọc. |
| [`qa-test-plan.md`](qa-test-plan.md) | Kế hoạch QA và định nghĩa xong. |
| [`qa-open-defects.json`](qa-open-defects.json) | Registry defect. Được `scripts/rc-sweep.sh` đọc. |
| [`qa-ratchet.json`](qa-ratchet.json) | Ratchet số case gắn tag. Được `scripts/rc-sweep.sh` và ladder đọc. |
| [`qa-signoffs/`](qa-signoffs/) | Mẫu ký nhận. Được `scripts/rc-sweep.sh` đọc. |
| [`qa-live-parity/`](qa-live-parity/) | Kết quả khảo sát trang thật. Khảo sát, không phải cổng. |
| `goosie-runtime-architecture.{html,json}` | Sơ đồ kiến trúc runtime. |

## Quy tắc

- Chỉ `standards/status.json` xác nhận một tầng đã đạt. Không tài liệu nào khác được tuyên bố thay.
- Live-URL sweep (`qa-live-parity/`) là khảo sát. Không dùng làm bằng chứng đóng tầng.
- Tài liệu cũ đã bị xóa khỏi working tree. Muốn xem lịch sử, dùng `git log -- docs/<tên file>`.
