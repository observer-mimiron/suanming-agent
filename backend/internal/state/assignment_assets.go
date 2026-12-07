// 本文件属于会话资产层，处理已绑定对象的资料和排盘结果。
// 调用方在会话锁内提交，后台领域任务只能修改自己的快照。
package state

import (
	"fmt"
	"slices"
	"time"
)

// MergeSubjectProfile 把新资料绑定到指定人物，保留其他人物和当前选择。
func (s *SessionState) MergeSubjectProfile(label string, patch map[string]any) Subject {
	s.MigrateLegacyAssets()
	subject := s.EnsureSubject(label)
	if len(patch) == 0 {
		return subject
	}
	view := s.Clone()
	view.SetActiveSubject(label)
	if view.MergeProfile(patch) {
		r := view.ProfileRevisions[len(view.ProfileRevisions)-1]
		s.ProfileRevisions = append(s.ProfileRevisions, r)
		if slices.Contains(s.ActiveFocus.SubjectIDs, subject.ID) {
			s.SetActiveSubject(label)
		}
	}
	return subject
}

// NewAssignmentCase 为独立事件创建固定时刻及人物集合，不改变当前选择。
func (s *SessionState) NewAssignmentCase(question string, subjects []string, at time.Time) Case {
	c := Case{ID: fmt.Sprintf("case-%d", len(s.Cases)+1), Domain: "qimen", Question: question, SubjectIDs: slices.Clone(subjects), EventTime: &at, CreatedAt: time.Now().UTC()}
	s.Cases = append(s.Cases, c)
	return c
}

// CommitAssignmentChart 只接受仍属于当前资料版本或指定事件的已验证资产；重复提交复用原资产。
func (s *SessionState) CommitAssignmentChart(a DomainAsset) (AssetRef, bool) {
	var subjects []string
	switch a.OwnerKind {
	case AssetKindProfileRevision:
		if len(a.SubjectIDs) != 1 {
			return AssetRef{}, false
		}
		rev, ok := s.latestProfileForSubject(a.SubjectIDs[0])
		if !ok || rev.ID != a.OwnerID {
			return AssetRef{}, false
		}
		subjects = []string{rev.SubjectID}
	case "case":
		found := false
		for _, c := range s.Cases {
			if c.ID == a.OwnerID && c.Domain == "qimen" && c.EventTime != nil && a.Ref.Kind == AssetKindQimenCaseChart && stringValue(a.Payload["case_id"]) == c.ID && stringValue(a.Payload["question_time"]) == c.EventTime.Format(time.RFC3339) {
				subjects = slices.Clone(c.SubjectIDs)
				found = true
				break
			}
		}
		if !found {
			return AssetRef{}, false
		}
	default:
		return AssetRef{}, false
	}
	if !slices.Equal(subjects, a.SubjectIDs) || len(a.Payload) == 0 {
		return AssetRef{}, false
	}
	a.PayloadHash = payloadFingerprint(a.Payload)
	version := 1
	for _, old := range s.Assets {
		if old.OwnerKind == a.OwnerKind && old.OwnerID == a.OwnerID && old.Ref.Kind == a.Ref.Kind {
			if old.PayloadHash == a.PayloadHash && old.MethodVersion == a.MethodVersion && old.CalendarRule == a.CalendarRule {
				return old.Ref, true
			}
			version = max(version, old.Ref.Version+1)
		}
	}
	a.Ref.Version = version
	a.Ref.ID = fmt.Sprintf("%s-%s-v%d", a.Ref.Kind, a.OwnerID, version)
	a.Payload = cloneMap(a.Payload)
	a.SubjectIDs = subjects
	a.InputRefs = slices.Clone(a.InputRefs)
	s.Assets = append(s.Assets, a)
	return a.Ref, true
}
