# Perf & code-quality scan — setup phase

- Lập: 2026-12-20, từ báo cáo người dùng "mở Wikipedia lag, giật, đứng hình, CPU nặng, layout vỡ" và phép đo tái lập trong [`baseline-2026-12-20.md`](baseline-2026-12-20.md).
- Phạm vi phase này: **đo lường + scan code xấu + backlog**. Chưa sửa code, chưa đổi ngưỡng/gate.
- Tài liệu cùng bộ: [`flow.md`](flow.md) (agent vận hành thế nào) · [`scan-rules.md`](scan-rules.md) (danh mục rule) · [`backlog.md`](backlog.md) (mục đã vào hàng) · [`baseline-2026-12-20.md`](baseline-2026-12-20.md) (số đo mở đầu).
- Skill adapter cho Claude: [`.claude/skills/perf-scan/SKILL.md`](../../.claude/skills/perf-scan/SKILL.md). Luật gốc là bộ docs này + đoạn trỏ trong `AGENTS.md`, để mọi agent (OpenCode, Claude, agent khác) dùng chung — giống mô hình `/verify` hiện tại.

## Vì sao cần phase setup riêng

Bằng chứng hôm nay cho thấy các cổng hiện có không bắt được lớp lỗi này:

- T0–T7 `closed`, parity 148/148 fixture — nhưng đó là fixture nhỏ tự tạo, chấm bằng counter (`style_passes`, `layout_passes`, allocs), không đo thời gian trên CI (`AGENTS.md` §Testing: timing budgets chỉ gate trên macOS nightly).
- `GOOSIE-LIVE-001` (P1) vẫn open: trang thật ra output trống/blank mà exit 0.
- Defect đóng rồi vẫn tái hiện triệu chứng (xem `LAYOUT-001` trong backlog).

Kết luận của phase setup: muốn sửa đúng thì trước hết phải có (a) số đo trang thật tái lập được, (b) danh mục code xấu có evidence chứ không phải cảm tính, (c) backlog xếp hạng để phase fix đi theo thứ tự bằng chứng.

## Ba giai đoạn của phase setup

### Giai đoạn 0 — Baseline (đo hiện trạng)

- Chạy harness [`scripts/perf-baseline.sh`](../../scripts/perf-baseline.sh) trên tập URL trang thật cố định (hiện tại: Trang Chính + bài Việt Nam).
- Điều kiện bắt buộc: build binary **mới từ working tree** vào temp dir (harness lo việc này); cấm dùng `./goosie`/`bin/` vì chúng cũ hơn HEAD (đã xảy ra: binary ở root ngày 2026-12-19 trong khi tree đã có sửa đổi chưa commit). Ghi kèm `sha`, `dirty`, host, Go version, viewport/DPR vào evidence.
- Với mỗi trang chậm bất thường: profile bằng `sample` (macOS) 5s khi process đang chạy, hoặc SIGQUIT goroutine dump; ghi leaf nóng nhất, không ghi cảm tưởng.
- Exit: `baseline-<date>.md` có số đo + lệnh tái hiện + đường dẫn evidence, đủ để agent khác chạy lại ra cùng thứ tự độ lớn.

### Giai đoạn 1 — Scan (quét code xấu toàn repo)

- Chạy các rule trong [`scan-rules.md`](scan-rules.md) theo từng lát (package/lớp). Mỗi finding phải có: vị trí theo tên khai báo, lệnh tái hiện, output số, tác động.
- Đối chiếu defect registry trước khi tạo mục mới — tái dùng ID có sẵn (`GOOSIE-SCROLLCEILING-001`, `GOOSIE-LIVE-001`…) thay vì mở trùng.
- Không sửa code trong giai đoạn này. Finding chưa tái hiện được thì để trạng thái "chưa xác minh", không xếp hạng cao.
- Exit: mọi lát đã công bố đều có báo cáo (dù kết quả là "không finding"), finding đã qua vòng review trong `flow.md`.

### Giai đoạn 2 — Backlog hoá

- Gom finding vào [`backlog.md`](backlog.md) theo template sẵn có: bằng chứng, tác động, severity (Important/Nit/Pre-existing như `REVIEW.md`), độ tin cậy, ước lượng công (S/M/L), điều kiện đóng (lệnh đo lại trước/sau).
- Xếp hạng theo tác động trên trang thật × độ tin cậy bằng chứng, không theo độ dễ sửa.
- Exit của toàn phase setup: baseline tái lập được + backlog đủ trường cho mọi mục + danh sách lát đã scan công bố. Phase fix (ngoài phạm vi tài liệu này) bắt đầu từ đầu backlog, mỗi mục một lát sửa kèm đo lại bằng đúng harness.

## Quy tắc cứng của phase

1. Không sửa code production, test, gate, ngưỡng hay golden trong phase setup. Phát hiện muốn sửa thì ghi backlog.
2. Không dùng binary cũ, không kết luận từ mô tả codegraph/doc claim mà không tái hiện. Lưu ý: codegraph index của repo này từng trả symbol của cây khác (`internal/browsercontrol/…` không tồn tại trong tree) — symbol nào cũng phải verify bằng `grep`/đọc file trước khi dùng.
3. Mọi con số phải kèm lệnh chạy và danh tính bản build (sha + dirty). Số không có lệnh tái hiện = chưa có bằng chứng.
4. Không thêm duration assertion vào gate suite (bị cấm theo `AGENTS.md`); harness này nằm ngoài gate, phục vụ báo cáo thủ công và, sau này, cổng nightly.
5. Trang live thay đổi theo thời gian: so sánh thứ tự độ lớn và cùng điều kiện trước/sau, không so khớp tuyệt đối từng giây.

## Ngưỡng cảnh báo khởi điểm (đề xuất, chưa phải gate)

Chỉ để agent biết khi nào phải đào sâu, rút từ baseline 2026-12-20. Chốt ngưỡng chính thức cần nhiều baseline và một policy PR riêng.

| Tín hiệu | Ngưỡng đào sâu |
| --- | --- |
| Wall time một trang thông thường | > 10s hoặc không settle |
| CPU user time × số trang | một lõi bão hoà > 10s |
| RSS một trang | > 1GB |
| Frame đầu (gate mode) | plan_at − vsync_at > 1s |
| Layout | text đè nhau, tràn ngang, wrap giữa cụm trong PNG |
