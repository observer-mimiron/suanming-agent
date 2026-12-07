// Package sessionstore 提供会话状态相关的基础设施实现。
// 本文件管理内存会话实例和保存顺序，领域状态的修改由调用方负责。
package sessionstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/observer-mimiron/suanming-agent/internal/application/consultation/session"
)

// MemoryStore 维护进程内的会话实例，可选将提交的快照写入 JSON 文件。
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]*session.SessionState
	dir      string
}

// NewPersistentStore 创建内存存储并加载目录中的有效 JSON 会话。
// 目录为空时仅使用内存。无法读取或解码的文件按旧版行为跳过。
func NewPersistentStore(dir string) *MemoryStore {
	_ = os.MkdirAll(dir, 0755)
	store := &MemoryStore{sessions: make(map[string]*session.SessionState), dir: dir}
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		var state session.SessionState
		if json.Unmarshal(data, &state) == nil && state.SessionID != "" {
			store.sessions[state.SessionID] = &state
		}
	}
	return store
}

// LoadOrCreate 返回同一 ID 对应的内存实例；调用方须持会话锁并克隆后修改。
func (s *MemoryStore) LoadOrCreate(id string) *session.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.sessions[id]; ok {
		return existing
	}
	state := session.NewSession(id)
	s.sessions[id] = state
	return state
}

// Peek 返回独立快照，找不到会话时返回 nil 和 false。
func (s *MemoryStore) Peek(id string) (*session.SessionState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	existing, ok := s.sessions[id]
	return existing.Clone(), ok
}

// Save 在磁盘提交成功后更新内存实例，失败时保留已提交状态。
// 同 ID 的并发调用由调用方持有的会话锁串行化。
func (s *MemoryStore) Save(state *session.SessionState) error {
	if state == nil {
		return nil
	}
	snapshot := state.Clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir != "" {
		if err := s.saveFile(snapshot); err != nil {
			return err
		}
	}
	if existing, ok := s.sessions[state.SessionID]; ok && existing != nil {
		*existing = *snapshot
	} else {
		s.sessions[state.SessionID] = snapshot
	}
	return nil
}
