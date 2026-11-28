# Checklists theo tầng

Mỗi file là checklist thực thi cho một tầng. Checklist **không phải** nguồn trạng thái: trạng thái thật nằm ở [`../status.json`](../status.json), do `scripts/standards-gate.py run` đúc ra. Một ô `[x]` không làm tầng đóng; chỉ report `state = closed` mới làm được.

## Quy tắc dùng chung

1. Đọc [`../README.md`](../README.md) trước. Checklist này chỉ là bản chi tiết của §5–§6.
2. Tầng `Tn` chỉ bắt đầu khi `T(n-1)` là `closed` **trên cùng commit code**. Commit metadata không đổi commit code; commit chạm file ngoài `docs/standards/` thì đổi. `plan` là cổng kiểm tra, không phải gợi ý.
3. Chạy `python3 scripts/standards-gate.py check` trước mỗi tầng.
4. Không sửa `status.json`, không xoá report, không đổi ngưỡng để qua cổng.
5. Đóng tầng = report `state = closed`, `dirty = false`, không có gate `skipped_external`, digest khớp, `check` xanh.
6. Commit bằng chứng là commit metadata: mọi file dưới `docs/standards/` trừ `tiers.v1.json`. Runner miễn trừ phần này khi xét `dirty`; `tiers.v1.json` và mọi thay đổi code khác vẫn làm kết quả `provisional`.
7. Gate external (WPT, Chromium, fuzz soak, nightly) phải chạy thật để `closed`. `--skip-external` chỉ tạo `provisional`.
8. Fail thì đọc log, tách lỗi môi trường khỏi lỗi code, sửa rồi chạy lại từ đầu. Không retry mù, không tắt test, không nới ngưỡng.
9. Không chạy `go test`, build, parity hay benchmark khác song song với gate, và không sửa runner/manifest/source trong lúc gate chạy. Một số test có ngưỡng thời gian thật; tải nền tạo timeout giả, và file nửa cập nhật tạo lỗi giả.

## Bảng tầng

| Tầng | Checklist | Gate external | Chặn hiện tại |
| --- | --- | --- | --- |
| T0 | [`T0.md`](T0.md) | không | Cây code còn thay đổi chưa commit |
| T1 | [`T1.md`](T1.md) | WPT document subset | T0 chưa `closed` |
| T2 | [`T2.md`](T2.md) | WPT CSS, `make parity` | T1 chưa `closed` |
| T3 | [`T3.md`](T3.md) | WPT scripting subset | T2 chưa `closed` |
| T4 | [`T4.md`](T4.md) | không | T3 chưa `closed` |
| T5 | [`T5.md`](T5.md) | `make parity` | T4 chưa `closed` |
| T6 | [`T6.md`](T6.md) | không | T5 chưa `closed` |
| T7 | [`T7.md`](T7.md) | fuzz soak 300s | T6 chưa `closed` |
| T8 | [`T8.md`](T8.md) | parity, nightly, CUA | T0–T7 chưa `closed` |

## Thứ tự làm thực tế

```text
commit code sạch
  → T0 (≈5 phút, local)
  → T1 (WPT document: cần mạng, 10–30 phút)
  → T2 (WPT CSS + parity: cần mạng + Chromium)
  → T3 (WPT scripting)
  → T4 (local)
  → T5 (parity + goldens)
  → T6 (local)
  → T7 (fuzz soak + local)
  → T8 (release + CUA ký tay)
```

Có thể commit metadata sau mỗi tầng: `commit` trong report là commit code, nên không đổi khi chỉ thêm status/report. Cách gọn nhất vẫn là chạy liên tiếp rồi commit một lần, nhưng không bắt buộc.
