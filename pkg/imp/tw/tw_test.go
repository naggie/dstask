package tw

import (
	"encoding/json"
	"testing"
	"time"
)

func TestGetResolvedTimeUsesCompletionTime(t *testing.T) {
	var task TwTask
	err := json.Unmarshal([]byte(`{
		"description": "Send invoice",
		"status": "completed",
		"end": "20261201T090000Z",
		"modified": "20261203T150000Z"
	}`), &task)
	if err != nil {
		t.Fatal(err)
	}

	want := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	if got := task.GetResolvedTime(); !got.Equal(want) {
		t.Errorf("resolved time = %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
	}
}
