package homeassistant

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLeaseTransport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX private key permissions")
	}
	dir := t.TempDir()
	write := func(name, value string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	key := strings.Repeat("c", 43)
	nonce := strings.Repeat("n", 43)
	var posts atomic.Int32
	var redirect atomic.Bool
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/idm_heatpump/bridge/v1/lab/limit" || r.Header.Get("X-IDM-Control-Key") != key || r.Header.Get("X-IDM-Bridge-Key") != "" {
			t.Error("wrong credential or path")
			w.WriteHeader(403)
			return
		}
		if redirect.Load() {
			http.Redirect(w, r, "/other", 307)
			return
		}
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]any{"nonce": nonce, "limit_w": 3200, "lease_seconds": 300, "release_pending": false, "lease_protocol": 1})
			return
		}
		posts.Add(1)
		if r.Header.Get("X-IDM-Nonce") != nonce || len(r.Header.Get("X-IDM-Lease")) != 32 || r.Header.Get("X-IDM-Limit-W") != "3200" {
			t.Error("bad command")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"operation": "acquire", "limit_w": 3200, "lease_seconds": 300})
	}))
	defer peer.Close()
	cfg := IDMConfig{URL: peer.URL, EntryID: "lab", KeyFile: write("read", strings.Repeat("r", 43))}
	cc := ControlConfig{Enabled: true, KeyFile: write("control", key), CAFile: write("ca", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: peer.Certificate().Raw})))}
	status := t.TempDir()
	observer, err := NewIDM(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewControl(cfg, cc, observer, dir); err == nil {
		t.Fatal("keys in public status directory")
	}
	plain := cfg
	plain.URL = "http://127.0.0.1"
	if _, err := NewControl(plain, cc, observer, status); err == nil {
		t.Fatal("plaintext accepted")
	}
	same := cc
	same.KeyFile = cfg.KeyFile
	if _, err := NewControl(cfg, same, observer, status); err == nil {
		t.Fatal("shared key accepted")
	}
	c, err := NewControl(cfg, cc, observer, status)
	if err != nil {
		t.Fatal(err)
	}
	if c.Command("acquire", 4200) == nil {
		t.Fatal("server ceiling mismatch")
	}
	redirect.Store(true)
	if c.Command("acquire", 3200) == nil {
		t.Fatal("redirect accepted")
	}
	redirect.Store(false)
	if posts.Load() != 0 || c.Command("acquire", 3200) != nil || posts.Load() != 1 {
		t.Fatal("unexpected write count")
	}
	if err := os.Chmod(cc.KeyFile, 0644); err != nil {
		t.Fatal(err)
	}
	if c.Command("renew", 3200) == nil || posts.Load() != 1 {
		t.Fatal("insecure key used")
	}
}
