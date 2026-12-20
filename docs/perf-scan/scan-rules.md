# Danh mục rule scan

Mỗi rule có: mẫu nhận diện (lệnh/chữ ký), bằng chứng tối thiểu để vào backlog, và lưu ý false-positive. Rule là điểm khởi đầu để truy vấn, không phải kết luận — finding luôn cần tái hiện theo chuẩn trong `flow.md`.

## Nhóm A — Perf đường nóng (per-frame / per-event)

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| A1: Walk toàn DOM trong đường đọc style/geometry | `grep -rn '\\.Walk(' internal/js internal/engine` rồi truy ngược caller tới `getComputedStyle`/`getBoundingClientRect`/observer | Profile leaf (`sample`) hoặc đếm số lần walk/frame trên trang thật |
| A2: Không cache dù đã có revision/key | hàm build snapshot tốn kém được gọi trước khi so revision, hoặc so key sau khi đã tính | Đo thời gian hàm qua hai lần gọi liên tiếp không đổi dữ liệu |
| A3: Re-parse / re-resolve toàn bộ trong đường refresh | `ParseWithOptions`, `ResolveViewport`, `NewResolver` xuất hiện trong hàm refresh/restyle/sửa-node | Đếm bằng counter sẵn có (style passes/layout builds) tăng theo một thao tác nhỏ |
| A4: Bản sao của cùng một thân hàm ở nhiều nơi | diff hai hàm refresh gần như giống hệt | Trích hai vị trí + liệt kê phần khác biệt duy nhất |
| A5: Việc đồng bộ chặn UI thread | fetch/decode/layout nặng gọi thẳng trong frame/event handler thay vì worker có budget | Wall time của frame/handeld đo bằng gate report hoặc timestamp |

## Nhóm B — Layout/render correctness trên trang thật

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| B1: Extent lấy từ painted list thay vì layout | layer bounds suy từ display list trong loader/scheduler | Fixture: block cuối không paint nhưng vẫn có chiều cao; scroll tới được đáy như Chromium hay không |
| B2: Intrinsic sizing lệch (flex/grid/table/abspos) | item bị ép/tràn, wrap giữa cụm từ khi đối chiếu PNG Chromium | PNG Goosie vs Chromium cùng URL/viewport + vị trí box đo bằng dump-layout |
| B3: Inline spacing/overlap | chữ/link dính hoặc đè nhau trong PNG dù HTML có khoảng trắng/phân cách | PNG + đoạn HTML thu nhỏ tái hiện overlap |
| B4: Claim "closed" nhưng triệu chứng còn | mục đã đóng trong defect registry có cùng mô tả triệu chứng | Chụp lại cùng URL hôm nay; ghi rõ phần nào khớp/mô tả cũ |

## Nhóm C — JS/DOM forcing layout & observer

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| C1: Geometry read ép tính style cho ancestor/descendant | `computedStyleProvider` được gọi trong hàm tính rect, vòng ancestor không memo | Chuỗi caller từ API JS tới full walk, kèm profile |
| C2: Observer/timer/RAF tự kích hoạt lại vô hạn | `schedule*Check` được gọi cuối mỗi `Reflow`, callback lại mutate DOM | Đếm số lần delivery qua thời gian; trạng thái settle không đạt |
| C3: Lock giữ qua callback của trang | mutex bao toàn thân hàm mà cuối hàm dispatch JS/page callback | Kiểm chứng bằng tên khai báo + đường gọi ngược vào cùng mutex (tiền lệ deadlock trong defect registry) |

## Nhóm D — CPU / bộ nhớ / raster

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| D1: Cache không có trần hoặc trần không được dùng | bitmap/tile/image cache tạo mới mỗi frame thay vì tái sử dụng theo budget | RSS của một trang (`time -l`, `footprint` khi có sẵn) |
| D2: Decode/vẽ lại toàn bộ khi chỉ phần nhỏ đổi | damage rect rỗng nhưng vẫn rasterize; tile reused = 0 khi scroll nhỏ | Số tiles rasterized vs reused trong gate report |
| D3: Allocation theo số node trên mỗi thao tác nhỏ | bench `BenchmarkDocumentLoad`/`BenchmarkMutationRestyle` lệch xa fence | Chạy bench/alloc fence hiện có, ghi số trước khi suy luận |

## Nhóm E — Code xấu chung (không chỉ perf)

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| E1: Tên hàm nói sai hành vi | hàm nhận node/subtree nhưng thân làm toàn trang (hoặc ngược lại) | Đọc thân hàm + ví dụ đếm được |
| E2: Trùng lặp thân hàm dài | hai hàm > 20 dòng gần như giống hệt | Diff tóm tắt |
| E3: Lỗi bị nuốt lặng | đường lỗi exit 0 / stderr trống / PNG trống không lý do | Chạy URL/fixture cụ thể, ghi exit code + stderr |
| E4: Dead code / nhánh không tới được | symbol không caller ngoài test đã cũ | `grep` caller toàn repo (codegraph chỉ là gợi ý, phải verify) |
| E5: Magic number không tên trong đường nóng | hằng số thời gian/kích thước/budget viết trực tiếp | Vị trí + giá trị; chỉ vào backlog khi nó che giấu một ngân sách quan trọng |
| E6: Comment-như-code hoặc docs chỉ sai lệch | tuyên bố trong docs về hành vi không còn khớp code đo được | Trích tuyên bố + số đo ngược lại |

## Nhóm F — Test, gate và docs drift

| ID | Mẫu nhận diện | Bằng chứng tối thiểu |
| --- | --- | --- |
| F1: Gate đo counter thay cho trải nghiệm thật | suite xanh trên fixture nhỏ nhưng trang thật chậm/vỡ | Ví dụ trang thật đã đo + tên test đo counter tương ứng |
| F2: Fixture không chứa hình dạng của trang thật | corpus thiếu subtree/pattern của site sống (header, infobox, observer dày) | Nêu pattern thiếu, dẫn URL sống |
| F3: Registry lệch trạng thái | defect đóng nhưng triệu chứng còn, hoặc mở nhưng đã hết | Tái hiện hôm nay như B4; không tự sửa registry trong phase này nếu chưa có lệnh đo chốt |
| F4: Tool index không đáng tin | codegraph/tool trả symbol không tồn tại trong tree | Kiểm chứng bằng `grep`/đọc file; ghi vào báo cáo để agent sau không lặp lại |

## Lệnh nền dùng cho mọi lát

```sh
go vet -all ./...
go test -count=1 ./internal/archtest/
go test -count=1 -run '<Test>' ./<pkg>     # khi có test liên quan
grep -rn '<pattern>' internal/ cmd/ test/ # mọi kết luận phải verify lại bằng mắt
```

Không tự thêm tool ngoài (staticcheck, linter mới…) vào phase này; thiếu tool thì ghi vào backlog như finding của nhóm F, kèm lý do.
