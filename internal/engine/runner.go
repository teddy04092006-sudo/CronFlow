package engine

import (
	"context"
	"fmt"
	"time"
)

// TriggerInfo mô tả cách workflow được kích hoạt.
// Kind: manual | cron | webhook. NodeID (tùy chọn) giới hạn trigger nào được chạy.
type TriggerInfo struct {
	Kind    string
	NodeID  string
	Payload map[string]any
}

// NodeEvent được phát ra khi node bắt đầu chạy và khi kết thúc.
type NodeEvent struct {
	NodeID     string
	NodeName   string
	NodeType   string
	Status     string
	Input      any
	Output     any
	Error      string
	DurationMs int64
	StartedAt  int64
}

type RunOptions struct {
	ExecutionID string
	Vars        map[string]any
	OnNode      func(NodeEvent)
}

type RunResult struct {
	Status     string
	Error      string
	DurationMs int64
}

func triggerMatches(n Node, t TriggerInfo) bool {
	if t.NodeID != "" {
		return n.ID == t.NodeID
	}
	return t.Kind == "manual" || cfgStr(n.Config, "mode", "manual") == t.Kind
}

// Run thực thi workflow theo thứ tự topo. Node chỉ chạy khi có ít nhất một
// dây nối "sống" dẫn tới nó (nguồn thành công và, với ConditionNode, đúng nhánh).
func Run(ctx context.Context, wf *Workflow, trig TriggerInfo, opt RunOptions) RunResult {
	start := time.Now()
	emit := func(ev NodeEvent) {
		if opt.OnNode != nil {
			opt.OnNode(ev)
		}
	}
	finish := func(status, msg string) RunResult {
		return RunResult{Status: status, Error: msg, DurationMs: time.Since(start).Milliseconds()}
	}
	order, err := TopoSort(wf.Nodes, wf.Edges)
	if err != nil {
		return finish(StFailed, err.Error())
	}
	byID := map[string]Node{}
	for _, n := range wf.Nodes {
		byID[n.ID] = n
	}
	incoming := map[string][]Edge{}
	outgoing := map[string][]Edge{}
	for _, e := range wf.Edges {
		incoming[e.Target] = append(incoming[e.Target], e)
		outgoing[e.Source] = append(outgoing[e.Source], e)
	}
	matched := false
	for _, n := range wf.Nodes {
		if n.Type == NodeTrigger && triggerMatches(n, trig) {
			matched = true
		}
	}
	if !matched {
		return finish(StFailed, fmt.Sprintf("workflow không có Trigger phù hợp với kiểu kích hoạt %q", trig.Kind))
	}

	sc := &Scope{Outputs: map[string]any{}, Vars: map[string]any{}}
	for k, v := range opt.Vars {
		sc.Vars[k] = v
	}
	sc.Vars["execution_id"] = opt.ExecutionID
	sc.Vars["workflow_name"] = wf.Name
	live := map[string]bool{}
	firstErr := ""

	for _, id := range order {
		n := byID[id]
		now := time.Now()
		ev := NodeEvent{NodeID: n.ID, NodeName: n.Name, NodeType: n.Type, StartedAt: now.UnixMilli()}

		run := false
		if n.Type == NodeTrigger {
			run = triggerMatches(n, trig)
		} else {
			for _, e := range incoming[id] {
				if live[e.ID] {
					run = true
				}
			}
		}
		if !run {
			ev.Status = StSkipped
			emit(ev)
			continue
		}
		if err := ctx.Err(); err != nil {
			ev.Status, ev.Error = StFailed, "đã hủy hoặc quá thời gian: "+err.Error()
			emit(ev)
			if firstErr == "" {
				firstErr = n.Name + ": " + ev.Error
			}
			continue
		}

		ev.Status = StRunning
		emit(ev)
		sc.Vars["now"] = now.Format(time.RFC3339)

		var res nodeOut
		var nerr error
		switch n.Type {
		case NodeTrigger:
			res = runTrigger(n, trig, now)
		case NodeHTTP:
			res, nerr = runHTTP(ctx, n, sc)
		case NodeCondition:
			res, nerr = runCondition(n, sc)
		case NodeTransform:
			res, nerr = runTransform(n, sc)
		case NodeAlert:
			res, nerr = runAlert(ctx, n, sc, wf.Name)
		}
		ev.Input, ev.Output = res.Input, res.Output
		ev.DurationMs = time.Since(now).Milliseconds()
		if nerr != nil {
			ev.Status, ev.Error = StFailed, nerr.Error()
			if firstErr == "" {
				firstErr = n.Name + ": " + ev.Error
			}
			emit(ev)
			continue
		}
		ev.Status = StSuccess
		sc.Outputs[n.ID] = res.Output
		if n.Type == NodeTrigger && sc.TriggerID == "" {
			sc.TriggerID = n.ID
		}
		for _, e := range outgoing[id] {
			live[e.ID] = n.Type != NodeCondition || e.Handle == res.Branch
		}
		emit(ev)
	}
	if firstErr != "" {
		return finish(StFailed, firstErr)
	}
	return finish(StSuccess, "")
}
