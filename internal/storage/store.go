// Package storage lưu workflow, lịch sử chạy và cảnh báo vào SQLite.
package storage

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"cronflow/internal/engine"
)

var ErrNotFound = errors.New("không tìm thấy")

type Store struct{ db *sql.DB }

type Execution struct {
	ID         string `json:"id"`
	WorkflowID string `json:"workflowId"`
	Status     string `json:"status"`
	Trigger    string `json:"trigger"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error"`
}

type NodeLog struct {
	NodeID     string          `json:"nodeId"`
	NodeName   string          `json:"nodeName"`
	NodeType   string          `json:"nodeType"`
	Status     string          `json:"status"`
	Input      json.RawMessage `json:"input"`
	Output     json.RawMessage `json:"output"`
	Error      string          `json:"error"`
	DurationMs int64           `json:"durationMs"`
	StartedAt  int64           `json:"startedAt"`
}

type ExecutionDetail struct {
	Execution
	Nodes []NodeLog `json:"nodes"`
}

type Alert struct {
	ID           int64  `json:"id"`
	WorkflowID   string `json:"workflowId"`
	WorkflowName string `json:"workflowName"`
	ExecutionID  string `json:"executionId"`
	NodeID       string `json:"nodeId"`
	Level        string `json:"level"`
	Message      string `json:"message"`
	CreatedAt    int64  `json:"createdAt"`
}

func NewID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%x", prefix, b)
}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS workflows(
		id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'INACTIVE', definition TEXT NOT NULL,
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS executions(
		id TEXT PRIMARY KEY, workflow_id TEXT NOT NULL, status TEXT NOT NULL,
		trigger_kind TEXT NOT NULL, started_at INTEGER NOT NULL, finished_at INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS idx_exec_wf ON executions(workflow_id, started_at DESC)`,
	`CREATE TABLE IF NOT EXISTS node_logs(
		id INTEGER PRIMARY KEY AUTOINCREMENT, execution_id TEXT NOT NULL, node_id TEXT NOT NULL,
		node_name TEXT NOT NULL, node_type TEXT NOT NULL, status TEXT NOT NULL,
		input_json TEXT NOT NULL DEFAULT 'null', output_json TEXT NOT NULL DEFAULT 'null',
		error TEXT NOT NULL DEFAULT '', duration_ms INTEGER NOT NULL DEFAULT 0, started_at INTEGER NOT NULL DEFAULT 0)`,
	`CREATE INDEX IF NOT EXISTS idx_logs_exec ON node_logs(execution_id)`,
	`CREATE TABLE IF NOT EXISTS alerts(
		id INTEGER PRIMARY KEY AUTOINCREMENT, workflow_id TEXT NOT NULL, workflow_name TEXT NOT NULL,
		execution_id TEXT NOT NULL, node_id TEXT NOT NULL, level TEXT NOT NULL, message TEXT NOT NULL,
		created_at INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
}

// Open mở (hoặc tạo mới) file cơ sở dữ liệu SQLite tại path.
func Open(path string) (*Store, error) {
	db, err := sql.Open(driverName, path)
	if err != nil {
		return nil, err
	}
	// Một kết nối duy nhất: tuần tự hóa ghi, tránh lỗi "database is locked".
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db}
	for _, q := range []string{`PRAGMA busy_timeout=5000`, `PRAGMA journal_mode=WAL`, `PRAGMA synchronous=NORMAL`} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", q, err)
		}
	}
	for _, q := range schema {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, fmt.Errorf("khởi tạo schema: %w", err)
		}
	}
	// Execution còn dang dở từ lần chạy trước (tắt đột ngột) được đánh dấu thất bại.
	_, _ = db.Exec(`UPDATE executions SET status='failed', error='bị gián đoạn do ứng dụng dừng', finished_at=? WHERE status='running'`, time.Now().UnixMilli())
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---------- Workflows ----------

type definition struct {
	Nodes []engine.Node `json:"nodes"`
	Edges []engine.Edge `json:"edges"`
}

func (s *Store) SaveWorkflow(w *engine.Workflow) error {
	now := time.Now().UnixMilli()
	if w.CreatedAt == 0 {
		w.CreatedAt = now
	}
	w.UpdatedAt = now
	if w.Status == "" {
		w.Status = engine.StatusInactive
	}
	if w.Nodes == nil {
		w.Nodes = []engine.Node{}
	}
	if w.Edges == nil {
		w.Edges = []engine.Edge{}
	}
	def, err := json.Marshal(definition{w.Nodes, w.Edges})
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO workflows(id,name,description,status,definition,created_at,updated_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, description=excluded.description, status=excluded.status,
		definition=excluded.definition, updated_at=excluded.updated_at`,
		w.ID, w.Name, w.Description, w.Status, string(def), w.CreatedAt, w.UpdatedAt)
	return err
}

func scanWorkflow(sc interface{ Scan(...any) error }) (*engine.Workflow, error) {
	var w engine.Workflow
	var def string
	if err := sc.Scan(&w.ID, &w.Name, &w.Description, &w.Status, &def, &w.CreatedAt, &w.UpdatedAt); err != nil {
		return nil, err
	}
	var d definition
	if err := json.Unmarshal([]byte(def), &d); err != nil {
		return nil, fmt.Errorf("workflow %s: định nghĩa hỏng: %w", w.ID, err)
	}
	w.Nodes, w.Edges = d.Nodes, d.Edges
	if w.Nodes == nil {
		w.Nodes = []engine.Node{}
	}
	if w.Edges == nil {
		w.Edges = []engine.Edge{}
	}
	return &w, nil
}

const wfCols = `id,name,description,status,definition,created_at,updated_at`

func (s *Store) GetWorkflow(id string) (*engine.Workflow, error) {
	w, err := scanWorkflow(s.db.QueryRow(`SELECT `+wfCols+` FROM workflows WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

func (s *Store) ListWorkflows() ([]engine.Workflow, error) {
	rows, err := s.db.Query(`SELECT ` + wfCols + ` FROM workflows ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []engine.Workflow{}
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

func (s *Store) SetStatus(id, status string) error {
	r, err := s.db.Exec(`UPDATE workflows SET status=?, updated_at=? WHERE id=?`, status, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteWorkflow(id string) error {
	for _, q := range []string{
		`DELETE FROM node_logs WHERE execution_id IN (SELECT id FROM executions WHERE workflow_id=?)`,
		`DELETE FROM executions WHERE workflow_id=?`,
		`DELETE FROM alerts WHERE workflow_id=?`,
	} {
		if _, err := s.db.Exec(q, id); err != nil {
			return err
		}
	}
	r, err := s.db.Exec(`DELETE FROM workflows WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountWorkflows() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM workflows`).Scan(&n)
	return n, err
}

// ---------- Executions ----------

func (s *Store) CreateExecution(e *Execution) error {
	_, err := s.db.Exec(`INSERT INTO executions(id,workflow_id,status,trigger_kind,started_at) VALUES(?,?,?,?,?)`,
		e.ID, e.WorkflowID, e.Status, e.Trigger, e.StartedAt)
	return err
}

func (s *Store) FinishExecution(id, status, errMsg string, durationMs int64) error {
	_, err := s.db.Exec(`UPDATE executions SET status=?, error=?, duration_ms=?, finished_at=? WHERE id=?`,
		status, errMsg, durationMs, time.Now().UnixMilli(), id)
	return err
}

func (s *Store) AddNodeLog(execID string, l NodeLog) error {
	_, err := s.db.Exec(`INSERT INTO node_logs(execution_id,node_id,node_name,node_type,status,input_json,output_json,error,duration_ms,started_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, execID, l.NodeID, l.NodeName, l.NodeType, l.Status,
		string(orNull(l.Input)), string(orNull(l.Output)), l.Error, l.DurationMs, l.StartedAt)
	return err
}

func orNull(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return b
}

const exCols = `id,workflow_id,status,trigger_kind,started_at,finished_at,duration_ms,error`

func scanExec(sc interface{ Scan(...any) error }) (Execution, error) {
	var e Execution
	err := sc.Scan(&e.ID, &e.WorkflowID, &e.Status, &e.Trigger, &e.StartedAt, &e.FinishedAt, &e.DurationMs, &e.Error)
	return e, err
}

func (s *Store) ListExecutions(workflowID string, limit int) ([]Execution, error) {
	rows, err := s.db.Query(`SELECT `+exCols+` FROM executions WHERE workflow_id=? ORDER BY started_at DESC LIMIT ?`, workflowID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Execution{}
	for rows.Next() {
		e, err := scanExec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LastExecutions trả về execution mới nhất của mỗi workflow.
func (s *Store) LastExecutions() (map[string]Execution, error) {
	rows, err := s.db.Query(`SELECT ` + exCols + ` FROM executions e WHERE started_at = (SELECT MAX(started_at) FROM executions WHERE workflow_id=e.workflow_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Execution{}
	for rows.Next() {
		e, err := scanExec(rows)
		if err != nil {
			return nil, err
		}
		out[e.WorkflowID] = e
	}
	return out, rows.Err()
}

func (s *Store) GetExecution(id string) (*ExecutionDetail, error) {
	e, err := scanExec(s.db.QueryRow(`SELECT `+exCols+` FROM executions WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT node_id,node_name,node_type,status,input_json,output_json,error,duration_ms,started_at
		FROM node_logs WHERE execution_id=? ORDER BY id ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d := &ExecutionDetail{Execution: e, Nodes: []NodeLog{}}
	for rows.Next() {
		var l NodeLog
		var in, out string
		if err := rows.Scan(&l.NodeID, &l.NodeName, &l.NodeType, &l.Status, &in, &out, &l.Error, &l.DurationMs, &l.StartedAt); err != nil {
			return nil, err
		}
		l.Input, l.Output = json.RawMessage(in), json.RawMessage(out)
		d.Nodes = append(d.Nodes, l)
	}
	return d, rows.Err()
}

// Prune giữ lại keep execution mới nhất của workflow và 500 cảnh báo mới nhất.
func (s *Store) Prune(workflowID string, keep int) {
	_, _ = s.db.Exec(`DELETE FROM node_logs WHERE execution_id IN
		(SELECT id FROM executions WHERE workflow_id=? ORDER BY started_at DESC LIMIT -1 OFFSET ?)`, workflowID, keep)
	_, _ = s.db.Exec(`DELETE FROM executions WHERE id IN
		(SELECT id FROM executions WHERE workflow_id=? ORDER BY started_at DESC LIMIT -1 OFFSET ?)`, workflowID, keep)
	_, _ = s.db.Exec(`DELETE FROM alerts WHERE id IN (SELECT id FROM alerts ORDER BY id DESC LIMIT -1 OFFSET 500)`)
}

// ---------- Alerts ----------

func (s *Store) AddAlert(a *Alert) error {
	r, err := s.db.Exec(`INSERT INTO alerts(workflow_id,workflow_name,execution_id,node_id,level,message,created_at) VALUES(?,?,?,?,?,?,?)`,
		a.WorkflowID, a.WorkflowName, a.ExecutionID, a.NodeID, a.Level, a.Message, a.CreatedAt)
	if err == nil {
		a.ID, _ = r.LastInsertId()
	}
	return err
}

func (s *Store) ListAlerts(workflowID string, limit int) ([]Alert, error) {
	q := `SELECT id,workflow_id,workflow_name,execution_id,node_id,level,message,created_at FROM alerts`
	args := []any{}
	if workflowID != "" {
		q += ` WHERE workflow_id=?`
		args = append(args, workflowID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.WorkflowID, &a.WorkflowName, &a.ExecutionID, &a.NodeID, &a.Level, &a.Message, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- Meta ----------

func (s *Store) MetaGet(key string) string {
	var v string
	_ = s.db.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	return v
}

func (s *Store) MetaSet(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
