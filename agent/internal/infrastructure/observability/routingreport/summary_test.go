// This test file belongs to the local observability layer.
// It verifies cheap-gate summary aggregation and protects the related contract from regressions.
// It summarizes evidence for operators; it is not an acceptance source by itself.
package routingreport

import (
	"strings"
	"testing"
)

func TestSummarizeCheapGateHits_RollsUpBucketsAndPreview(t *testing.T) {
	raw := strings.Join([]string{
		`{"timestamp":"2026-07-12T01:00:00+08:00","session_id":"s1","primary_domain":"bazi","task_intent":"fortune_followup","decision_source":"cheap_followup_reuse","gate_reason":"cheap_followup_reuse","execution_mode":"reuse_followup","reuse_cached_result":true}`,
		`{"timestamp":"2026-07-12T01:01:00+08:00","session_id":"s2","primary_domain":"bazi","task_intent":"interpret_chart","decision_source":"cheap_followup_reuse","gate_reason":"cheap_followup_reuse","execution_mode":"reuse_followup","reuse_cached_result":true}`,
		`{"timestamp":"2026-07-12T01:02:00+08:00","session_id":"s3","primary_domain":"ziwei","task_intent":"fortune_followup","decision_source":"cheap_followup_reuse","gate_reason":"cheap_followup_reuse","execution_mode":"reuse_followup","reuse_cached_result":true}`,
	}, "\n")

	got, err := SummarizeCheapGateHits(strings.NewReader(raw), 2)
	if err != nil {
		t.Fatalf("SummarizeCheapGateHits() error = %v", err)
	}
	if got.TotalHits != 3 {
		t.Fatalf("TotalHits = %d, want 3", got.TotalHits)
	}
	if len(got.ByPrimaryDomain) != 2 || got.ByPrimaryDomain[0].Value != "bazi" || got.ByPrimaryDomain[0].Count != 2 {
		t.Fatalf("ByPrimaryDomain = %+v, want bazi bucket first with count 2", got.ByPrimaryDomain)
	}
	if len(got.ByTaskIntent) != 2 || got.ByTaskIntent[0].Value != "fortune_followup" || got.ByTaskIntent[0].Count != 2 {
		t.Fatalf("ByTaskIntent = %+v, want fortune_followup bucket first with count 2", got.ByTaskIntent)
	}
	if len(got.Preview) != 2 {
		t.Fatalf("Preview len = %d, want 2", len(got.Preview))
	}
}

func TestSummarizeCheapGateHits_SkipsMalformedLines(t *testing.T) {
	raw := strings.Join([]string{
		`{"primary_domain":"bazi","task_intent":"fortune_followup","decision_source":"cheap_followup_reuse","gate_reason":"cheap_followup_reuse","execution_mode":"reuse_followup"}`,
		`not-json`,
		`{"primary_domain":"ziwei","task_intent":"fortune_followup","decision_source":"cheap_followup_reuse","gate_reason":"cheap_followup_reuse","execution_mode":"reuse_followup"}`,
	}, "\n")

	got, err := SummarizeCheapGateHits(strings.NewReader(raw), 5)
	if err != nil {
		t.Fatalf("SummarizeCheapGateHits() error = %v", err)
	}
	if got.TotalHits != 2 {
		t.Fatalf("TotalHits = %d, want 2", got.TotalHits)
	}
}

func TestSummarizeCheapGateHits_PreviewLimitAndStableBucketOrder(t *testing.T) {
	raw := strings.Join([]string{
		`{"message":"first","primary_domain":"ziwei"}`,
		`not-json`,
		`{"message":"second","primary_domain":"bazi"}`,
		`{"message":"third","primary_domain":"  "}`,
	}, "\n")
	for _, limit := range []int{-1, 0, 2, 10} {
		got, err := SummarizeCheapGateHits(strings.NewReader(raw), limit)
		if err != nil {
			t.Fatalf("limit %d: %v", limit, err)
		}
		want := 0
		if limit > 0 {
			want = limit
			if want > 3 {
				want = 3
			}
		}
		if got.TotalHits != 3 || len(got.Preview) != want {
			t.Fatalf("limit %d: total %d preview %d", limit, got.TotalHits, len(got.Preview))
		}
		if want > 0 && got.Preview[0].Message != "first" {
			t.Fatalf("limit %d: first preview = %+v", limit, got.Preview[0])
		}
		if len(got.ByPrimaryDomain) != 3 ||
			got.ByPrimaryDomain[0].Value != "(empty)" ||
			got.ByPrimaryDomain[1].Value != "bazi" ||
			got.ByPrimaryDomain[2].Value != "ziwei" {
			t.Fatalf("limit %d: buckets = %+v", limit, got.ByPrimaryDomain)
		}
	}
}
