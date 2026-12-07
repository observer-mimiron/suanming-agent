package routingreport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheapGateReporter_RecordAndSummarize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cheap-gate", "hits.jsonl")
	reporter := NewCheapGateReporter(path)
	hits := []CheapGateHit{
		{Message: "first", SessionID: "sess", TraceID: "trace", PrimaryDomain: "bazi", TaskIntent: "fortune_followup", GateReason: "cheap_followup_reuse", ExecutionMode: "reuse_followup", ReuseCachedResult: true, ReuseSessionProfile: true},
		{Message: "ignored", GateReason: "another_reason"},
		{Message: "second", PrimaryDomain: "ziwei", GateReason: "cheap_followup_reuse"},
	}
	for _, hit := range hits {
		if err := reporter.Record(hit); err != nil {
			t.Fatalf("Record(%q): %v", hit.Message, err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want two matching hits", len(lines))
	}
	var first CheapGateHit
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.Timestamp); err != nil {
		t.Fatalf("invalid timestamp %q: %v", first.Timestamp, err)
	}
	if first.Message != "first" || first.SessionID != "sess" || first.TraceID != "trace" ||
		first.PrimaryDomain != "bazi" || first.TaskIntent != "fortune_followup" ||
		first.GateReason != "cheap_followup_reuse" || first.DecisionSource != "cheap_followup_reuse" ||
		first.ExecutionMode != "reuse_followup" || !first.ReuseCachedResult || !first.ReuseSessionProfile {
		t.Fatalf("first hit = %+v", first)
	}
	report, err := SummarizeCheapGateHits(strings.NewReader(string(raw)), 1)
	if err != nil {
		t.Fatal(err)
	}
	if report.TotalHits != 2 || len(report.Preview) != 1 || report.Preview[0] != first ||
		len(report.ByPrimaryDomain) != 2 || report.ByPrimaryDomain[0].Value != "bazi" ||
		report.ByDecisionSource[0].Count != 2 {
		t.Fatalf("report = %+v", report)
	}
}

func TestCheapGateReporter_RecordDisabledAndWriteError(t *testing.T) {
	var disabled *CheapGateReporter
	if err := disabled.Record(CheapGateHit{GateReason: "cheap_followup_reuse"}); err != nil {
		t.Fatalf("disabled Record: %v", err)
	}
	if NewCheapGateReporter("") != nil {
		t.Fatal("empty path must disable reporting")
	}
	reporter := NewCheapGateReporter(t.TempDir())
	if err := reporter.Record(CheapGateHit{GateReason: "cheap_followup_reuse"}); err == nil {
		t.Fatal("writing to a directory must fail")
	}
}
