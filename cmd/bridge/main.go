package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/homeassistant"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/simulator"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/eebus"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	"gopkg.in/yaml.v3"
)

type config struct {
	Control       *homeassistant.ControlConfig `yaml:"experimental_4108"`
	IDM           *homeassistant.IDMConfig     `yaml:"idm_bridge"`
	HomeAssistant *homeassistant.Config        `yaml:"home_assistant"`
	EEBUS         *eebus.Config                `yaml:"eebus"`
	PlantID       string                       `yaml:"plant_id"`
	Mode          string                       `yaml:"mode"`
	PollInterval  time.Duration                `yaml:"poll_interval"`
	Simulator     struct {
		PowerWatts      *plant.Watts `yaml:"electrical_power_w"`
		ShiftWatts      plant.Watts  `yaml:"shift_w"`
		StorageQuarters int          `yaml:"storage_quarters"`
	} `yaml:"simulator"`
}

func readConfig(input io.Reader) (config, error) {
	var cfg config
	decoder := yaml.NewDecoder(input)
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return cfg, errors.New("expected exactly one YAML document")
	}
	if cfg.PlantID == "" || (cfg.Mode != "observe_only" && cfg.Mode != "lpc_shadow" && cfg.Mode != "lpc_control") || cfg.PollInterval <= 0 {
		return cfg, errors.New("plant_id, mode observe_only, lpc_shadow or lpc_control and positive poll_interval are required")
	}
	if (cfg.HomeAssistant != nil && (cfg.Simulator.PowerWatts != nil || cfg.IDM != nil)) || (cfg.IDM != nil && cfg.Simulator.PowerWatts != nil) {
		return cfg, errors.New("configure one observation source")
	}
	if cfg.HomeAssistant == nil && cfg.IDM == nil && (cfg.Simulator.PowerWatts == nil || *cfg.Simulator.PowerWatts < 0) {
		return cfg, errors.New("simulator.electrical_power_w must be non-negative")
	}
	if cfg.Simulator.PowerWatts != nil &&
		(cfg.Simulator.ShiftWatts < 0 || cfg.Simulator.ShiftWatts > *cfg.Simulator.PowerWatts ||
			cfg.Simulator.StorageQuarters < 0 || cfg.Simulator.StorageQuarters > 96 ||
			(cfg.Simulator.ShiftWatts == 0) != (cfg.Simulator.StorageQuarters == 0)) {
		return cfg, errors.New("simulator flexibility requires shift_w within baseline power and storage_quarters between 1 and 96")
	}
	if cfg.Mode != "lpc_control" && cfg.Control != nil {
		return cfg, errors.New("experimental_4108 requires lpc_control")
	}
	if cfg.Mode == "lpc_control" && (cfg.Control == nil || !cfg.Control.Enabled || cfg.Control.KeyFile == "" || cfg.PollInterval > 10*time.Second || cfg.PollInterval < time.Second) {
		return cfg, errors.New("lpc_control requires experimental_4108.enabled, control_key_file and 1s..10s polling")
	}
	if cfg.Mode != "observe_only" && (cfg.IDM == nil || cfg.EEBUS == nil || cfg.EEBUS.LPC == nil || cfg.EEBUS.LPC.StatusDir == "" || cfg.EEBUS.ITPCM != nil || cfg.PollInterval > time.Minute) {
		return cfg, errors.New("lpc_shadow requires idm_bridge, LPC with status_dir, poll_interval <= 1m and no ITPCM")
	}
	if cfg.EEBUS != nil {
		if err := cfg.EEBUS.Validate(); err != nil {
			return cfg, err
		}
		if cfg.Mode == "lpc_control" && (*cfg.EEBUS.LPC.Failsafe < 1000 || *cfg.EEBUS.LPC.Failsafe > 20000) {
			return cfg, errors.New("control requires failsafe_w matching the authorized HA limit (1000..20000)")
		}
		if cfg.Mode == "observe_only" && cfg.EEBUS.LPC != nil && (cfg.Simulator.PowerWatts == nil || *cfg.Simulator.PowerWatts > cfg.EEBUS.LPC.Nominal-cfg.Simulator.ShiftWatts) {
			return cfg, errors.New("LPC requires a simulator with peak power within nominal_w")
		}
	}
	return cfg, nil
}

func run(ctx context.Context, path string, once bool, logger *slog.Logger) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	cfg, err := readConfig(file)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	var observer plant.Observer
	source := "simulator"
	if cfg.IDM != nil {
		observer, err = homeassistant.NewIDM(*cfg.IDM)
		if err != nil {
			return err
		}
		source = "idm_bridge"
	} else if cfg.HomeAssistant != nil {
		observer, err = homeassistant.New(*cfg.HomeAssistant)
		if err != nil {
			return err
		}
		source = "home_assistant"
	} else {
		observer = &simulator.Simulator{
			Power: *cfg.Simulator.PowerWatts, ShiftWatts: cfg.Simulator.ShiftWatts,
			StorageQuarters: cfg.Simulator.StorageQuarters,
		}
	}
	if cfg.Mode != "observe_only" {
		if once {
			return errors.New("lpc_shadow requires continuous operation")
		}
		key, err := os.Stat(cfg.IDM.KeyFile)
		if err != nil {
			return err
		}
		target := filepath.Join(cfg.EEBUS.LPC.StatusDir, "lpc-status.json")
		if info, err := os.Stat(target); err == nil && os.SameFile(info, key) {
			return errors.New("LPC status and IDM key must use different files")
		}
		observer.(*homeassistant.Observer).StatusFile = target
		shadow := &plant.Shadow{Observer: observer}
		if cfg.Mode == "lpc_control" {
			writer, err := homeassistant.NewControl(*cfg.IDM, *cfg.Control, observer.(*homeassistant.Observer), cfg.EEBUS.LPC.StatusDir)
			if err != nil {
				return err
			}
			if _, err := shadow.ReadState(ctx); err != nil {
				return errors.New("cannot establish initial HA power observation")
			}
			observer = &plant.Controlled{Shadow: shadow, Writer: writer}
			logger.Warn("experimental LPC control enabled: can stop the compressor", "authorized_w", *cfg.EEBUS.LPC.Failsafe)
		} else {
			observer = shadow
		}
	}
	if cfg.EEBUS != nil && !once {
		stop, err := eebus.StartWithObserver(*cfg.EEBUS, cfg.PlantID, logger, observer)
		if err != nil {
			return fmt.Errorf("start EEBUS: %w", err)
		}
		defer stop()
	}
	caps, err := observer.Capabilities(ctx)
	if err != nil {
		return err
	}
	logger.Info("bridge started", "plant_id", cfg.PlantID, "mode", cfg.Mode,
		"source", source, "reports_electrical_power", caps.ReportsElectricalPower)

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()
	for {
		state, err := observer.ReadState(ctx)
		if err != nil {
			if once {
				return err
			}
			if ctx.Err() != nil {
				return nil
			}
			logger.Warn("plant observation unavailable", "error", err)
		} else {
			logger.Info("plant observation", "observed_at", state.ObservedAt,
				"electrical_power_w", state.ElectricalPower)
		}
		if once {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func main() {
	path := flag.String("config", "config.example.yaml", "configuration file")
	once := flag.Bool("once", false, "observe once and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, *path, *once, logger); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("bridge failed", "error", err)
		os.Exit(1)
	}
}
