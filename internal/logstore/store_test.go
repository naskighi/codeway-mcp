package logstore

import (
	"strings"
	"testing"
	"time"
)

func TestLogStore_RecordQueryPruneMetricsAndSubscribe(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ch, unsub := st.Subscribe()
	defer unsub()

	now := time.Now().UTC()
	st.Record(LogEntry{
		ID:        "e-new-1",
		Timestamp: now.Format(time.RFC3339Nano),
		Type:      "code_exec",
		Profile:   "dev",
		Result:    "success",
	})
	st.Record(LogEntry{
		ID:        "e-new-2",
		Timestamp: now.Add(-1 * time.Minute).Format(time.RFC3339Nano),
		Type:      "tool_call",
		Profile:   "dev",
		Server:    "db",
		Tool:      "query",
		Result:    "error",
	})
	st.Record(LogEntry{
		ID:        "e-old",
		Timestamp: now.Add(-40 * 24 * time.Hour).Format(time.RFC3339Nano),
		Type:      "process",
		Server:    "db",
		Event:     "started",
	})

	// Live subscriber received events
	select {
	case got := <-ch:
		if got.ID != "e-new-1" {
			t.Fatalf("expected first live event e-new-1, got %q", got.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for live log entry")
	}

	// GetByID
	found, err := st.GetByID("e-new-2")
	if err != nil || found == nil || found.Server != "db" {
		t.Fatalf("GetByID failed: %+v, err=%v", found, err)
	}
	missing, err := st.GetByID("does-not-exist")
	if err != nil || missing != nil {
		t.Fatalf("expected nil for missing ID, got %+v, err=%v", missing, err)
	}

	// Query with filters
	errEntries, err := st.Query(QueryFilters{Profile: "dev", Result: "error"})
	if err != nil || len(errEntries) != 1 || errEntries[0].ID != "e-new-2" {
		t.Fatalf("unexpected filtered query result: %+v, err=%v", errEntries, err)
	}

	// Activity metrics
	metrics, err := st.QueryActivityMetrics("hour")
	if err != nil {
		t.Fatalf("QueryActivityMetrics failed: %v", err)
	}
	if metrics.TotalOneShot != 1 || metrics.TotalToolCalls != 1 {
		t.Fatalf("unexpected metrics totals: %+v", metrics)
	}

	// Prune removes only entries older than 30 days
	pruned, err := st.Prune(30)
	if err != nil || pruned != 1 {
		t.Fatalf("expected 1 pruned entry, got %d (err=%v)", pruned, err)
	}
	oldAfter, _ := st.GetByID("e-old")
	if oldAfter != nil {
		t.Fatalf("expected e-old to be pruned")
	}
}

func TestLogStore_TokenSavings(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	st.Record(LogEntry{
		ID:              "tc-1",
		Timestamp:       now.Add(-2 * time.Minute).Format(time.RFC3339Nano),
		Type:            "tool_call",
		ResponsePayload: strings.Repeat("a", 2000),
	})
	st.Record(LogEntry{
		ID:              "tc-2",
		Timestamp:       now.Add(-1 * time.Minute).Format(time.RFC3339Nano),
		Type:            "tool_call",
		ResponsePayload: strings.Repeat("b", 2000),
	})
	st.Record(LogEntry{
		ID:              "ce-1",
		Timestamp:       now.Format(time.RFC3339Nano),
		Type:            "code_exec",
		ResponsePayload: strings.Repeat("c", 400),
	})

	metrics, err := st.QueryActivityMetrics("hour")
	if err != nil {
		t.Fatalf("QueryActivityMetrics failed: %v", err)
	}
	if metrics.TokenSavings == nil {
		t.Fatalf("expected TokenSavings to be populated")
	}
	if metrics.TokenSavings.PayloadTokensSaved != 900 || metrics.TokenSavings.PayloadReductionPct != 90 || metrics.TokenSavings.TurnsSaved != 1 {
		t.Fatalf("unexpected TokenSavings: %+v", metrics.TokenSavings)
	}
}
