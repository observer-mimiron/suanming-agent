// Package sessionstore 提供会话状态相关的基础设施实现。
// 本文件以 JSON 文件持久化快照，不处理会话内容的业务含义。
package sessionstore

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/observer-mimiron/suanming-agent/internal/application/consultation/session"
)

// saveFile 写入同目录临时文件后替换目标文件，失败时不提交内存状态。
func (s *MemoryStore) saveFile(state *session.SessionState) error {
	if err := session.ValidateSessionID(state.SessionID); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(s.dir, state.SessionID+".json"))
}
