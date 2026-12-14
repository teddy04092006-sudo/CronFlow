# CronFlow

**EN:** A single-executable visual DAG workflow engine for Windows. Design workflows on a drag-and-drop canvas, schedule them with Cron, trigger them by webhook, and watch every node run live over WebSocket. One `CronFlow.exe`, no Docker, no CGO, no external files.

**VI:** Hệ thống thiết kế và điều phối tự động hóa quy trình dạng đồ thị DAG, đóng gói thành **một file `.exe`** chạy trực tiếp trên Windows (không Docker, không CGO). Kéo thả node, nối dây, đặt lịch Cron, nhận Webhook và xem trạng thái từng node đổi màu theo thời gian thực.

## Chạy ngay / Quick start

1. Tải `CronFlow.exe`, đặt vào một thư mục bất kỳ, bấm đúp.
2. Trình duyệt tự mở `http://localhost:8080` (nếu cổng bận sẽ thử 8081…8090).
3. Lần đầu chạy, file `cronflow.db` được tạo cạnh file `.exe` cùng 3 workflow mẫu.

Tùy chọn: `CronFlow.exe -port 9000 -db D:\data\cf.db -no-browser -host 0.0.0.0`
(`-host 0.0.0.0` cho phép máy khác gọi webhook; giao diện không có đăng nhập nên chỉ mở khi mạng tin cậy).

## Kiến trúc / Architecture

```
CronFlow.exe
├─ Go HTTP server (chi)  ── REST /api, POST /webhook/{id}, GET /ws
├─ Embedded UI (go:embed web/*)  ── HTML + CSS + JS, SVG canvas
├─ Scheduler (robfig/cron v3, hỗ trợ giây)  ── nạp workflow ACTIVE
├─ DAG engine  ── cycle detection (DFS) + topological sort (Kahn)
└─ SQLite thuần Go  ── workflows, executions, node_logs, alerts
```

```mermaid
flowchart LR
  T[Trigger<br/>Cron / Manual / Webhook] --> V{Validate khi lưu<br/>DFS ba màu}
  V -- có chu trình --> X[Từ chối lưu]
  V -- DAG hợp lệ --> S[Topological Sort<br/>Kahn]
  S --> R[Chạy từng node theo thứ tự]
  R --> H[HttpRequest<br/>retry 3 lần, backoff 1s/2s/4s]
  R --> C{Condition}
  C -- Đúng --> A[Nhánh True]
  C -- Sai --> B[Nhánh False]
  R --> TR[Transform] --> AL[Alert<br/>Telegram / Discord]
  R --> L[(SQLite: node_logs)]
  R --> W((WebSocket)) --> UI[Canvas đổi màu<br/>vàng, xanh, đỏ]
```

```mermaid
graph TD
  subgraph Ví dụ DAG
    t[trigger_1] --> h[http_1] --> c{condition_1}
    c -- true --> tf[transform_1]
    c -- false --> al[alert_1]
  end
```

Node chỉ chạy khi có ít nhất một dây "sống" tới nó (nguồn thành công và đúng nhánh); các node còn lại được đánh dấu *skipped*.

## 5 loại node

| Node | Việc làm |
|---|---|
| Trigger | `cron` (6 trường có giây, hoặc 5 trường, hoặc `@every 5m`), `manual`, `webhook` |
| HTTP Request | GET/POST/PUT/PATCH/DELETE; lỗi mạng hoặc 5xx được thử lại 3 lần, chờ 1s, 2s, 4s |
| Condition | `>` `<` `>=` `<=` `==` `!=` `contains` `not_contains`, rẽ nhánh Đúng/Sai |
| Transform | Ánh xạ JSON đầu ra từ biến template |
| Alert | Ghi cảnh báo, tùy chọn gửi Telegram / Discord / webhook JSON |

Truyền dữ liệu bằng template: `{{http_1.output.body.rates.VND}}`, `{{trigger.output.body.total}}`, `{{now}}`, `{{base_url}}`. Một biến đứng một mình giữ nguyên kiểu số/object.

## Webhook

```bash
curl -X POST "http://localhost:8080/webhook/wf_order_webhook?wait=1" \
  -H "Content-Type: application/json" \
  -d '{"orderId":"DH001","customer":"An","total":7200000}'
```
Workflow phải ở trạng thái ACTIVE. Bỏ `?wait=1` để nhận phản hồi 202 ngay.

## Build từ mã nguồn

```bat
build.bat
```
hoặc `make build`. Yêu cầu Go 1.22+. Chạy `go test ./...` để kiểm thử engine.

**Về driver SQLite:** mặc định dùng `github.com/ncruces/go-sqlite3` (thuần Go, WebAssembly qua wazero, không CGO). Để dùng đúng `modernc.org/sqlite`:
```
go get modernc.org/sqlite
go build -tags modernc -o CronFlow.exe ./cmd/cronflow
```
Cả hai đều không cần CGO; `mattn/go-sqlite3` không được dùng. Các dòng `replace` trong `go.mod` chỉ cần khi môi trường không truy cập được proxy.golang.org, có thể xóa nếu build có Internet.

## REST API

`GET/POST /api/workflows` · `GET/PUT/DELETE /api/workflows/{id}` · `PUT /api/workflows/{id}/status` · `POST /api/workflows/{id}/run` · `GET /api/workflows/{id}/executions` · `GET /api/executions/{id}` · `GET /api/alerts` · `GET /ws`
