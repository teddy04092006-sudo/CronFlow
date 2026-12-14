package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTPClient dùng chung cho HttpRequestNode và AlertNode.
var HTTPClient = &http.Client{}

const maxBody = 2 << 20 // 2 MB

func cfgStr(m map[string]any, k, def string) string {
	if v, ok := m[k]; ok && v != nil {
		if s := strings.TrimSpace(Stringify(v)); s != "" {
			return s
		}
	}
	return def
}

func cfgNum(m map[string]any, k string, def float64) float64 {
	if f, ok := toFloat(m[k]); ok {
		return f
	}
	return def
}

func cfgBool(m map[string]any, k string) bool {
	switch v := m[k].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	}
	return false
}

// prepare sao chép config, parse các khóa JSON-dạng-chuỗi rồi phân giải template.
func prepare(cfg map[string]any, sc *Scope, jsonKeys ...string) (map[string]any, error) {
	cp := make(map[string]any, len(cfg))
	for k, v := range cfg {
		cp[k] = v
	}
	for _, k := range jsonKeys {
		if s, ok := cp[k].(string); ok {
			if strings.TrimSpace(s) == "" {
				delete(cp, k)
				continue
			}
			var parsed any
			if err := json.Unmarshal([]byte(s), &parsed); err != nil {
				return nil, fmt.Errorf("trường %q không phải JSON hợp lệ: %v", k, err)
			}
			cp[k] = parsed
		}
	}
	return Resolve(cp, sc).(map[string]any), nil
}

type nodeOut struct {
	Input  any
	Output any
	Branch string
}

func runTrigger(n Node, trig TriggerInfo, now time.Time) nodeOut {
	mode := cfgStr(n.Config, "mode", "manual")
	out := map[string]any{"kind": trig.Kind, "firedAt": now.Format(time.RFC3339)}
	for k, v := range trig.Payload {
		out[k] = v
	}
	// Bấm Run Now trên Trigger webhook: dùng dữ liệu mẫu (nếu có) thay cho payload thật.
	if trig.Kind == "manual" && mode == "webhook" {
		var body any
		switch s := n.Config["sample"].(type) {
		case string:
			if strings.TrimSpace(s) != "" && json.Unmarshal([]byte(s), &body) != nil {
				body = s
			}
		case nil:
		default:
			body = s
		}
		out["method"], out["body"] = "POST", body
		out["headers"], out["query"], out["sample"] = map[string]any{}, map[string]any{}, true
	}
	return nodeOut{Input: map[string]any{"kind": trig.Kind, "mode": mode}, Output: out}
}

func runCondition(n Node, sc *Scope) (nodeOut, error) {
	cfg, err := prepare(n.Config, sc)
	if err != nil {
		return nodeOut{}, err
	}
	left, right := cfg["left"], cfg["right"]
	op := cfgStr(cfg, "operator", "==")
	in := map[string]any{"left": left, "operator": op, "right": right}
	res, err := Compare(left, op, right)
	if err != nil {
		return nodeOut{Input: in}, err
	}
	branch := "false"
	if res {
		branch = "true"
	}
	return nodeOut{Input: in, Output: map[string]any{"result": res, "branch": branch}, Branch: branch}, nil
}

// Compare đánh giá biểu thức: > < >= <= == != contains not_contains.
func Compare(l any, op string, r any) (bool, error) {
	switch op {
	case ">", "<", ">=", "<=":
		a, ok1 := toFloat(l)
		b, ok2 := toFloat(r)
		if !ok1 || !ok2 {
			return false, fmt.Errorf("không thể so sánh số: %q %s %q", Stringify(l), op, Stringify(r))
		}
		switch op {
		case ">":
			return a > b, nil
		case "<":
			return a < b, nil
		case ">=":
			return a >= b, nil
		}
		return a <= b, nil
	case "==", "!=":
		eq := false
		if a, ok1 := toFloat(l); ok1 {
			if b, ok2 := toFloat(r); ok2 {
				eq = a == b
				goto done
			}
		}
		eq = Stringify(l) == Stringify(r)
	done:
		if op == "!=" {
			return !eq, nil
		}
		return eq, nil
	case "contains", "not_contains":
		has := false
		if arr, ok := l.([]any); ok {
			for _, it := range arr {
				if Stringify(it) == Stringify(r) {
					has = true
					break
				}
			}
		} else {
			has = strings.Contains(Stringify(l), Stringify(r))
		}
		if op == "not_contains" {
			return !has, nil
		}
		return has, nil
	}
	return false, fmt.Errorf("toán tử không hỗ trợ: %q", op)
}

func runTransform(n Node, sc *Scope) (nodeOut, error) {
	cfg, err := prepare(n.Config, sc, "mapping")
	if err != nil {
		return nodeOut{}, err
	}
	m, ok := cfg["mapping"]
	if !ok || m == nil {
		return nodeOut{Input: cfg}, errors.New("chưa cấu hình mapping cho TransformNode")
	}
	return nodeOut{Input: map[string]any{"mapping": m}, Output: m}, nil
}

func runAlert(ctx context.Context, n Node, sc *Scope, wfName string) (nodeOut, error) {
	cfg, err := prepare(n.Config, sc)
	if err != nil {
		return nodeOut{}, err
	}
	level := cfgStr(cfg, "level", "warning")
	msg := cfgStr(cfg, "message", "(không có nội dung)")
	channel := cfgStr(cfg, "channel", "log")
	in := map[string]any{"level": level, "message": msg, "channel": channel}
	out := map[string]any{"alerted": true, "level": level, "message": msg, "channel": channel, "delivered": channel == "log"}

	text := fmt.Sprintf("[%s] %s: %s", strings.ToUpper(level), wfName, msg)
	var target string
	var payload any
	switch channel {
	case "discord":
		target = cfgStr(cfg, "webhookUrl", "")
		payload = map[string]any{"content": text}
	case "telegram":
		token, chat := cfgStr(cfg, "telegramToken", ""), cfgStr(cfg, "chatId", "")
		if token == "" || chat == "" {
			out["deliveryError"] = "thiếu telegramToken hoặc chatId"
		} else {
			target = "https://api.telegram.org/bot" + token + "/sendMessage"
			payload = map[string]any{"chat_id": chat, "text": text}
		}
	case "webhook":
		target = cfgStr(cfg, "webhookUrl", "")
		payload = map[string]any{"level": level, "message": msg, "workflow": wfName, "at": time.Now().Format(time.RFC3339)}
	}
	if channel != "log" && target == "" && out["deliveryError"] == nil {
		out["deliveryError"] = "chưa cấu hình URL webhook"
	}
	if target != "" {
		b, _ := json.Marshal(payload)
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(rctx, http.MethodPost, target, bytes.NewReader(b))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			var resp *http.Response
			if resp, err = HTTPClient.Do(req); err == nil {
				io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
				resp.Body.Close()
				if resp.StatusCode >= 400 {
					err = fmt.Errorf("HTTP %d", resp.StatusCode)
				}
			}
		}
		if err != nil {
			// Không làm hỏng workflow chỉ vì gửi cảnh báo thất bại; ghi lại lỗi để xem trong log.
			out["delivered"] = false
			out["deliveryError"] = sanitizeErr(err, cfgStr(cfg, "telegramToken", ""))
		} else {
			out["delivered"] = true
		}
	}
	return nodeOut{Input: in, Output: out}, nil
}

func sanitizeErr(err error, secret string) string {
	s := err.Error()
	if secret != "" {
		s = strings.ReplaceAll(s, secret, "***")
	}
	return s
}

// RetryBase là thời gian chờ ban đầu của Exponential Backoff (1s, 2s, 4s...).
var RetryBase = time.Second

func runHTTP(ctx context.Context, n Node, sc *Scope) (nodeOut, error) {
	cfg, err := prepare(n.Config, sc, "headers")
	if err != nil {
		return nodeOut{}, err
	}
	method := strings.ToUpper(cfgStr(cfg, "method", "GET"))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
	default:
		return nodeOut{}, fmt.Errorf("phương thức HTTP không hỗ trợ: %s", method)
	}
	rawURL := cfgStr(cfg, "url", "")
	u, perr := url.Parse(rawURL)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nodeOut{Input: map[string]any{"method": method, "url": rawURL}}, fmt.Errorf("URL không hợp lệ: %q", rawURL)
	}
	headers := map[string]string{}
	if h, ok := cfg["headers"].(map[string]any); ok {
		for k, v := range h {
			headers[k] = Stringify(v)
		}
	}
	var body []byte
	switch b := cfg["body"].(type) {
	case nil:
	case string:
		body = []byte(b)
	default:
		body, _ = json.Marshal(b)
	}
	if method == "GET" || method == "HEAD" {
		body = nil
	}
	hasCT := false
	for k := range headers {
		if strings.EqualFold(k, "content-type") {
			hasCT = true
		}
	}
	if len(body) > 0 && !hasCT {
		if json.Valid(body) {
			headers["Content-Type"] = "application/json"
		} else {
			headers["Content-Type"] = "text/plain; charset=utf-8"
		}
	}
	timeout := time.Duration(cfgNum(cfg, "timeoutSec", 15) * float64(time.Second))
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	retries := int(cfgNum(cfg, "retries", 3))
	if retries < 0 {
		retries = 0
	}
	if retries > 6 {
		retries = 6
	}
	continueOnErr := cfgBool(cfg, "continueOnError")
	in := map[string]any{"method": method, "url": rawURL, "headers": headers, "retries": retries}
	if len(body) > 0 {
		in["body"] = string(body)
	}

	var lastErr error
	var lastOut map[string]any
	attempts := retries + 1
	for i := 0; i < attempts; i++ {
		if i > 0 {
			delay := RetryBase << (i - 1)
			select {
			case <-ctx.Done():
				return nodeOut{Input: in}, ctx.Err()
			case <-time.After(delay):
			}
		}
		out, status, err := doOnce(ctx, method, rawURL, headers, body, timeout)
		if err != nil {
			lastErr = err
			lastOut = nil
			continue
		}
		out["attempts"] = i + 1
		lastOut = out
		if status >= 500 {
			lastErr = fmt.Errorf("máy chủ trả về HTTP %d", status)
			continue
		}
		return nodeOut{Input: in, Output: out}, nil
	}
	if continueOnErr {
		if lastOut != nil {
			lastOut["error"] = lastErr.Error()
			lastOut["attempts"] = attempts
			return nodeOut{Input: in, Output: lastOut}, nil
		}
		return nodeOut{Input: in, Output: map[string]any{"status": 0, "ok": false, "error": lastErr.Error(), "attempts": attempts, "body": nil}}, nil
	}
	err2 := fmt.Errorf("thất bại sau %d lần thử: %v", attempts, lastErr)
	if lastOut != nil {
		return nodeOut{Input: in, Output: lastOut}, err2
	}
	return nodeOut{Input: in}, err2
}

func doOnce(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, timeout time.Duration) (map[string]any, int, error) {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "CronFlow/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, 0, err
	}
	var parsed any
	if json.Unmarshal(data, &parsed) != nil {
		parsed = string(data)
	}
	return map[string]any{
		"status":      resp.StatusCode,
		"ok":          resp.StatusCode >= 200 && resp.StatusCode < 300,
		"durationMs":  time.Since(start).Milliseconds(),
		"contentType": resp.Header.Get("Content-Type"),
		"body":        parsed,
	}, resp.StatusCode, nil
}
