package eebus

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

func TestPlanRecorderAppendsAcrossRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX private file permissions")
	}
	path := filepath.Join(t.TempDir(), "plans.jsonl")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 2 {
		record, err := newPlanRecorder(path, "demo", logger)
		if err != nil {
			t.Fatal(err)
		}
		start := now.Add(time.Duration(i) * time.Hour)
		record(start, []plant.PowerSlot{{Start: start, End: start.Add(time.Hour), Power: 1500}})
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	for i := range 2 {
		var got planRecord
		if err := decoder.Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.PlantID != "demo" || got.ForecastKWh != 1.5 || !got.PublishedAt.Equal(now.Add(time.Duration(i)*time.Hour)) ||
			len(got.Profile) != 1 || got.Profile[0].Power != 1500 {
			t.Fatalf("incorrect record: %+v", got)
		}
	}
	var extra planRecord
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("unexpected trailing data: %v", err)
	}
}
