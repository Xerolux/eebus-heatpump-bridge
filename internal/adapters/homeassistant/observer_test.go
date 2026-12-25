package homeassistant

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/states/sensor.hp_power" ||
			r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("incorrect Home Assistant request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"state":"1.25","last_reported":"2026-01-01T00:00:05Z","last_updated":"2026-01-01T00:00:00Z","attributes":{"unit_of_measurement":"kW"}}`)
	}))
	defer server.Close()
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("test-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	observer, err := New(Config{URL: server.URL, TokenFile: token, PowerEntity: "sensor.hp_power"})
	if err != nil {
		t.Fatal(err)
	}
	state, err := observer.ReadState(context.Background())
	if err != nil || state.ElectricalPower != 1250 || state.ObservedAt != time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC) {
		t.Fatalf("read = %+v, %v", state, err)
	}
}

func TestIDMReadUsesOnlyScopedKey(t *testing.T) {
	key := strings.Repeat("a", 43)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/idm_heatpump/bridge/v1/plant/power" ||
			r.Header.Get("X-IDM-Bridge-Key") != key || r.Header.Get("Authorization") != "" {
			t.Error("expected a GET with only the IDM key")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"electrical_power_w":4090,"observed_at":"2026-01-01T00:00:05Z"}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "idm-key")
	if err := os.WriteFile(path, []byte(key), 0600); err != nil {
		t.Fatal(err)
	}
	observer, err := NewIDM(IDMConfig{URL: server.URL, KeyFile: path, EntryID: "plant"})
	if err != nil {
		t.Fatal(err)
	}
	state, err := observer.ReadState(context.Background())
	if err != nil || state.ElectricalPower != 4090 {
		t.Fatalf("read = %+v, %v", state, err)
	}
	if _, err := NewIDM(IDMConfig{URL: "http://idm.lan", KeyFile: path, EntryID: "plant"}); err == nil {
		t.Fatal("accepted insecure LAN URL")
	}
}
