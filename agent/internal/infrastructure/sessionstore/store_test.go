package sessionstore_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/application/consultation/session"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/sessionstore"
)

var _ session.Store = (*sessionstore.MemoryStore)(nil)
var _ session.Locker = (*sessionstore.MemoryLocker)(nil)

func TestStoreConcurrentInstancesAndSaves(t *testing.T) {
	store := sessionstore.NewPersistentStore(t.TempDir())
	const workers = 24
	results := make(chan *session.SessionState, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- store.LoadOrCreate("same")
			state := session.NewSession(fmt.Sprintf("session-%02d", i))
			if err := state.SetField("Profile", json.RawMessage(fmt.Sprintf(`{"index":%d}`, i))); err != nil {
				t.Error(err)
				return
			}
			if err := store.Save(state); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	close(results)
	var first *session.SessionState
	for state := range results {
		if first == nil {
			first = state
		} else if state != first {
			t.Fatal("same session did not return the same instance")
		}
	}
	for i := 0; i < workers; i++ {
		id := fmt.Sprintf("session-%02d", i)
		state, ok := store.Peek(id)
		if !ok {
			t.Fatalf("missing session %s", id)
		}
		got, _ := state.Field("Profile")
		if string(got) != fmt.Sprintf(`{"index":%d}`, i) {
			t.Fatalf("%s Profile = %s", id, got)
		}
	}
}

func TestStoreCloneAndIdentity(t *testing.T) {
	store := sessionstore.NewPersistentStore(t.TempDir())
	owned := store.LoadOrCreate("identity")
	original := json.RawMessage(`{"nested":{"value":"before"}}`)
	if err := owned.SetField("pending_request", original); err != nil {
		t.Fatal(err)
	}
	original[0] = '['
	working := owned.Clone()
	field, _ := working.Field("pending_request")
	field[0] = '['
	if err := working.SetField("pending_request", json.RawMessage(`{"nested":{"value":"after"}}`)); err != nil {
		t.Fatal(err)
	}
	before, _ := owned.Field("pending_request")
	if string(before) != `{"nested":{"value":"before"}}` {
		t.Fatalf("original was changed: %s", before)
	}
	if err := store.Save(working); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadOrCreate("identity"); got != owned {
		t.Fatal("save replaced the owned session pointer")
	}
	peek, ok := store.Peek("identity")
	if !ok {
		t.Fatal("saved session missing")
	}
	peek.DeleteField("pending_request")
	if _, ok := owned.Field("pending_request"); !ok {
		t.Fatal("peek shared mutable fields with owned instance")
	}
	if state, ok := store.Peek("missing"); ok || state != nil {
		t.Fatalf("missing Peek = %v, %v", state, ok)
	}
}

func TestStoreFailedSavePreservesMemoryAndFile(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "sessions")
	store := sessionstore.NewPersistentStore(dir)
	owned := store.LoadOrCreate("atomic")
	first := owned.Clone()
	if err := first.SetField("pending_request", json.RawMessage(`{"question":"原问题"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(dir, "atomic.json"))
	if err != nil {
		t.Fatal(err)
	}
	backup := dir + "-backup"
	if err := os.Rename(dir, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("blocks directory"), 0600); err != nil {
		t.Fatal(err)
	}
	next := owned.Clone()
	if err := next.SetField("pending_request", json.RawMessage(`{"question":"新问题"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(next); err == nil {
		t.Fatal("save succeeded with unusable directory")
	}
	saved, _ := store.Peek("atomic")
	pending, _ := saved.Field("pending_request")
	if string(pending) != `{"question":"原问题"}` {
		t.Fatalf("failed save changed memory: %s", pending)
	}
	after, err := os.ReadFile(filepath.Join(backup, "atomic.json"))
	if err != nil || !bytes.Equal(after, original) {
		t.Fatalf("failed save changed original file: %v", err)
	}
	reloaded, ok := sessionstore.NewPersistentStore(backup).Peek("atomic")
	if !ok {
		t.Fatal("saved session missing after restart")
	}
	pending, _ = reloaded.Field("pending_request")
	if string(pending) != `{"question":"原问题"}` {
		t.Fatalf("reloaded pending = %s", pending)
	}
}

func TestStoreRejectsInvalidSessionID(t *testing.T) {
	store := sessionstore.NewPersistentStore(t.TempDir())
	if err := store.Save(session.NewSession("../escape")); err == nil {
		t.Fatal("unsafe ID accepted")
	}
}

func TestStorePreservesUnknownFieldsAndLegacySnapshot(t *testing.T) {
	data := []byte(`{"SessionID":"family","subjects":[{"id":"self"},{"id":"child","future":{"n":9007199254740993}}],"Profile":{"hour":0},"pending_request":{"question":"原问题"},"future_top":{"x":[1,null]}}`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "family.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	store := sessionstore.NewPersistentStore(dir)
	original, ok := store.Peek("family")
	if !ok {
		t.Fatal("legacy snapshot missing on initial load")
	}
	unknown := json.RawMessage(`{"nested":{"large":9007199254740993,"items":[null,{"keep":true}]}}`)
	if err := original.SetField("future_unknown", unknown); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(original); err != nil {
		t.Fatal(err)
	}
	loaded, ok := sessionstore.NewPersistentStore(dir).Peek(original.SessionID)
	if !ok {
		t.Fatal("snapshot missing after reload")
	}
	got, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	// 独立解码输入与重载结果，保留大整数精度，验证首次加载时的未知字段也没有丢失。
	var want, actual map[string]json.RawMessage
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	want["future_unknown"] = unknown
	if err := json.Unmarshal(got, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, actual) {
		t.Fatalf("reloaded snapshot = %s", got)
	}
	value, ok := loaded.Field("future_unknown")
	if !ok || !bytes.Equal(value, unknown) {
		t.Fatalf("unknown field changed: %s", value)
	}
}

// TestNewSessionJSONMatchesLegacyDefaults freezes the old new-session JSON contract.
func TestNewSessionJSONMatchesLegacyDefaults(t *testing.T) {
	const legacy = `{"SessionID":"example","active_focus":{},"Profile":{},"BaziResult":null,"QimenResult":null,"ZiWeiResult":null,"ConversationStage":"collecting","ConversationSummary":"","LastUserQuestion":"","NeedsQimen":false,"Subject":"","routing":{},"last_input":{},"execution":{"turn_context":{},"gate":{"admitted":false}},"domain_states":{"bazi":{},"qimen":{},"ziwei":{}},"manager_context":{},"domain_contexts":{"bazi":{},"qimen":{},"ziwei":{}}}`
	newJSON, err := json.Marshal(session.NewSession("example"))
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual map[string]json.RawMessage
	if err := json.Unmarshal([]byte(legacy), &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(newJSON, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("default snapshot differs from legacy: %s", newJSON)
	}
}
