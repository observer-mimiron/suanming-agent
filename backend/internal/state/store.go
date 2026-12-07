// Package state 暂与 locker.go 共享包注释，本文件提供 Store 接口和 MemoryStore 实现。

package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Store 是会话状态持久化的统一接口。
type Store interface {
	LoadOrCreate(id string) *SessionState
	Peek(id string) (*SessionState, bool)
	Save(st *SessionState) error
}

// MemoryStore 是 Store 的内存实现，可选地支持 JSON 文件持久化。
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]*SessionState
	dir      string // if non-empty, persist sessions to this directory
}

// NewPersistentStore 创建一个将会话持久化为 JSON 文件的 MemoryStore。
func NewPersistentStore(dir string) *MemoryStore {
	os.MkdirAll(dir, 0755)
	s := &MemoryStore{sessions: make(map[string]*SessionState), dir: dir}
	// 从磁盘加载已有会话
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var st SessionState
		if json.Unmarshal(data, &st) == nil && st.SessionID != "" {
			s.sessions[st.SessionID] = &st
		}
	}
	return s
}

// LoadOrCreate 根据会话 ID 加载已有状态，若不存在则创建一个新会话。
func (s *MemoryStore) LoadOrCreate(id string) *SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.sessions[id]; ok {
		return existing
	}
	st := NewSession(id)
	s.sessions[id] = st
	return st
}

// Peek 返回已存在的会话状态快照；若不存在则不创建新会话。
func (s *MemoryStore) Peek(id string) (*SessionState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	existing, ok := s.sessions[id]
	return existing.Clone(), ok
}

// Save 将会话状态持久化到磁盘（仅在创建时指定了持久化目录时生效）。
func (s *MemoryStore) Save(st *SessionState) error {
	if st == nil {
		return nil
	}

	snapshot := st.Clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir != "" {
		if err := s.saveFile(snapshot); err != nil {
			return err
		}
	}
	if existing, ok := s.sessions[st.SessionID]; ok && existing != nil {
		*existing = *snapshot
	} else {
		s.sessions[st.SessionID] = snapshot
	}
	return nil
}

// saveFile 写入同目录临时文件后原子替换，失败时保留旧文件和内存快照。
func (s *MemoryStore) saveFile(st *SessionState) error {
	if err := ValidateSessionID(st.SessionID); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, st.SessionID+".json"))
}
