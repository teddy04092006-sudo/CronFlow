package storage

import "cronflow/internal/engine"

func nd(id, typ, name string, x, y float64, cfg map[string]any) engine.Node {
	return engine.Node{ID: id, Type: typ, Name: name, X: x, Y: y, Config: cfg}
}

func ed(src, dst, handle string) engine.Edge {
	id := "e_" + src + "_" + dst
	if handle != "" {
		id += "_" + handle
	}
	return engine.Edge{ID: id, Source: src, Target: dst, Handle: handle}
}

// SeedIfFirstRun nạp 3 workflow mẫu ở lần chạy đầu tiên.
func (s *Store) SeedIfFirstRun() error {
	if s.MetaGet("seeded") != "" {
		return nil
	}
	if n, err := s.CountWorkflows(); err != nil || n > 0 {
		return err
	}
	for _, w := range sampleWorkflows() {
		w := w
		if err := s.SaveWorkflow(&w); err != nil {
			return err
		}
	}
	return s.MetaSet("seeded", "1")
}

func sampleWorkflows() []engine.Workflow {
	health := engine.Workflow{
		ID: "wf_api_health", Name: "Kiểm tra sức khỏe API & Cảnh báo sập",
		Description: "Cứ 30 giây gọi thử một endpoint; nếu không trả về 200 thì bắn cảnh báo mức critical.",
		Status:      engine.StatusActive,
		Nodes: []engine.Node{
			nd("trigger_1", "trigger", "Mỗi 30 giây", 40, 150, map[string]any{"mode": "cron", "cron": "*/30 * * * * *"}),
			nd("http_1", "http", "Gọi /healthz", 300, 150, map[string]any{
				"method": "GET", "url": "{{base_url}}/healthz", "timeoutSec": 5, "retries": 3, "continueOnError": true}),
			nd("condition_1", "condition", "Status là 200?", 560, 150, map[string]any{
				"left": "{{http_1.output.status}}", "operator": "==", "right": "200"}),
			nd("transform_1", "transform", "Ghi nhận khỏe", 840, 60, map[string]any{"mapping": map[string]any{
				"state": "healthy", "latencyMs": "{{http_1.output.durationMs}}", "checkedAt": "{{now}}"}}),
			nd("alert_1", "alert", "Báo API sập", 840, 250, map[string]any{
				"level": "critical", "channel": "log",
				"message": "API không phản hồi đúng: status={{http_1.output.status}} {{http_1.output.error}}"}),
		},
		Edges: []engine.Edge{
			ed("trigger_1", "http_1", ""), ed("http_1", "condition_1", ""),
			ed("condition_1", "transform_1", "true"), ed("condition_1", "alert_1", "false"),
		},
	}
	fx := engine.Workflow{
		ID: "wf_usd_vnd", Name: "Theo dõi biến động tỷ giá USD/VND",
		Description: "Mỗi 10 phút lấy tỷ giá từ open.er-api.com, cảnh báo khi vượt ngưỡng (sửa ngưỡng trong node điều kiện).",
		Status:      engine.StatusActive,
		Nodes: []engine.Node{
			nd("trigger_1", "trigger", "Mỗi 10 phút", 40, 150, map[string]any{"mode": "cron", "cron": "0 */10 * * * *"}),
			nd("http_1", "http", "Lấy tỷ giá USD", 300, 150, map[string]any{
				"method": "GET", "url": "https://open.er-api.com/v6/latest/USD", "timeoutSec": 15, "retries": 3}),
			nd("transform_1", "transform", "Lọc tỷ giá VND", 560, 150, map[string]any{"mapping": map[string]any{
				"rate": "{{http_1.output.body.rates.VND}}", "updatedAt": "{{http_1.output.body.time_last_update_utc}}"}}),
			nd("condition_1", "condition", "Vượt ngưỡng 26.500?", 820, 150, map[string]any{
				"left": "{{transform_1.output.rate}}", "operator": ">", "right": "26500"}),
			nd("alert_1", "alert", "Cảnh báo tỷ giá cao", 1080, 150, map[string]any{
				"level": "warning", "channel": "log",
				"message": "USD/VND đang ở {{transform_1.output.rate}} (cập nhật {{transform_1.output.updatedAt}})"}),
		},
		Edges: []engine.Edge{
			ed("trigger_1", "http_1", ""), ed("http_1", "transform_1", ""),
			ed("transform_1", "condition_1", ""), ed("condition_1", "alert_1", "true"),
		},
	}
	orders := engine.Workflow{
		ID: "wf_order_webhook", Name: "Xử lý & phân loại đơn hàng từ Webhook",
		Description: "Nhận đơn qua POST /webhook/wf_order_webhook, chuẩn hóa dữ liệu rồi tách đơn giá trị cao (trên 5 triệu) khỏi đơn thường.",
		Status:      engine.StatusActive,
		Nodes: []engine.Node{
			nd("trigger_1", "trigger", "Nhận đơn (Webhook)", 40, 150, map[string]any{"mode": "webhook",
				"sample": map[string]any{"orderId": "DH-1001", "customer": "Nguyễn Văn An", "total": 7200000}}),
			nd("transform_1", "transform", "Chuẩn hóa đơn", 300, 150, map[string]any{"mapping": map[string]any{
				"orderId": "{{trigger_1.output.body.orderId}}", "customer": "{{trigger_1.output.body.customer}}",
				"total": "{{trigger_1.output.body.total}}", "receivedAt": "{{now}}"}}),
			nd("condition_1", "condition", "Đơn trên 5 triệu?", 560, 150, map[string]any{
				"left": "{{transform_1.output.total}}", "operator": ">", "right": "5000000"}),
			nd("alert_1", "alert", "Báo đơn giá trị cao", 840, 60, map[string]any{
				"level": "warning", "channel": "log",
				"message": "Đơn giá trị cao {{transform_1.output.orderId}} của {{transform_1.output.customer}}: {{transform_1.output.total}} đ"}),
			nd("transform_2", "transform", "Xếp hàng đơn thường", 840, 250, map[string]any{"mapping": map[string]any{
				"orderId": "{{transform_1.output.orderId}}", "queue": "standard"}}),
		},
		Edges: []engine.Edge{
			ed("trigger_1", "transform_1", ""), ed("transform_1", "condition_1", ""),
			ed("condition_1", "alert_1", "true"), ed("condition_1", "transform_2", "false"),
		},
	}
	return []engine.Workflow{health, fx, orders}
}
