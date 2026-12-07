// Package session 定义咨询流程使用的会话快照及存储合同。
// 本文件定义调用方持锁后的快照读取和提交接口。
package session

// Store 提供会话内存实例、独立快照和持久化提交。
// 调用方须以同一会话锁保护实例的读写和提交。
type Store interface {
	LoadOrCreate(id string) *SessionState
	Peek(id string) (*SessionState, bool)
	Save(st *SessionState) error
}

// Locker 按会话 ID 串行化调用，返回的函数用于释放锁。
type Locker interface {
	Lock(id string) func()
}
