# Vòng dev → test → verify → fix của Goosie

Mỗi lượt chọn một lỗi hoặc một nhóm chuẩn, tạo ca kiểm thử tái hiện, dùng OpenCode trên snapshot riêng, rồi kiểm chứng trước khi đưa thay đổi vào checkout. Lặp từ ca tiếp theo; không hạ ngưỡng, không thay kỳ vọng hoặc bỏ ca đang đỏ để đạt số đẹp.

## Chạy một lượt

```sh
python3 scripts/dev-loop.py
python3 scripts/dev-loop.py --baseline-goosie /path/to/before-build
python3 scripts/dev-loop.py --wpt-dir /path/to/pinned-wpt --wpt-group css/css-color
```

Cần Go theo `go.mod`, Python có Pillow và Playwright, cùng Chromium đã có sẵn. Có thể chọn `--go` và `--chromium-executable` để khớp toolchain/reference đã ghim; báo cáo lưu phiên bản browser và SHA nếu lấy được. Runner không tự cài hoặc tải WPT. Đầu ra nằm trong thư mục tạm mới ở mỗi lượt: `report.json`, log theo stage và ảnh hai trình duyệt. Exit 0 = tất cả ca được yêu cầu trong lượt đạt; 1 = có chênh lệch hoặc nhóm WPT chưa đạt 100%; 2 = lỗi công cụ, chuẩn đối chiếu sai, thiếu phép đo hoặc nguồn thay đổi trong lúc chạy. Exit 0 không có nghĩa là release đạt.

1. Build candidate từ cây code hiện tại và lưu SHA binary. Nếu có before-build, báo cả giá trị trước và sau.
2. Chạy kiểm tra kiến trúc và các luồng headless trong allowlist, gồm ca đóng phiên đang tải font và ca cập nhật vị trí trợ năng khi cuộn; test bị skip hoặc không thực thi không phải đạt.
3. Cho Goosie và Playwright/Chromium chạy cùng HTML ở 400×300, DPR 1, light theme; giữ từng ảnh riêng. Ca tương tác ACTION-001 dùng 640×480: cùng click/Tab/Space và so chính xác chuỗi sự kiện, focus, checkbox. ACTION-002 so kết quả hit-test theo cùng thao tác cuộn trang, khung con và phần tử fixed. Bốn phép đo ảnh ban đầu so RGB chính xác tại điểm được định nghĩa trước (HTML, CSS, JS), không phải so mọi pixel. Nếu Chromium lệch khỏi kỳ vọng đã duyệt, báo lỗi chuẩn đối chiếu, không coi Goosie là đúng.
4. Khi có WPT pin, chạy theo một thư mục đã định nghĩa sẵn và tách pass/fail/skip/error; không tự chấm một nhóm chưa chạy là đạt.
5. Đọc báo cáo rồi quay lại bước viết ca đỏ. Khi thêm chức năng test, thêm ca đối chiếu và giữ danh sách thiếu; không sửa chuẩn chấm hiện hữu.

Trên máy cá nhân chỉ chạy allowlist an toàn; full suite và các ca đụng clipboard cần máy dùng riêng. Native macOS, hiệu năng, toàn bộ WPT, Test262 và ký phát hành T8 là các bước riêng; runner ban đầu không thay thế các bước đó.

## Hàng đợi từ lượt duyệt Bing, Go Docs và Wikipedia

| Mục | Việc cần chứng minh |
| --- | --- |
| QA-01 — đóng phiên khi đang tải font/ảnh | Giữ request localhost đang chờ, đóng vòng lặp trong khi tải; không panic hoặc xuất kết quả sau khi kênh đóng. Xác minh riêng test headless và native. |
| CSS-002 — ảnh tạo bởi `content: url(...)` | Ảnh hợp lệ phải được vẽ; ảnh hỏng không in chuỗi URL; chữ đi kèm vẫn còn đúng thứ tự. Đã xanh với ảnh đơn, ảnh xen chữ và ảnh lỗi; còn mở tải lại khi CSS thay động và ngữ nghĩa trợ năng cho alt. |
| DOC-01 — tọa độ sau cuộn | CSSOM đã đối chiếu theo cuộn trang và cuộn lồng; tọa độ link trợ năng khi cuộn bánh xe đã có hồi quy headless. Còn mở AX native, transform và hit order. |
| DOC-02 — desktop Go Docs | Menu, hai cột và cookie banner bám đúng vị trí tại chiều rộng 1280 px, kể cả sau cuộn. Ca [CSS-003](../testdata/dev-loop/css-multicol-go-docs.html) đã khớp Chromium ở 350 px (một cột) và 400 px (hai cột, cùng thứ tự thẻ và khoảng cách); runner kiểm ảnh ở 400 px. Phạm vi đã kiểm là thẻ inline-block toàn chiều rộng có `break-inside: avoid` trong khối tự tính chiều cao, chưa hỗ trợ phân mảnh CSS đầy đủ. Menu, banner và trang trực tiếp vẫn phải xác minh riêng. |
| WIKI-01 — ảnh và nhãn đề mục | So ảnh/tiêu đề cùng nội dung, rồi giữ luồng gõ “Hà Nội” và Enter đã hoạt động. |
| SEARCH-01 — Bing và tab nền | Giữ tab nguồn, xác nhận URL đích cuối; nếu phản hồi khác hoặc bị chặn, đánh dấu không so được và dùng fixture cục bộ để đo phần còn lại. |

## Khi nào được gọi là đạt 100%?

Chỉ với tập chuẩn và phiên bản được chốt: HTML/DOM/Web API và CSS đo bằng WPT theo từng nhóm, ECMAScript đo riêng bằng Test262 ở pin của engine. Báo đủ pass, fail, skip, error, chưa chạy và ngoài phạm vi; nhóm chưa đo không được gộp vào phần xanh. “1:1 với Playwright” dùng cùng HTML, thiết lập, thao tác và mốc chụp. So trạng thái DOM, sự kiện và điều hướng chính xác, ảnh dùng phép đo đã công bố riêng. Chrome có hành vi riêng và web trực tiếp thay đổi, nên kết quả đối chiếu không thay cho kiểm thử chuẩn. Chu kỳ phát hành vẫn theo `standards/checklists/T8.md`.
