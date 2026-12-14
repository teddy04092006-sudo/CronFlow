package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var tplRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Scope giữ đầu ra của các node đã chạy để phân giải biến template
// dạng {{node_1.output.price}}.
type Scope struct {
	Outputs   map[string]any
	TriggerID string
	Vars      map[string]any
}

func splitPath(expr string) []string {
	expr = strings.NewReplacer("[", ".", "]", "").Replace(expr)
	var out []string
	for _, p := range strings.Split(expr, ".") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func walk(cur any, keys []string) any {
	for _, k := range keys {
		switch v := cur.(type) {
		case map[string]any:
			x, ok := v[k]
			if !ok && k == "length" {
				return float64(len(v))
			}
			cur = x
		case []any:
			if k == "length" {
				return float64(len(v))
			}
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			cur = v[i]
		default:
			return nil
		}
	}
	return cur
}

func (s *Scope) lookup(expr string) any {
	parts := splitPath(expr)
	if len(parts) == 0 {
		return nil
	}
	head, rest := parts[0], parts[1:]
	skipOutput := func() {
		if len(rest) > 0 && rest[0] == "output" {
			rest = rest[1:]
		}
	}
	if v, ok := s.Outputs[head]; ok {
		skipOutput()
		return walk(v, rest)
	}
	if head == "trigger" && s.TriggerID != "" {
		skipOutput()
		return walk(s.Outputs[s.TriggerID], rest)
	}
	if v, ok := s.Vars[head]; ok {
		return walk(v, rest)
	}
	return nil
}

// Stringify chuyển giá trị bất kỳ thành chuỗi hiển thị.
func Stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// Resolve thay thế mọi {{...}} trong cấu trúc dữ liệu. Nếu cả chuỗi chỉ là
// một template duy nhất thì giữ nguyên kiểu dữ liệu gốc (số, bool, object...).
func Resolve(v any, s *Scope) any {
	switch x := v.(type) {
	case string:
		return resolveString(x, s)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = Resolve(val, s)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Resolve(val, s)
		}
		return out
	}
	return v
}

func resolveString(str string, s *Scope) any {
	locs := tplRe.FindAllStringSubmatchIndex(str, -1)
	if len(locs) == 0 {
		return str
	}
	if len(locs) == 1 && strings.TrimSpace(str) == str[locs[0][0]:locs[0][1]] {
		return s.lookup(str[locs[0][2]:locs[0][3]])
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		b.WriteString(str[last:l[0]])
		b.WriteString(Stringify(s.lookup(str[l[2]:l[3]])))
		last = l[1]
	}
	b.WriteString(str[last:])
	return b.String()
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}
