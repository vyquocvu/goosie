# Flow vận hành agent — perf-scan setup phase

Quy trình này áp cho mọi agent làm việc trong docs/perf-scan/. Một agent có thể đóng nhiều vai ở các lát khác nhau, nhưng không tự review finding của chính mình trong cùng một lát.

## Vai trò

| Vai | Việc | Không được |
| --- | --- | --- |
| Điều phối (orchestrator) | Chia lát scan (package/lớp), giữ `backlog.md`, chốt thứ hạng, công bố danh sách lát đã scan | Tự ghi finding không qua review |
| Đo lường (measurer) | Chạy `scripts/perf-baseline.sh`, profile bằng `sample`/SIGQUIT, chụp PNG đối chứng | Dùng binary cũ; đổi viewport/DPR giữa chừng không ghi |
| Quét (scanner) | Chạy rule trong `scan-rules.md` trên lát được giao, tái hiện finding tới mức tối thiểu | Sửa code; mở defect trùng với registry |
| Reviewer | Chạy lại lệnh tái hiện độc lập, phân loại Important / Nit / Pre-existing theo `REVIEW.md` | Duyệt bằng cách đọc mô tả của scanner |
| Thư ký (scribe) | Ghi báo cáo lát và mục backlog theo template | Tự nâng severity khi chưa có số |

## Vòng lặp từng lát

1. **Nhận lát:** orchestrator nêu package/lớp + rule áp dụng (ví dụ lát `internal/js` × rule nhóm A, C).
2. **Đo trước:** measurer chạy baseline (trang thật) và, nếu lát là đường nóng, profile 5s. Ghi số + bản build vào báo cáo lát.
3. **Scan:** scanner chạy từng rule, mỗi finding dừng ở mức một tái hiện tối thiểu (URL cụ thể, fixture nhỏ, hoặc lệnh grep + số đếm chi phối).
4. **Review:** reviewer chạy lại đúng lệnh, kiểm tra vị trí bằng tên khai báo (file + hàm), đối chiếu defect registry, rồi phân loại và gắn trạng thái: `verified` / `chưa xác minh` / `pre-existing` / `false-positive`.
5. **Vào backlog:** chỉ finding `verified` mới vào `backlog.md` với thứ hạng. Finding chưa xác minh ở lại báo cáo lát, ghi rõ còn thiếu bằng chứng gì.
6. **Bàn giao lát:** báo cáo một file `reports/<date>-<sha>-<lat>.md` gồm: lệnh đã chạy, output, finding, lát chưa scan tới và lý do.

Song song: mỗi agent một lát; chỉ orchestrator ghi `backlog.md` để tránh xung đột. File evidence nặng (PNG, sample output) để ngoài git theo convention `artifacts/`, báo cáo chỉ giữ lệnh + số + đường dẫn.

## Chuẩn evidence cho một finding

Thiếu một trong các mục sau thì finding chưa được tính là có bằng chứng:

- Vị trí: file + tên khai báo (không dùng số dòng trong thân hàm — sẽ stale, xem `AGENTS.md` §Source Comments).
- Lệnh tái hiện chạy được trên tree hiện tại, kèm bản build (sha + dirty) nếu là số đo runtime.
- Output số: thời gian, CPU, RSS, số lần lặp của đường nóng, hoặc hình ảnh vỡ layout.
- Tác động: nó làm trang thật chậm/vỡ ở đâu, đo bằng gì; phân biệt rõ "đã đo" với "suy luận từ code".
- Ranh giới chưa biết: phần nào chưa root-cause, cần fixture/lệnh gì thêm.

## Điều kiện dừng và lối ra

- Lát dừng khi: mọi rule áp dụng cho lát đã chạy (kể cả khi "không finding"), hoặc bằng chứng cho thấy finding thuộc defect đã có trong registry.
- Toàn phase dừng khi: baseline tái lập được bởi agent khác, mọi lát công bố đã có báo cáo, backlog đủ trường và đã xếp hạng.
- Lối ra sang phase fix: từng mục backlog kèm lệnh đo trước/sau. Agent fix không được tự chọn mục ngoài backlog mà không qua orchestrator, và không được sửa harness/gate để xanh.

## Cấm tuyệt đối trong phase này

- Sửa code, test, golden, ngưỡng, gate, verdict của standards tiers.
- Thêm sleep, rerun-tới-khi-xanh, hoặc nới dung sai để bằng chứng "đẹp" hơn.
- Kết luận "đã nhanh/đã đúng" từ fixture nhỏ thay cho trang thật — fixture chỉ dùng để thu hẹp tái hiện.
- Sao chép trailer/chữ ký verification, hay mô tả bootstrap/perf evidence như phê duyệt chính thức.
