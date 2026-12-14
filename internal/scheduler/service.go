// Package scheduler gắn Cron, lưu trữ và phát sự kiện trực tiếp quanh engine.
package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"cronflow/internal/engine"
	"cronflow/internal/storage"
)

// Broadcaster nhận sự kiện để đẩy lên giao diện (cài đặt bởi hub.Hub).
type Broadcaster interface{ Broadcast(v any) }

var parser = cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// ValidateCron chấp nhận biểu thức 5 trường hoặc 6 trường (có giây) và mô tả như @every 1m.
func ValidateCron(expr string) error {
	_, err := parser.Parse(strings.TrimSpace(expr))
	return err
}

type Service struct {
	store   *storage.Store
	bc      Broadcaster
	cron    *cron.Cron
	baseURL string
	ctx     context.Context
	cancel  context.CancelFunc

	mu      sync.Mutex
	entries map[string][]cron.EntryID
	busy    map[string]bool
	wg      sync.WaitGroup
}

func New(store *storage.Store, bc Broadcaster, baseURL string) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		store: store, bc: bc, baseURL: baseURL, ctx: ctx, cancel: cancel,
		cron:    cron.New(cron.WithParser(parser), cron.WithLocation(time.Local)),
		entries: map[string][]cron.EntryID{}, busy: map[string]bool{},
	}
}

// Start nạp mọi workflow ACTIVE vào lịch và chạy bộ lập lịch ngầm.
func (s *Service) Start() error {
	wfs, err := s.store.ListWorkflows()
	if err != nil {
		return err
	}
	for i := range wfs {
		s.Sync(&wfs[i])
	}
	s.cron.Start()
	return nil
}

// Stop dừng lịch và chờ các lần chạy đang dở (tối đa 10 giây).
func (s *Service) Stop() {
	<-s.cron.Stop().Done()
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// Sync đăng ký lại lịch Cron của một workflow (gỡ lịch cũ trước).
func (s *Service) Sync(wf *engine.Workflow) {
	s.Remove(wf.ID)
	if wf.Status != engine.StatusActive {
		return
	}
	var ids []cron.EntryID
	for _, n := range wf.Nodes {
		if n.Type != engine.NodeTrigger || fmt.Sprint(n.Config["mode"]) != "cron" {
			continue
		}
		expr := strings.TrimSpace(fmt.Sprint(n.Config["cron"]))
		wfID, nodeID := wf.ID, n.ID
		id, err := s.cron.AddFunc(expr, func() { s.fireCron(wfID, nodeID) })
		if err != nil {
			log.Printf("scheduler: workflow %s node %s: cron %q không hợp lệ: %v", wf.ID, n.ID, expr, err)
			continue
		}
		ids = append(ids, id)
	}
	s.mu.Lock()
	s.entries[wf.ID] = ids
	s.mu.Unlock()
}

func (s *Service) Remove(wfID string) {
	s.mu.Lock()
	ids := s.entries[wfID]
	delete(s.entries, wfID)
	s.mu.Unlock()
	for _, id := range ids {
		s.cron.Remove(id)
	}
}

func (s *Service) fireCron(wfID, nodeID string) {
	s.mu.Lock()
	if s.busy[wfID] {
		s.mu.Unlock()
		log.Printf("scheduler: bỏ qua lượt cron của %s vì lần chạy trước chưa xong", wfID)
		return
	}
	s.busy[wfID] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.busy, wfID); s.mu.Unlock() }()

	wf, err := s.store.GetWorkflow(wfID)
	if err != nil || wf.Status != engine.StatusActive {
		return
	}
	s.Launch(wf, engine.TriggerInfo{Kind: "cron", NodeID: nodeID}, true)
}

// Launch tạo bản ghi execution và chạy workflow. wait=false chạy nền và trả về ngay.
func (s *Service) Launch(wf *engine.Workflow, trig engine.TriggerInfo, wait bool) string {
	exec := &storage.Execution{
		ID: storage.NewID("ex"), WorkflowID: wf.ID, Status: engine.StRunning,
		Trigger: trig.Kind, StartedAt: time.Now().UnixMilli(),
	}
	if err := s.store.CreateExecution(exec); err != nil {
		log.Printf("scheduler: tạo execution: %v", err)
		return ""
	}
	s.bc.Broadcast(map[string]any{"type": "execution_start", "executionId": exec.ID, "workflowId": wf.ID,
		"trigger": trig.Kind, "startedAt": exec.StartedAt})
	run := func() {
		defer s.wg.Done()
		s.execute(exec, wf, trig)
	}
	s.wg.Add(1)
	if wait {
		run()
	} else {
		go run()
	}
	return exec.ID
}

func (s *Service) execute(exec *storage.Execution, wf *engine.Workflow, trig engine.TriggerInfo) {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	res := engine.Run(ctx, wf, trig, engine.RunOptions{
		ExecutionID: exec.ID,
		Vars:        map[string]any{"base_url": s.baseURL},
		OnNode: func(ev engine.NodeEvent) {
			in, out := capJSON(ev.Input), capJSON(ev.Output)
			if ev.Status != engine.StRunning {
				if err := s.store.AddNodeLog(exec.ID, storage.NodeLog{
					NodeID: ev.NodeID, NodeName: ev.NodeName, NodeType: ev.NodeType, Status: ev.Status,
					Input: in, Output: out, Error: ev.Error, DurationMs: ev.DurationMs, StartedAt: ev.StartedAt,
				}); err != nil {
					log.Printf("scheduler: ghi node log: %v", err)
				}
				if ev.NodeType == engine.NodeAlert && ev.Status == engine.StSuccess {
					s.recordAlert(exec, wf, ev)
				}
			}
			s.bc.Broadcast(map[string]any{"type": "node", "executionId": exec.ID, "workflowId": wf.ID,
				"nodeId": ev.NodeID, "status": ev.Status, "durationMs": ev.DurationMs,
				"input": in, "output": out, "error": ev.Error})
		},
	})
	if err := s.store.FinishExecution(exec.ID, res.Status, res.Error, res.DurationMs); err != nil {
		log.Printf("scheduler: kết thúc execution: %v", err)
	}
	s.bc.Broadcast(map[string]any{"type": "execution_end", "executionId": exec.ID, "workflowId": wf.ID,
		"status": res.Status, "durationMs": res.DurationMs, "error": res.Error})
	s.store.Prune(wf.ID, 200)
	log.Printf("workflow %q (%s) chạy xong: %s trong %d ms %s", wf.Name, trig.Kind, res.Status, res.DurationMs, res.Error)
}

func (s *Service) recordAlert(exec *storage.Execution, wf *engine.Workflow, ev engine.NodeEvent) {
	m, _ := ev.Output.(map[string]any)
	a := &storage.Alert{
		WorkflowID: wf.ID, WorkflowName: wf.Name, ExecutionID: exec.ID, NodeID: ev.NodeID,
		Level: engine.Stringify(m["level"]), Message: engine.Stringify(m["message"]), CreatedAt: time.Now().UnixMilli(),
	}
	if err := s.store.AddAlert(a); err != nil {
		log.Printf("scheduler: ghi cảnh báo: %v", err)
		return
	}
	log.Printf("CẢNH BÁO [%s] %s: %s", a.Level, wf.Name, a.Message)
	s.bc.Broadcast(map[string]any{"type": "alert", "alert": a})
}

// capJSON mã hóa JSON và cắt các giá trị quá lớn để không làm phình DB/WebSocket.
func capJSON(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage("null")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	const limit = 256 << 10
	if len(b) > limit {
		pv, _ := json.Marshal(map[string]any{"_truncated": true, "originalBytes": len(b), "preview": string(b[:4000])})
		return pv
	}
	return b
}
