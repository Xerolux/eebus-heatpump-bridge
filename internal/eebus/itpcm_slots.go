package eebus

import (
	"fmt"
	"sort"
	"time"

	"github.com/enbility/spine-go/model"
)

// validateIncentiveSlotTimes checks the time rules on a reconstructed complete
// table. A partial SPINE update must be merged before calling it.
func validateIncentiveSlotTimes(slots []model.IncentiveTableIncentiveSlotType, now time.Time, maxSlots int) error {
	if len(slots) == 0 || len(slots) > maxSlots {
		return fmt.Errorf("incentive slot count %d exceeds allowed range 1–%d", len(slots), maxSlots)
	}
	type interval struct {
		start time.Time
		end   time.Time
	}
	intervals := make([]interval, 0, len(slots))
	ids := make(map[model.TimeSlotIdType]struct{}, len(slots))
	for index, slot := range slots {
		data := slot.TimeInterval
		if data == nil || data.TimeSlotId == nil {
			return fmt.Errorf("slot %d has no interval or slot ID", index)
		}
		if _, exists := ids[*data.TimeSlotId]; exists {
			return fmt.Errorf("duplicate slot ID %d", *data.TimeSlotId)
		}
		ids[*data.TimeSlotId] = struct{}{}
		start, err := readSlotTime(data.StartTime)
		if err != nil {
			return fmt.Errorf("slot %d start: %w", index, err)
		}
		times := interval{start: start}
		if data.EndTime != nil {
			times.end, err = readSlotTime(data.EndTime)
			if err != nil {
				return fmt.Errorf("slot %d end: %w", index, err)
			}
		}
		intervals = append(intervals, times)
	}

	sort.Slice(intervals, func(i, j int) bool { return intervals[i].start.Before(intervals[j].start) })
	for i, current := range intervals[:len(intervals)-1] {
		nextStart := intervals[i+1].start
		if !nextStart.After(current.start) || (!current.end.IsZero() && !current.end.Equal(nextStart)) {
			return fmt.Errorf("incentive slots overlap or have a gap at %s", nextStart)
		}
	}
	start := intervals[0].start
	last := intervals[len(intervals)-1]
	if !last.end.After(last.start) {
		return fmt.Errorf("last incentive slot requires an end after its start")
	}
	if start.After(now) || last.end.Before(now.Add(24*time.Hour)) || last.end.Sub(start) > 168*time.Hour {
		return fmt.Errorf("incentive table must cover now through at least 24 hours and span at most 168 hours")
	}
	return nil
}

func readSlotTime(value *model.AbsoluteOrRecurringTimeType) (time.Time, error) {
	if value == nil || value.DateTime == nil {
		return time.Time{}, fmt.Errorf("absolute UTC timestamp required")
	}
	// This SPINE type represents several alternative formats. ITPCM uses dateTime only.
	if *value != (model.AbsoluteOrRecurringTimeType{DateTime: value.DateTime}) {
		return time.Time{}, fmt.Errorf("dateTime must be the only time field")
	}
	parsed, err := time.Parse(time.RFC3339Nano, string(*value.DateTime))
	if err != nil {
		return time.Time{}, err
	}
	_, offset := parsed.Zone()
	if offset != 0 {
		return time.Time{}, fmt.Errorf("UTC timestamp required")
	}
	return parsed.UTC(), nil
}
