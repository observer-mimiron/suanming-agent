// 本文件保存待续的问题及已交付内容的引用。
// 正文由原有对话历史保存，记录只在澄清跨轮时存在。
package state

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
)

// PendingRequest 缺省表示沿用旧会话的恢复逻辑，分题范围随 Parts 保存。
type PendingRequest struct {
	FirstReading bool                   `json:"first_reading,omitempty"`
	Version      int                    `json:"version"`
	Question     string                 `json:"question"`
	AskedAt      time.Time              `json:"asked_at"`
	Parts        []contracts.AnswerPart `json:"parts"`
	Waiting      []int                  `json:"waiting"`
	Delivered    []DeliveredPart        `json:"delivered,omitempty"`
}

// DeliveredPart 记录已核准的正文区间及资产归属。
type DeliveredPart struct {
	Index      int
	OwnerID    string
	Timestamp  string `json:"timestamp,omitempty"`
	Digest     string
	Start, End int
}

// clonePending 创建独立的待办副本。
func clonePending(p *PendingRequest) *PendingRequest {
	if p == nil {
		return nil
	}
	c := *p
	c.Parts = contracts.CloneAnswerParts(p.Parts)
	c.Waiting = slices.Clone(p.Waiting)
	c.Delivered = slices.Clone(p.Delivered)
	return &c
}

// ReplyDigest 将已交付正文和可重用的片段绑定到同一条历史回复。
func ReplyDigest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// ConfirmPendingDelivery 在记录 assistant 回合后关联实际时间。没有对应正文的引用不可恢复。
func (s *SessionState) ConfirmPendingDelivery() {
	if s.Pending == nil || len(s.RecentTurns) == 0 {
		return
	}
	last := s.RecentTurns[len(s.RecentTurns)-1]
	if last.Role != "assistant" {
		return
	}
	digest := ReplyDigest(last.Content)
	s.Pending.Delivered = slices.DeleteFunc(s.Pending.Delivered, func(d DeliveredPart) bool { return d.Timestamp == "" && d.Digest != digest })
	for i, d := range s.Pending.Delivered {
		if d.Timestamp == "" && d.Digest == digest {
			s.Pending.Delivered[i].Timestamp = last.Timestamp
		}
	}
}
