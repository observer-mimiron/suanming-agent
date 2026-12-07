// Package sessionstore 提供会话状态相关的基础设施实现。
// 本文件按会话 ID 提供进程内互斥锁，不决定会话的读取、保存或业务流程。
package sessionstore

import "sync"

// MemoryLocker 按会话 ID 管理互斥锁，同一 ID 的调用必须等待持有者释放。
// 不同 ID 互不阻塞，实例内的锁保留至实例销毁。
type MemoryLocker struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewMemoryLocker 创建一个内存锁管理器。
func NewMemoryLocker() *MemoryLocker {
	return &MemoryLocker{locks: make(map[string]*sync.Mutex)}
}

// Lock 获取指定会话的排他锁，调用返回的函数释放锁。
func (l *MemoryLocker) Lock(id string) func() {
	l.mu.Lock()
	mu, ok := l.locks[id]
	if !ok {
		mu = &sync.Mutex{}
		l.locks[id] = mu
	}
	l.mu.Unlock()

	mu.Lock()
	return func() { mu.Unlock() }
}
