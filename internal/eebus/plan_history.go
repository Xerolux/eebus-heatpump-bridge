package eebus

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

type planRecord struct {
	PlantID     string            `json:"plant_id"`
	PublishedAt time.Time         `json:"published_at"`
	ForecastKWh float64           `json:"forecast_kwh"`
	Profile     []plant.PowerSlot `json:"profile"`
}

func newPlanRecorder(path, plantID string, logger *slog.Logger) (func(time.Time, []plant.PowerSlot), error) {
	if path != "" {
		file, err := openPlanHistory(path)
		if err != nil {
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
	}
	return func(published time.Time, slots []plant.PowerSlot) {
		var forecast float64
		for _, slot := range slots {
			forecast += float64(slot.Power) * slot.End.Sub(slot.Start).Hours() / 1000
		}
		logger.Info("committed power plan published", "plant_id", plantID, "slots", len(slots), "forecast_kwh", forecast)
		if path == "" {
			return
		}
		record := planRecord{PlantID: plantID, PublishedAt: published.UTC(), ForecastKWh: forecast, Profile: slots}
		if err := appendPlanRecord(path, record); err != nil {
			logger.Error("committed power plan history unavailable", "error", err)
		}
	}, nil
}

func openPlanHistory(path string) (*os.File, error) {
	// Reject nonregular paths before opening, including FIFOs and symlinks.
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("plan history must be a regular file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = file.Close()
		return nil, errors.New("plan history must be a private regular file")
	}
	return file, nil
}

func appendPlanRecord(path string, record planRecord) error {
	file, err := openPlanHistory(path)
	if err != nil {
		return err
	}
	writeErr := json.NewEncoder(file).Encode(record)
	var syncErr error
	if writeErr == nil {
		syncErr = file.Sync()
	}
	return errors.Join(writeErr, syncErr, file.Close())
}
