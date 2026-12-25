package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestObserveOnce(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	if err := run(context.Background(), "../../config.example.yaml", true, logger); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	var startup struct {
		Mode   string
		Source string
	}
	if err := decoder.Decode(&startup); err != nil {
		t.Fatal(err)
	}
	if startup.Mode != "observe_only" || startup.Source != "simulator" {
		t.Fatalf("unexpected startup: %+v", startup)
	}
	var observation struct {
		Power int `json:"electrical_power_w"`
	}
	if err := decoder.Decode(&observation); err != nil || observation.Power != 1500 {
		t.Fatalf("observation = %+v, err = %v", observation, err)
	}
}

func TestRejectWriteMode(t *testing.T) {
	input := "plant_id: demo\nmode: write\npoll_interval: 10s\nsimulator:\n  electrical_power_w: 1500\n"
	if _, err := readConfig(strings.NewReader(input)); err == nil {
		t.Fatal("write mode accepted")
	}
}
