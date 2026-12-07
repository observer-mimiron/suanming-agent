// Package routingreport 属于基础设施层，负责本地路由命中记录与报表。
// 本文件将已决定的命中样本追加为 JSONL，不决定路由或验收结果。
package routingreport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CheapGateHit records a single cheap gate reuse decision for later rollup and
// sampling. It is intentionally append-only and line-oriented.
type CheapGateHit struct {
	Timestamp           string `json:"timestamp"`
	SessionID           string `json:"session_id,omitempty"`
	TraceID             string `json:"trace_id,omitempty"`
	Message             string `json:"message,omitempty"`
	PrimaryDomain       string `json:"primary_domain,omitempty"`
	TaskIntent          string `json:"task_intent,omitempty"`
	DecisionSource      string `json:"decision_source,omitempty"`
	GateReason          string `json:"gate_reason,omitempty"`
	ExecutionMode       string `json:"execution_mode,omitempty"`
	ReuseCachedResult   bool   `json:"reuse_cached_result,omitempty"`
	ReuseSessionProfile bool   `json:"reuse_session_profile,omitempty"`
}

// CheapGateReporter appends cheap gate hit samples to a local JSONL report.
type CheapGateReporter struct {
	mu   sync.Mutex
	path string
}

// NewCheapGateReporter creates a local reporter rooted at the given file path.
func NewCheapGateReporter(path string) *CheapGateReporter {
	if path == "" {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	return &CheapGateReporter{path: path}
}

// Record 将调用方提供的命中事实追加到 JSONL。非复用命中和空记录器不写入；
// 文件打开或编码失败时返回 error，时间和决策来源按原记录协议生成。
func (r *CheapGateReporter) Record(hit CheapGateHit) error {
	if r == nil || r.path == "" || hit.GateReason != "cheap_followup_reuse" {
		return nil
	}
	hit.Timestamp = time.Now().Format(time.RFC3339Nano)
	hit.DecisionSource = "cheap_followup_reuse"

	r.mu.Lock()
	defer r.mu.Unlock()

	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	return json.NewEncoder(f).Encode(hit)
}
