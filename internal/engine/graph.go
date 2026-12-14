package engine

import (
	"errors"
	"fmt"
	"strings"
)

// CycleError được trả về khi đồ thị có vòng lặp khép kín.
type CycleError struct{ Path []string }

func (e *CycleError) Error() string {
	return "Phát hiện vòng lặp khép kín: " + strings.Join(e.Path, " → ")
}

// DetectCycle dùng DFS ba màu (trắng/xám/đen). Trả về đường đi của chu trình
// đầu tiên tìm thấy (node đầu trùng node cuối), hoặc nil nếu đồ thị không có chu trình.
func DetectCycle(nodes []Node, edges []Edge) []string {
	adj := map[string][]string{}
	for _, e := range edges {
		adj[e.Source] = append(adj[e.Source], e.Target)
	}
	const (
		white = iota
		gray
		black
	)
	color := map[string]int{}
	var stack, found []string
	var dfs func(u string) bool
	dfs = func(u string) bool {
		color[u] = gray
		stack = append(stack, u)
		for _, v := range adj[u] {
			if color[v] == gray {
				i := len(stack) - 1
				for stack[i] != v {
					i--
				}
				found = append(append([]string{}, stack[i:]...), v)
				return true
			}
			if color[v] == white && dfs(v) {
				return true
			}
		}
		stack = stack[:len(stack)-1]
		color[u] = black
		return false
	}
	for _, n := range nodes {
		if color[n.ID] == white && dfs(n.ID) {
			return found
		}
	}
	return nil
}

// TopoSort sắp xếp topo bằng thuật toán Kahn (ổn định theo thứ tự node khai báo).
func TopoSort(nodes []Node, edges []Edge) ([]string, error) {
	indeg := map[string]int{}
	adj := map[string][]string{}
	for _, n := range nodes {
		indeg[n.ID] = 0
	}
	for _, e := range edges {
		adj[e.Source] = append(adj[e.Source], e.Target)
		indeg[e.Target]++
	}
	var queue, order []string
	for _, n := range nodes {
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		order = append(order, u)
		for _, v := range adj[u] {
			if indeg[v]--; indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if len(order) != len(nodes) {
		if c := DetectCycle(nodes, edges); c != nil {
			return nil, &CycleError{Path: c}
		}
		return nil, errors.New("không thể sắp xếp topo: đồ thị không hợp lệ")
	}
	return order, nil
}

// Validate kiểm tra cấu trúc workflow và từ chối chu trình trước khi lưu.
func (w *Workflow) Validate() error {
	byID := map[string]Node{}
	for i := range w.Nodes {
		n := &w.Nodes[i]
		if n.ID == "" {
			return errors.New("có node thiếu id")
		}
		if _, dup := byID[n.ID]; dup {
			return fmt.Errorf("trùng id node %q", n.ID)
		}
		if !validType(n.Type) {
			return fmt.Errorf("node %q có loại không hỗ trợ: %q", n.ID, n.Type)
		}
		if n.Config == nil {
			n.Config = map[string]any{}
		}
		byID[n.ID] = *n
	}
	seen := map[string]bool{}
	for i := range w.Edges {
		e := &w.Edges[i]
		if e.ID == "" || seen[e.ID] {
			e.ID = fmt.Sprintf("e_%d_%s_%s", i+1, e.Source, e.Target)
		}
		seen[e.ID] = true
		src, ok1 := byID[e.Source]
		dst, ok2 := byID[e.Target]
		if !ok1 || !ok2 {
			return fmt.Errorf("dây nối %q trỏ tới node không tồn tại", e.ID)
		}
		if dst.Type == NodeTrigger {
			return fmt.Errorf("node Trigger %q không có cổng đầu vào", dst.Name)
		}
		if src.Type == NodeCondition {
			if e.Handle != "true" && e.Handle != "false" {
				return fmt.Errorf("dây nối từ node điều kiện %q phải thuộc nhánh Đúng hoặc Sai", src.Name)
			}
		} else {
			e.Handle = ""
		}
	}
	if c := DetectCycle(w.Nodes, w.Edges); c != nil {
		return &CycleError{Path: c}
	}
	return nil
}
