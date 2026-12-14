package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func n(id, typ string, cfg map[string]any) Node {
	return Node{ID: id, Type: typ, Name: id, Config: cfg}
}

func TestCycleDetection(t *testing.T) {
	nodes := []Node{n("a", NodeTransform, nil), n("b", NodeTransform, nil), n("c", NodeTransform, nil)}
	if c := DetectCycle(nodes, []Edge{{Source: "a", Target: "b"}, {Source: "b", Target: "c"}}); c != nil {
		t.Fatalf("không có chu trình nhưng báo %v", c)
	}
	c := DetectCycle(nodes, []Edge{{Source: "a", Target: "b"}, {Source: "b", Target: "c"}, {Source: "c", Target: "a"}})
	if len(c) != 4 || c[0] != c[3] {
		t.Fatalf("chu trình sai: %v", c)
	}
	if DetectCycle(nodes, []Edge{{Source: "a", Target: "a"}}) == nil {
		t.Fatal("self-loop phải bị phát hiện")
	}
	wf := &Workflow{Nodes: nodes, Edges: []Edge{{Source: "a", Target: "b"}, {Source: "b", Target: "a"}}}
	if _, ok := wf.Validate().(*CycleError); !ok {
		t.Fatal("Validate phải trả CycleError")
	}
}

func TestTopoSort(t *testing.T) {
	nodes := []Node{n("d", NodeTransform, nil), n("a", NodeTrigger, nil), n("b", NodeTransform, nil), n("c", NodeTransform, nil)}
	edges := []Edge{{Source: "a", Target: "b"}, {Source: "a", Target: "c"}, {Source: "b", Target: "d"}, {Source: "c", Target: "d"}}
	order, err := TopoSort(nodes, edges)
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, id := range order {
		pos[id] = i
	}
	for _, e := range edges {
		if pos[e.Source] >= pos[e.Target] {
			t.Fatalf("thứ tự sai: %v", order)
		}
	}
}

func TestTemplate(t *testing.T) {
	sc := &Scope{Outputs: map[string]any{"n1": map[string]any{"price": 25000.0, "items": []any{map[string]any{"name": "mũ"}}, "ok": true}}, Vars: map[string]any{"base_url": "http://x"}}
	if v := Resolve("{{n1.output.price}}", sc); v != 25000.0 {
		t.Fatalf("giữ kiểu số: %#v", v)
	}
	if v := Resolve("Giá {{ n1.output.price }} đ, {{n1.output.items[0].name}}", sc); v != "Giá 25000 đ, mũ" {
		t.Fatalf("nội suy: %#v", v)
	}
	if v := Resolve("{{base_url}}/x", sc); v != "http://x/x" {
		t.Fatalf("biến: %#v", v)
	}
	if v := Resolve("{{n1.output.items.length}}", sc); v != 1.0 {
		t.Fatalf("length: %#v", v)
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		l  any
		op string
		r  any
		w  bool
	}{{26000.0, ">", "25000", true}, {"200", "==", 200.0, true}, {"abc", "contains", "b", true}, {1.0, "<", 0.5, false}, {"a", "!=", "b", true}}
	for _, c := range cases {
		got, err := Compare(c.l, c.op, c.r)
		if err != nil || got != c.w {
			t.Errorf("%v %s %v = %v (%v), muốn %v", c.l, c.op, c.r, got, err, c.w)
		}
	}
	if _, err := Compare("x", ">", 1.0); err == nil {
		t.Error("so sánh số với chuỗi phải lỗi")
	}
}

func TestHTTPRetryExponentialBackoff(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 4 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"price": 42}`))
	}))
	defer srv.Close()
	old := RetryBase
	RetryBase = 10 * time.Millisecond
	defer func() { RetryBase = old }()

	wf := &Workflow{Name: "t", Nodes: []Node{n("t", NodeTrigger, map[string]any{"mode": "manual"}),
		n("h", NodeHTTP, map[string]any{"url": srv.URL}),
		n("c", NodeCondition, map[string]any{"left": "{{h.output.body.price}}", "operator": ">", "right": "40"}),
		n("yes", NodeTransform, map[string]any{"mapping": `{"p":"{{h.output.body.price}}"}`}),
		n("no", NodeAlert, map[string]any{"message": "x"})},
		Edges: []Edge{{ID: "1", Source: "t", Target: "h"}, {ID: "2", Source: "h", Target: "c"},
			{ID: "3", Source: "c", Target: "yes", Handle: "true"}, {ID: "4", Source: "c", Target: "no", Handle: "false"}}}
	if err := wf.Validate(); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	res := Run(context.Background(), wf, TriggerInfo{Kind: "manual"}, RunOptions{OnNode: func(e NodeEvent) { status[e.NodeID] = e.Status }})
	if res.Status != StSuccess {
		t.Fatalf("run: %+v", res)
	}
	if hits != 4 {
		t.Fatalf("muốn 4 lần gọi (1 + 3 retry), có %d", hits)
	}
	if status["yes"] != StSuccess || status["no"] != StSkipped {
		t.Fatalf("rẽ nhánh sai: %v", status)
	}
}

func TestHTTPFailsAfterRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	old := RetryBase
	RetryBase = time.Millisecond
	defer func() { RetryBase = old }()
	mk := func(cont bool) RunResult {
		wf := &Workflow{Nodes: []Node{n("t", NodeTrigger, nil), n("h", NodeHTTP, map[string]any{"url": srv.URL, "continueOnError": cont})},
			Edges: []Edge{{ID: "1", Source: "t", Target: "h"}}}
		return Run(context.Background(), wf, TriggerInfo{Kind: "manual"}, RunOptions{})
	}
	if r := mk(false); r.Status != StFailed {
		t.Fatalf("5xx liên tục phải thất bại: %+v", r)
	}
	if r := mk(true); r.Status != StSuccess {
		t.Fatalf("continueOnError phải thành công: %+v", r)
	}
}

func TestWebhookSampleOnManualRun(t *testing.T) {
	wf := &Workflow{Nodes: []Node{n("t", NodeTrigger, map[string]any{"mode": "webhook", "sample": `{"total": 7}`}),
		n("x", NodeTransform, map[string]any{"mapping": `{"v":"{{trigger.output.body.total}}"}`})},
		Edges: []Edge{{ID: "1", Source: "t", Target: "x"}}}
	var out any
	Run(context.Background(), wf, TriggerInfo{Kind: "manual"}, RunOptions{OnNode: func(e NodeEvent) {
		if e.NodeID == "x" && e.Status == StSuccess {
			out = e.Output
		}
	}})
	if m, _ := out.(map[string]any); m == nil || m["v"] != 7.0 {
		t.Fatalf("output: %#v", out)
	}
}
