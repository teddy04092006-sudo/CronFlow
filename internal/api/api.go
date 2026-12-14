// Package api cung cấp REST API, endpoint webhook, WebSocket và phục vụ giao diện nhúng.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"cronflow/internal/engine"
	"cronflow/internal/hub"
	"cronflow/internal/scheduler"
	"cronflow/internal/storage"
)

type API struct {
	store *storage.Store
	svc   *scheduler.Service
	hub   *hub.Hub
}

func New(store *storage.Store, svc *scheduler.Service, h *hub.Hub, web fs.FS) http.Handler {
	a := &API{store: store, svc: svc, hub: h}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "cronflow ok")
	})
	r.Get("/ws", h.Serve)
	r.Post("/webhook/{workflowId}", a.webhook)

	r.Route("/api", func(r chi.Router) {
		r.Get("/workflows", a.listWorkflows)
		r.Post("/workflows", a.createWorkflow)
		r.Get("/workflows/{id}", a.getWorkflow)
		r.Put("/workflows/{id}", a.updateWorkflow)
		r.Delete("/workflows/{id}", a.deleteWorkflow)
		r.Put("/workflows/{id}/status", a.setStatus)
		r.Post("/workflows/{id}/run", a.runNow)
		r.Get("/workflows/{id}/executions", a.listExecutions)
		r.Get("/executions/{id}", a.getExecution)
		r.Get("/alerts", a.listAlerts)
	})

	files := http.FileServer(http.FS(web))
	r.Handle("/*", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, req)
	}))
	return r
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a *API) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, storage.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "không tìm thấy workflow hoặc bản ghi")
		return
	}
	writeErr(w, http.StatusInternalServerError, err.Error())
}

type wfView struct {
	engine.Workflow
	LastRun *storage.Execution `json:"lastRun,omitempty"`
}

func (a *API) listWorkflows(w http.ResponseWriter, _ *http.Request) {
	wfs, err := a.store.ListWorkflows()
	if err != nil {
		a.fail(w, err)
		return
	}
	last, _ := a.store.LastExecutions()
	out := make([]wfView, 0, len(wfs))
	for _, wf := range wfs {
		v := wfView{Workflow: wf}
		if e, ok := last[wf.ID]; ok {
			e := e
			v.LastRun = &e
		}
		out = append(out, v)
	}
	writeJSON(w, 200, out)
}

type wfInput struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Nodes       []engine.Node `json:"nodes"`
	Edges       []engine.Edge `json:"edges"`
}

// validate kiểm tra cấu trúc, chu trình DFS và biểu thức Cron trước khi lưu.
func validate(wf *engine.Workflow) error {
	if strings.TrimSpace(wf.Name) == "" {
		return errors.New("tên workflow không được để trống")
	}
	if err := wf.Validate(); err != nil {
		return err
	}
	for _, n := range wf.Nodes {
		if n.Type == engine.NodeTrigger && fmt.Sprint(n.Config["mode"]) == "cron" {
			if err := scheduler.ValidateCron(fmt.Sprint(n.Config["cron"])); err != nil {
				return fmt.Errorf("biểu thức Cron của %q không hợp lệ: %v", n.Name, err)
			}
		}
	}
	return nil
}

func (a *API) createWorkflow(w http.ResponseWriter, r *http.Request) {
	var in wfInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, 400, "JSON không hợp lệ: "+err.Error())
		return
	}
	wf := &engine.Workflow{ID: storage.NewID("wf"), Name: strings.TrimSpace(in.Name), Description: in.Description,
		Status: engine.StatusInactive, Nodes: in.Nodes, Edges: in.Edges}
	if wf.Name == "" {
		wf.Name = "Workflow mới"
	}
	if len(wf.Nodes) == 0 {
		wf.Nodes = []engine.Node{{ID: "trigger_1", Type: engine.NodeTrigger, Name: "Chạy tay", X: 80, Y: 140,
			Config: map[string]any{"mode": "manual", "cron": "*/30 * * * * *"}}}
	}
	if err := validate(wf); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := a.store.SaveWorkflow(wf); err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, 201, wfView{Workflow: *wf})
}

func (a *API) getWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, err := a.store.GetWorkflow(chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, 200, wf)
}

func (a *API) updateWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, err := a.store.GetWorkflow(chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, err)
		return
	}
	var in wfInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
		writeErr(w, 400, "JSON không hợp lệ: "+err.Error())
		return
	}
	wf.Name, wf.Description, wf.Nodes, wf.Edges = strings.TrimSpace(in.Name), in.Description, in.Nodes, in.Edges
	if err := validate(wf); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := a.store.SaveWorkflow(wf); err != nil {
		a.fail(w, err)
		return
	}
	a.svc.Sync(wf)
	writeJSON(w, 200, wfView{Workflow: *wf})
}

func (a *API) deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	a.svc.Remove(id)
	if err := a.store.DeleteWorkflow(id); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) setStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || (in.Status != engine.StatusActive && in.Status != engine.StatusInactive) {
		writeErr(w, 400, `status phải là "ACTIVE" hoặc "INACTIVE"`)
		return
	}
	if err := a.store.SetStatus(id, in.Status); err != nil {
		a.fail(w, err)
		return
	}
	wf, err := a.store.GetWorkflow(id)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.svc.Sync(wf)
	writeJSON(w, 200, map[string]string{"id": id, "status": in.Status})
}

func (a *API) runNow(w http.ResponseWriter, r *http.Request) {
	wf, err := a.store.GetWorkflow(chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, err)
		return
	}
	id := a.svc.Launch(wf, engine.TriggerInfo{Kind: "manual"}, false)
	if id == "" {
		writeErr(w, 500, "không tạo được lần chạy")
		return
	}
	writeJSON(w, 202, map[string]string{"executionId": id, "status": engine.StRunning})
}

func (a *API) listExecutions(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	list, err := a.store.ListExecutions(chi.URLParam(r, "id"), limit)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, 200, list)
}

func (a *API) getExecution(w http.ResponseWriter, r *http.Request) {
	d, err := a.store.GetExecution(chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (a *API) listAlerts(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListAlerts(r.URL.Query().Get("workflowId"), 100)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, 200, list)
}

// webhook nhận payload JSON từ bên ngoài và kích hoạt các Trigger kiểu webhook.
// Thêm ?wait=1 để chờ workflow chạy xong và nhận kết quả đầy đủ.
func (a *API) webhook(w http.ResponseWriter, r *http.Request) {
	wf, err := a.store.GetWorkflow(chi.URLParam(r, "workflowId"))
	if err != nil {
		a.fail(w, err)
		return
	}
	if wf.Status != engine.StatusActive {
		writeErr(w, http.StatusConflict, "workflow đang tắt (INACTIVE); hãy bật ACTIVE để nhận webhook")
		return
	}
	hasHook := false
	for _, n := range wf.Nodes {
		if n.Type == engine.NodeTrigger && fmt.Sprint(n.Config["mode"]) == "webhook" {
			hasHook = true
		}
	}
	if !hasHook {
		writeErr(w, 400, "workflow không có Trigger kiểu webhook")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "không đọc được nội dung gửi lên")
		return
	}
	var body any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if json.Unmarshal(raw, &body) != nil {
			body = string(raw)
		}
	}
	headers := map[string]any{}
	for k, v := range r.Header {
		lk := strings.ToLower(k)
		if lk == "authorization" || lk == "cookie" || len(v) == 0 {
			continue
		}
		headers[lk] = v[0]
	}
	query := map[string]any{}
	for k, v := range r.URL.Query() {
		if k != "wait" && len(v) > 0 {
			query[k] = v[0]
		}
	}
	payload := map[string]any{"method": r.Method, "body": body, "headers": headers, "query": query}
	wait := r.URL.Query().Get("wait")
	if wait == "1" || wait == "true" {
		id := a.svc.Launch(wf, engine.TriggerInfo{Kind: "webhook", Payload: payload}, true)
		d, err := a.store.GetExecution(id)
		if err != nil {
			a.fail(w, err)
			return
		}
		writeJSON(w, 200, d)
		return
	}
	id := a.svc.Launch(wf, engine.TriggerInfo{Kind: "webhook", Payload: payload}, false)
	writeJSON(w, 202, map[string]any{"executionId": id, "status": engine.StRunning, "acceptedAt": time.Now().Format(time.RFC3339)})
}
