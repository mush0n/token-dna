# TokenDNA

**Khi bán 100 token, 30 token chuyển đến địa chỉ chết bị trừ từ ví nào?**

Đó là câu hỏi khởi đầu từ cơ chế kiểu MEMEBTC trong bản thiết kế. Hai đoạn code có thể cùng ghi có 30 token cho địa chỉ chết và gọi `sync()`. Muốn phân biệt chúng, cần lần theo số dư bị trừ và thứ tự cập nhật pool.

Ví dụ dưới đây dùng [mẫu Solidity tự viết](fixtures/Pool.sol). Chưa có source gốc hoặc địa chỉ triển khai để kiểm chứng MEMEBTC. Các con số minh họa một nhánh kế toán, giả định đủ số dư và pool V2 hoạt động đúng.

```mermaid
sequenceDiagram
    participant S as Người bán
    participant T as Sổ số dư token
    participant P as Pool V2
    participant D as Địa chỉ chết
    S->>T: Chuyển 100 đến pool
    Note over T,P: Số dư token của pool ban đầu là 1.000
    T->>T: Trừ của pool 100 × 3000 / 10000 = 30
    T->>D: Ghi có 30
    T->>P: sync()
    Note over T,P: Dự trữ phía token ghi nhận 970
    T->>T: Trừ 100 từ ví người bán
    T->>P: Ghi có 100 vào số dư pool
    Note over T,P: Số dư 1.070 trước bước swap
```

| Mẫu | Ví bị trừ 30 | Số dư pool lúc sync | Sau khi nhận 100 | Kết quả |
|---|---|---:|---:|---|
| [Pool](fixtures/Pool.sol) | Pool | 970 | 1.070 | DETECTED |
| [Wallet](fixtures/Wallet.sol) | Người bán, ngoài 100 đã chuyển | 1.000 | 1.100 | UNKNOWN |
| [Plain](fixtures/Plain.sol) | Không có | Không gọi | 1.100 | UNKNOWN |

Trong các mẫu này, burn nghĩa là chuyển đến địa chỉ chết. Code không cập nhật tổng cung.

## Kiến trúc đang chạy

```mermaid
flowchart TD
    A[CLI · file Solidity] --> C
    B[POST /v1/scans · source thô] --> C
    C[Go · giới hạn 256 KiB và băm SHA-256] --> D[Node.js · tiến trình riêng tối đa 12 giây]
    D --> E[solc-js 0.8.39 · AST và ID khai báo]
    E --> F[TypeScript · tìm ledger qua balanceOf]
    F --> G[Theo transfer vào hàm nội bộ và ánh xạ tham số]
    G --> H[JSON facts · phép ghi, lượng, sync, dòng và đường gọi]
    H --> I{Go · khớp thứ tự và lượng?}
    I -->|Có| J[DETECTED · tỷ lệ trong code]
    I -->|Không| K[UNKNOWN]
    E -->|Lỗi hoặc ngoài phạm vi| K
    J --> L[Báo cáo JSON · activation UNKNOWN]
    K --> L
```

[Go](main.go) kiểm tra đúng chuỗi điều kiện người nhận bằng biến địa chỉ → trừ người nhận → cộng địa chỉ chết cùng lượng → sync người nhận → trừ người gửi → cộng người nhận. [Extractor](analyzer.mts) theo ID khai báo nên đổi tên helper và biến vẫn giữ kết quả. Trong báo cáo, `Path: [10,12]` dẫn từ nhánh dòng 10 đến lời gọi dòng 12, `Line: 19` là phép trừ trong helper. `Src` lưu offset byte, độ dài và chỉ số file.

## Bản đồ tính năng

Xanh là phần đã chạy cục bộ. Xám là các bước dự kiến trong blueprint.

```mermaid
flowchart LR
    subgraph Input[Thu thập]
      A[Source local]
      B[Địa chỉ BSC] --> C[Source verified và bytecode tại block cố định]
    end
    subgraph Analysis[Phân tích]
      D[AST và đường gọi] --> E[Pool burn]
      D --> F[Thuế, giới hạn bán, quyền quản trị và các rule khác]
      C --> G[Xác minh V2 pair và snapshot]
      G --> H[Anvil fork và trace]
    end
    A --> D
    C --> D
    E --> I[JSON kèm bằng chứng]
    I --> J[Fingerprint và so sánh họ token]
    F --> J
    H --> J
    J --> K[PostgreSQL · lịch sử scan]
    L[PairCreated và reorg] --> M[Hàng đợi và worker]
    M --> B
    K --> N[Dashboard và watchlist]
    N --> O[Cảnh báo thay đổi qua SSE hoặc webhook]
    classDef live fill:#bbf7d0,stroke:#15803d,color:#052e16
    classDef future fill:#e2e8f0,stroke:#64748b,color:#0f172a
    class A,D,E,I live
    class B,C,F,G,H,J,K,L,M,N,O future
```

## Chạy thử

Go 1.23+ và Node.js 22.18+ hoặc 24. Chạy từ thư mục gốc. Nếu máy có GOROOT trỏ đến bản Go cũ, chạy `unset GOROOT` trong shell hiện tại.

```sh
npm ci --ignore-scripts
go test -count=1 ./...
go run . fixtures/Pool.sol
go run . serve
```

Từ terminal khác trong repo

```sh
curl -H 'Content-Type: application/octet-stream' \
  --data-binary @fixtures/Wallet.sol http://127.0.0.1:18761/v1/scans
```

## Phạm vi bản đầu

Chỉ dùng với source local tin cậy. API xử lý một yêu cầu mỗi lần trên loopback. Tiến trình Node có giới hạn heap nhưng chưa có sandbox hệ điều hành.

Rule giả định địa chỉ được so sánh và gọi sync là ứng viên pool. Chưa xác minh factory, khả năng chạy nhánh hay giao dịch thực tế. Chỉ hỗ trợ dạng transfer đơn giản trong một contract, một nhánh bán và tỷ lệ hằng số. Chưa hỗ trợ transferFrom, import, kế thừa, modifier, proxy hoặc phân tích đầy đủ luồng điều khiển. Có thể nhận nhầm hợp đồng giả lập pool hoặc bỏ sót biến thể khác. UNKNOWN cũng bao gồm trường hợp không khớp mẫu. Không dùng kết quả để kết luận an toàn.
