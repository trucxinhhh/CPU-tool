# CPU-tool

Thanh nhỏ luôn nằm trên cùng màn hình Windows, cho biết RAM, ổ cứng và 2 app đang dùng nhiều RAM nhất.

## Chạy

Cần Windows 10 (1607 trở lên) hoặc Windows 11, bản 64-bit. Không phải cài gì thêm.

1. Mở `CPU-tool.exe`. Lần đầu, cửa sổ Cài đặt sẽ tự mở.
2. File chưa có chữ ký số nên Windows có thể hiện "Windows protected your PC". Bấm **More info**, rồi **Run anyway**.
3. Muốn mở lại Cài đặt: bấm biểu tượng CPU-tool cạnh đồng hồ, hoặc mở file lần nữa. Bấm chuột phải vào biểu tượng để ẩn thanh hoặc thoát.

## Các con số

- **RAM**: phần đang dùng trên tổng số Windows dùng được.
- **Ổ cứng**: phần trăm đã đầy và dung lượng còn trống. Có thể bật thêm mức bận đọc/ghi.
- **App**: cộng mọi tiến trình của cùng một app (Chrome có thể có vài chục), theo private working set, tức cột Memory trong Task Manager. Các tiến trình nền của Windows như `svchost` không được tính là app.
- Số RAM chuyển vàng từ 80%, đỏ từ 90%. Ổ cứng chuyển vàng từ 90%, đỏ từ 95%.

## Giải phóng RAM

| Tính năng | Thực sự làm gì |
| --- | --- |
| Đóng ứng dụng | Giống bấm nút X, app vẫn hỏi lưu file. RAM được trả lại thật. |
| Buộc tắt | Tắt ngay, mất phần chưa lưu. Dành cho app bị treo. |
| Thu gọn app chạy nền | Đẩy phần nhớ ít dùng của app nền ra khỏi RAM. Con số giảm tạm thời rồi tăng lại, app có thể chậm vài giây. |
| App tự chạy khi bật máy | Mở trang Startup của Windows để tắt bớt app. |
| Báo khi RAM gần đầy | Thông báo khi RAM vượt ngưỡng liên tục 10 giây, tối đa 15 phút một lần. |

App của Windows (File Explorer, Defender...) không đóng được từ đây.

## Mở cùng Windows

Windows cố ý chạy chậm các app khởi động, có khi gần một phút sau khi vào màn hình chính. Khi bạn bật **Mở CPU-tool cùng Windows**, app tạo thêm một tác vụ đăng nhập trong Task Scheduler để mở ngay. Tắt công tắc này thì tác vụ bị xoá. Tắt CPU-tool trong trang Startup của Windows cũng có tác dụng.

## Cập nhật

Mỗi ngày app hỏi GitHub Releases của repo này một lần. Khi có bản mới, popup hiện ở góc phải dưới màn hình. Bấm **OK, cập nhật** thì app tải bản mới, kiểm tra SHA-256, thay đúng file đang dùng rồi tự mở lại. Tắt việc tự kiểm tra trong Cài đặt, mục **Cảnh báo, khởi động**.

Phát hành bản mới: sửa `VERSION`, thêm mục cùng số vào `CHANGELOG.md` (các dòng `- ` sẽ hiện trong popup), rồi đưa lên nhánh mặc định. GitHub Actions kiểm tra và tạo release.

## Giới hạn

- Game chạy toàn màn hình độc quyền (exclusive fullscreen) vẫn che được thanh. Chế độ borderless thì không.
- App chạy bằng quyền quản trị không đóng được, trừ khi CPU-tool cũng chạy bằng quyền đó.

## Build

Cần Go (phiên bản trong `go.mod`), build được từ mọi hệ điều hành:

```
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o CPU-tool.exe .
```

Icon và manifest nằm trong `winres/`. Khi đổi, chạy `go-winres make --arch amd64` ([go-winres](https://github.com/tc-hib/go-winres)).

`ci/smoke.ps1` chạy file exe thật trên Windows trong GitHub Actions, kiểm tra thanh nằm trên cửa sổ khác, chuột bấm xuyên qua, và chụp màn hình.
