// Package tracing 暂与 tracing.go 共享包注释，本文件提供 Trace 的文件持久化收集器。

package tracing

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
)

// FileCollector 将 TurnTrace 持久化为磁盘上的 JSON 文件。
type FileCollector struct {
	dir string
}

// NewFileCollector 创建一个 FileCollector，如果目录不存在则自动创建。
func NewFileCollector(dir string) *FileCollector {
	os.MkdirAll(dir, 0755)
	return &FileCollector{dir: dir}
}

// Save 在同目录写完并关闭文件后才发布追踪，确保并发读者只看见完整 JSON。
func (fc *FileCollector) Save(t *TurnTrace) error {
	if t == nil {
		return fmt.Errorf("nil trace")
	}
	dateDir := fc.dir + "/" + t.StartedAt.Format("2006-01-02")
	if err := os.MkdirAll(dateDir, 0755); err != nil {
		return err
	}
	path := dateDir + "/" + t.TraceID + ".json"

	f, err := os.CreateTemp(dateDir, ".trace-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(t); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	log.Printf("[tracing] trace saved: %s", path)
	return nil
}
