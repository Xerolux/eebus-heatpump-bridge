package eebus

import (
	"bytes"
	"context"
	"crypto/x509"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/simulator"
	"github.com/enbility/ship-go/cert"
)

func testSKI(t *testing.T, file, id string) string {
	t.Helper()
	identity, err := loadIdentity(file, id)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(identity.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	ski, err := cert.SkiFromCertificate(leaf)
	if err != nil {
		t.Fatal(err)
	}
	return ski
}

func TestIdentityPersists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX private key permissions")
	}
	path := filepath.Join(t.TempDir(), "identity.pem")
	first := testSKI(t, path, "bridge")
	if second := testSKI(t, path, "bridge"); second != first {
		t.Fatal("identity changed after reload")
	}
}

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestSHIPReconnect(t *testing.T) {
	iface := os.Getenv("EEBUS_TEST_INTERFACE")
	if iface == "" {
		t.Skip("set EEBUS_TEST_INTERFACE to a multicast-capable test interface")
	}
	a := Config{Port: freePort(t), IdentityFile: filepath.Join(t.TempDir(), "bridge.pem"), Interfaces: []string{iface}}
	b := Config{Port: freePort(t), IdentityFile: filepath.Join(t.TempDir(), "peer.pem"), Interfaces: []string{iface}}
	a.PeerSKI = testSKI(t, b.IdentityFile, "test-cem")
	b.PeerSKI = testSKI(t, a.IdentityFile, "test-bridge")
	logs := new(logBuffer)
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	stopB, err := start(b, "test-cem", logger, true)
	if err != nil {
		t.Fatal(err)
	}
	defer stopB()

	wait := func(message string, count int) {
		t.Helper()
		until := time.Now().Add(12 * time.Second)
		for time.Now().Before(until) {
			if strings.Count(logs.text(), message) >= count {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("missing %q (%d occurrences):\n%s", message, count, logs.text())
	}

	runBridge := func(cfg Config) func() {
		t.Helper()
		stop, err := Start(cfg, "test-bridge", logger)
		if err != nil {
			t.Fatal(err)
		}
		return stop
	}
	initial := a
	initial.PeerSKI = ""
	stopA := runBridge(initial)
	defer func() { stopA() }()
	wait(`"msg":"ship disconnected","peer_ski":"`+b.PeerSKI+`"`, 1)
	if strings.Contains(logs.text(), `"msg":"ship connected"`) {
		t.Fatal("peer connected without explicit trust")
	}
	stopA()
	stopA = runBridge(a)
	for _, peer := range []string{a.PeerSKI, b.PeerSKI} {
		wait(`"msg":"ship connected","peer_ski":"`+peer+`"`, 1)
	}
	wait(`"msg":"ship peer discovered"`, 1)
	wait(`"msg":"spine entity discovered","peer_ski":"`+a.PeerSKI+`","entity_type":"CEM"`, 1)
	wait(`"msg":"spine entity discovered","peer_ski":"`+b.PeerSKI+`","entity_type":"HeatPumpAppliance"`, 1)
	stopA()
	wait(`"msg":"ship disconnected","peer_ski":"`+b.PeerSKI+`"`, 2)
	stopA = runBridge(a)
	for _, peer := range []string{a.PeerSKI, b.PeerSKI} {
		wait(`"msg":"ship connected","peer_ski":"`+peer+`"`, 2)
	}
}

func TestITPCMTestCEM(t *testing.T) {
	iface := os.Getenv("EEBUS_TEST_INTERFACE")
	if iface == "" {
		t.Skip("set EEBUS_TEST_INTERFACE to a multicast-capable test interface")
	}
	a := Config{Port: freePort(t), IdentityFile: filepath.Join(t.TempDir(), "bridge.pem"), Interfaces: []string{iface}}
	b := Config{Port: freePort(t), IdentityFile: filepath.Join(t.TempDir(), "cem.pem"), Interfaces: []string{iface}}
	a.PeerSKI = testSKI(t, b.IdentityFile, "ITPCM-Test-CEM")
	b.PeerSKI = testSKI(t, a.IdentityFile, "itpcm-test-bridge")
	a.ITPCM = &ITPCMConfig{RequestTimeout: 15 * time.Second, UnsolicitedDelay: time.Second}
	logs := new(logBuffer)
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	stopBridge, err := StartWithObserver(a, "itpcm-test-bridge", logger, &simulator.Simulator{
		Power: 1500, ShiftWatts: 250, StorageQuarters: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stopBridge()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := RunTestCEM(ctx, b, logger, 1500); err != nil {
		t.Fatalf("%v\n%s", err, logs.text())
	}
	t.Log(logs.text())
}
