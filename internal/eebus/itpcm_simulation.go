package eebus

import (
	"errors"
	"math"
	"sort"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/planner"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	"github.com/enbility/spine-go/model"
)

func simulatePlan(now time.Time, baseline, shift plant.Watts, capacity int, table model.IncentiveTableType,
	definitions map[model.TierIdType]tierDefinition) ([]model.TimeSeriesSlotType, error) {
	type priceWindow struct {
		start, end time.Time
		rates      [3]float64
	}
	windows := make([]priceWindow, 0, len(table.IncentiveSlot))
	power := [3]plant.Watts{baseline - shift, baseline, baseline + shift}
	for _, slot := range table.IncentiveSlot {
		start, err := readSlotTime(slot.TimeInterval.StartTime)
		if err != nil {
			return nil, err
		}
		window := priceWindow{start: start}
		if slot.TimeInterval.EndTime != nil {
			window.end, err = readSlotTime(slot.TimeInterval.EndTime)
			if err != nil {
				return nil, err
			}
		}
		bands, err := buildPriceBands(slot.Tier, definitions)
		if err != nil {
			return nil, err
		}
		for i, watts := range power {
			for _, band := range bands {
				window.rates[i] += max(0, min(float64(watts), band.high)-band.low) * band.rate
			}
		}
		windows = append(windows, window)
	}
	sort.Slice(windows, func(i, j int) bool { return windows[i].start.Before(windows[j].start) })
	for i := range windows[:len(windows)-1] {
		if windows[i].end.IsZero() {
			windows[i].end = windows[i+1].start
		}
	}

	const step = 15 * time.Minute
	var cost [planner.Steps][3]float64
	for i := range cost {
		begin := now.Add(time.Duration(i) * step)
		end := begin.Add(step)
		for _, window := range windows {
			left, right := begin, end
			if window.start.After(left) {
				left = window.start
			}
			if window.end.Before(right) {
				right = window.end
			}
			if hours := right.Sub(left).Hours(); hours > 0 {
				for j, rate := range window.rates {
					cost[i][j] += rate * hours
					if math.IsInf(cost[i][j], 0) || math.IsNaN(cost[i][j]) {
						return nil, errors.New("simulation cost exceeds numeric range")
					}
				}
			}
		}
	}
	adjustments := planner.Preheat(cost, capacity)
	slots := make([]model.TimeSeriesSlotType, 0, len(adjustments))
	for i, adjustment := range adjustments {
		slots = append(slots, planSlot(now.Add(time.Duration(i)*step), step, power[adjustment+1]))
	}
	return slots, nil
}

func powerSlots(slots []model.TimeSeriesSlotType) []plant.PowerSlot {
	result := make([]plant.PowerSlot, 0, len(slots))
	for _, slot := range slots {
		start, startErr := slot.TimePeriod.StartTime.GetTime()
		length, lengthErr := slot.Duration.GetTimeDuration()
		if startErr != nil || lengthErr != nil {
			return nil
		}
		result = append(result, plant.PowerSlot{
			Start: start, End: start.Add(length), Power: plant.Watts(*slot.Value.Number),
		})
	}
	return result
}
