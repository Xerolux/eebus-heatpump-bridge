// Command itpcm-test-hems sends synthetic tariffs to a bridge in simulator mode.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/eebus"
)

func main() {
	cfg := eebus.Config{}
	flag.StringVar(&cfg.IdentityFile, "identity", "test-hems.pem", "private test CEM identity file")
	flag.StringVar(&cfg.PeerSKI, "bridge-ski", "", "SKI of a bridge running against the simulator")
	flag.IntVar(&cfg.Port, "port", 4713, "SHIP port")
	iface := flag.String("interface", "", "optional mDNS interface")
	expected := flag.Int64("expect-watts", 1500, "expected average simulated power")
	timeout := flag.Duration("timeout", 45*time.Second, "transaction timeout")
	flag.Parse()
	if *iface != "" {
		cfg.Interfaces = []string{*iface}
	}
	if *timeout <= 0 || *expected < 0 {
		fmt.Fprintln(os.Stderr, "timeout must be positive and expect-watts must be non-negative")
		os.Exit(2)
	}
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(root, *timeout)
	defer cancel()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := eebus.RunTestCEM(ctx, cfg, logger, *expected); err != nil {
		logger.Error("ITPCM test failed", "error", err)
		os.Exit(1)
	}
}
