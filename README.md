# NetSentinel

> **Disclaimer / Miễn trừ trách nhiệm:** Only scan systems you own or are authorized to test. Chỉ quét hệ thống bạn sở hữu hoặc được phép; người dùng tự chịu trách nhiệm.

**EN:** Single-file Windows web security checker: headers, cookies, TLS, common ports, exposed files, subdomains, scoring, history, JSON/HTML export.

**VI:** Công cụ một file .exe kiểm tra header, cookie, TLS, cổng phổ biến, file lộ, subdomain; chấm điểm, lưu lịch sử, xuất báo cáo.

## Download / Tải về
Get `NetSentinel.exe` from **GitHub → Releases → Latest → Assets** and double-click. Tải file trong mục Releases rồi click đúp. UI: `http://localhost:8080` (another port if busy / đổi cổng nếu 8080 bận). Internet is required for Tailwind and Chart.js CDN / cần Internet.

## Build
Go 1.22+: run `build.bat`. SQLite: `ncruces/go-sqlite3` (no CGO).

## Architecture / Kiến trúc
```mermaid
flowchart LR
  UI[Web UI] <-->|WebSocket| S[Fiber] --> E[Scan engine] --> H[Headers + TLS]
  H --> P[Port pool x5] --> F[Path pool x3] --> D[DNS pool x6]
  D --> R[Score] --> DB[(SQLite)]
```
Stages run in order, each with its own worker pool / Các bước chạy lần lượt, mỗi bước có worker pool riêng.

## Score / Chấm điểm
100 − Critical 30, High 15, Medium 8, Low 3, Info 0. A+ ≥95, A ≥85, B ≥70, C ≥55, D ≥40, F <40.

## Limits / Hạn chế
Basic heuristic checks; CDNs/proxies may affect results. Kiểm tra cơ bản, không thay thế pentest.
