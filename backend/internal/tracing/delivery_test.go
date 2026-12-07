package tracing

import (
	"context"
	"encoding/json"
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"testing"
)

func TestDeliveryWithoutAssignmentsAndOldTrace(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{{"clarification", "needs_input"}, {"ask_missing_profile", "needs_input"}, {"routing_error", "undelivered"}, {"guardrail_blocked", "undelivered"}, {"agent_reading", "unknown"}} {
		tr := &TurnTrace{Status: "ok", TurnType: tc.kind}
		tr.FinishLocalDelivery(tc.kind)
		if tr.Delivery.Outcome != tc.want {
			t.Fatal(tc, tr.Delivery)
		}
	}
	var old TurnTrace
	if err := json.Unmarshal([]byte(`{"trace_id":"old","status":"ok","turn_type":"agent_reading"}`), &old); err != nil || old.BuildRunInspection().Delivery != nil {
		t.Fatal("legacy trace gained delivery evidence")
	}
}

func TestDirectLookupDelivery(t *testing.T) {
	for _, found := range []bool{true, false} {
		ctx, root := NewRealTracer(nil).StartTrace(context.Background(), "chat.turn")
		s := contracts.AssignmentStatus{SubjectID: "s", OwnerID: "v", State: "succeeded", Coverage: "covered"}
		want := "delivered"
		if !found {
			s.State, s.Coverage, s.Reason = "blocked", "missing", "field_missing"
			want = "undelivered"
		}
		BindLocalTask(ctx, s, "direct_lookup", "日主", "本人")
		tr := TraceFromContext(ctx)
		tr.FinishLocalDelivery("agent_reading")
		root.End()
		if tr.Delivery.Outcome != want || tr.Delivery.Tasks[0].Attempt != 0 {
			t.Fatal(tr.Delivery)
		}
	}
}
