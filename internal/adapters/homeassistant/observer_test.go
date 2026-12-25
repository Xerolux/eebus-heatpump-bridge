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
	stamp := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/idm_heatpump/bridge/v1/plant/power" ||
			r.Header.Get("X-IDM-Bridge-Key") != key || r.Header.Get("Authorization") != "" {
			t.Error("expected a GET with only the IDM key")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"electrical_power_w":4090,"observed_at":"%s"}`, stamp.Format(time.RFC3339))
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
	if err != nil || state.ElectricalPower != 4090 || !state.ObservedAt.Equal(stamp) {
		t.Fatalf("read = %+v, %v", state, err)
	}
	if _, err := NewIDM(IDMConfig{URL: "http://idm.lan", KeyFile: path, EntryID: "plant"}); err == nil {
		t.Fatal("accepted insecure LAN URL")
	}
}

func TestRotateScopedKeyWhileRunning(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stamp := time.Now()
		switch r.Header.Get("X-IDM-Bridge-Key") {
		case strings.Repeat("b", 43):
		case strings.Repeat("c", 43):
			stamp = stamp.Add(-61 * time.Second)
		case strings.Repeat("d", 43):
			stamp = stamp.Add(time.Hour)
		default:
			w.WriteHeader(401)
			return
		}
		fmt.Fprintf(w, `{"electrical_power_w":0,"observed_at":"%s"}`, stamp.Format(time.RFC3339))
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "key")
	replace := func(value string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	replace(strings.Repeat("a", 43))
	obs, err := NewIDM(IDMConfig{URL: server.URL, KeyFile: file, EntryID: "lab"})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "b", "c", "d", "", "b"} {
		replace(strings.Repeat(key, 43))
		_, err = obs.ReadState(context.Background())
		if (err == nil) != (key == "b") {
			t.Fatalf("unexpected rotation result: %v", err)
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err = obs.ReadState(context.Background()); err == nil {
		t.Fatal("reused removed key")
	}
}
