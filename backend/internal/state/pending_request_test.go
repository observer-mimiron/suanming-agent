package state

import (
	"encoding/json"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
)

func TestPendingRoundTripAndClone(t *testing.T) {
	s := NewSession("pending")
	if err := json.Unmarshal([]byte(`{"SessionID":"pending"}`), s); err != nil || s.Pending != nil {
		t.Fatal(err)
	}
	s.Pending = &PendingRequest{Version: 1, Parts: []contracts.AnswerPart{{Subjects: []string{"妹妹"}}}, Waiting: []int{0}}
	c := s.Clone()
	c.Pending.Parts[0].Subjects[0] = "姐姐"
	if s.Pending.Parts[0].Subjects[0] != "妹妹" {
		t.Fatal("shared pending")
	}
	dir := t.TempDir()
	if err := NewPersistentStore(dir).Save(s); err != nil {
		t.Fatal(err)
	}
	loaded := NewPersistentStore(dir).LoadOrCreate("pending")
	if loaded.Pending == nil || loaded.Pending.Parts[0].Subjects[0] != "妹妹" {
		t.Fatalf("%+v", loaded.Pending)
	}
}

func TestFailedPendingSavePreservesPriorState(t *testing.T) {
	dir := t.TempDir()
	db := NewPersistentStore(dir)
	st := db.LoadOrCreate("atomic").Clone()
	st.Pending = &PendingRequest{Version: 1, Question: "原问题"}
	if err := db.Save(st); err != nil {
		t.Fatal(err)
	}
	next := st.Clone()
	next.Pending.Question = "新问题"
	next.Profile["invalid"] = make(chan int)
	if err := db.Save(next); err == nil {
		t.Fatal("未拒绝不可序列化的数据")
	}
	for _, check := range []*MemoryStore{db, NewPersistentStore(dir)} {
		saved, _ := check.Peek("atomic")
		if saved.Pending.Question != "原问题" {
			t.Fatal(saved.Pending)
		}
	}
}
