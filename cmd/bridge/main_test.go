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

func TestLPCConfig(t *testing.T) {
	const valid = `plant_id: demo
mode: observe_only
poll_interval: 1s
simulator: {electrical_power_w: 6500}
eebus:
  port: 4712
  identity_file: .local/ship.pem
  peer_ski: "0123456789abcdef0123456789abcdef01234567"
  lpc: {nominal_w: 8000, failsafe_w: 4200, failsafe_duration: 2h}
`
	if _, err := readConfig(strings.NewReader(valid)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"simulator: {electrical_power_w: 6500}", "home_assistant: {}"},
		{"simulator: {electrical_power_w: 6500}", "idm_bridge: {}"},
		{"0123456789abcdef0123456789abcdef01234567", ""},
		{"8000", "6000"}, {"4200", "9000"}, {"failsafe_w: 4200,", ""}, {"2h", "25h"}, {"2h", "1h"},
	} {
		if _, err := readConfig(strings.NewReader(strings.Replace(valid, change[0], change[1], 1))); err == nil {
			t.Fatal(change)
		}
	}
}

func TestShadowRequiresExplicitIsolation(t *testing.T) {
	const input = `plant_id: demo
mode: lpc_shadow
poll_interval: 1s
idm_bridge: {url: "https://example.invalid", key_file: .local/key, entry_id: lab}
eebus:
  port: 4712
  identity_file: .local/ship.pem
  peer_ski: "0123456789abcdef0123456789abcdef01234567"
  lpc: {nominal_w: 8000, failsafe_w: 4200, failsafe_duration: 2h, status_dir: .local/status}
`
	if _, err := readConfig(strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(input, "lpc_shadow", "observe_only", 1), strings.Replace(input, ", status_dir: .local/status", "", 1), input + "  itpcm: {}\n", strings.Replace(input, "1s", "61s", 1)} {
		if _, err := readConfig(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid shadow settings")
		}
	}
}

func TestControlRequiresExplicitConsent(t *testing.T) {
	const input = `plant_id: demo
mode: lpc_control
poll_interval: 1s
experimental_4108: {enabled: true, control_key_file: .local/control}
idm_bridge: {url: "https://example.invalid", key_file: .local/key, entry_id: lab}
eebus:
  port: 4712
  identity_file: .local/ship.pem
  peer_ski: "0123456789abcdef0123456789abcdef01234567"
  lpc: {nominal_w: 8000, failsafe_w: 4200, failsafe_duration: 2h, status_dir: .local/status}
`
	if _, err := readConfig(strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"enabled: true", "enabled: false"}, {"lpc_control", "lpc_shadow"}, {"lpc_control", "observe_only"}, {"4200", "0"}, {"1s", "11s"}, {"0123456789abcdef0123456789abcdef01234567", ""}, {"control_key_file: .local/control", "control_key_file: ''"}} {
		if _, err := readConfig(strings.NewReader(strings.Replace(input, change[0], change[1], 1))); err == nil {
			t.Fatal(change)
		}
	}
}
