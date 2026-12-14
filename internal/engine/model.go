// Package engine chứa mô hình DAG, thuật toán phát hiện chu trình,
// sắp xếp topo và bộ thực thi các loại node của CronFlow.
package engine

const (
	NodeTrigger   = "trigger"
	NodeHTTP      = "http"
	NodeCondition = "condition"
	NodeTransform = "transform"
	NodeAlert     = "alert"

	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE"

	StRunning = "running"
	StSuccess = "success"
	StFailed  = "failed"
	StSkipped = "skipped"
)

// Node là một bước trong workflow.
type Node struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Name   string         `json:"name"`
	X      float64        `json:"x"`
	Y      float64        `json:"y"`
	Config map[string]any `json:"config"`
}

// Edge nối đầu ra của Source với đầu vào của Target.
// Handle là "true" hoặc "false" khi Source là ConditionNode.
type Edge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Handle string `json:"handle,omitempty"`
}

// Workflow là một đồ thị có hướng không chu trình.
type Workflow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Nodes       []Node `json:"nodes"`
	Edges       []Edge `json:"edges"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

func validType(t string) bool {
	switch t {
	case NodeTrigger, NodeHTTP, NodeCondition, NodeTransform, NodeAlert:
		return true
	}
	return false
}
