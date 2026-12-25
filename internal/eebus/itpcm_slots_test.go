package eebus

import (
	"testing"
	"time"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

func TestValidateIncentiveSlotTimes(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	slot := func(id model.TimeSlotIdType, start, end string) model.IncentiveTableIncentiveSlotType {
		data := &model.TimeTableDataType{
			TimeSlotId: &id,
			StartTime:  &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType(start))},
		}
		if end != "" {
			data.EndTime = &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType(end))}
		}
		return model.IncentiveTableIncentiveSlotType{TimeInterval: data}
	}
	first := slot(1, "2026-01-01T00:00:00Z", "")
	last := slot(2, "2026-01-01T12:00:00Z", "2026-01-02T00:00:00Z")
	for _, tc := range []struct {
		name  string
		slots []model.IncentiveTableIncentiveSlotType
		valid bool
	}{
		{"gapless with implicit end", []model.IncentiveTableIncentiveSlotType{last, first}, true},
		{"too few hours", []model.IncentiveTableIncentiveSlotType{slot(1, "2026-01-01T00:00:00Z", "2026-01-01T23:59:59Z")}, false},
		{"too many hours", []model.IncentiveTableIncentiveSlotType{slot(1, "2026-01-01T00:00:00Z", "2026-01-08T00:00:01Z")}, false},
		{"missing last end", []model.IncentiveTableIncentiveSlotType{first}, false},
		{"overlap", []model.IncentiveTableIncentiveSlotType{slot(1, "2026-01-01T00:00:00Z", "2026-01-01T13:00:00Z"), last}, false},
		{"gap", []model.IncentiveTableIncentiveSlotType{slot(1, "2026-01-01T00:00:00Z", "2026-01-01T11:00:00Z"), last}, false},
		{"duplicate slot ID", []model.IncentiveTableIncentiveSlotType{first, slot(1, "2026-01-01T12:00:00Z", "2026-01-02T00:00:00Z")}, false},
		{"future start", []model.IncentiveTableIncentiveSlotType{last}, false},
		{"non-UTC", []model.IncentiveTableIncentiveSlotType{slot(1, "2026-01-01T01:00:00+01:00", "2026-01-02T00:00:00Z")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateIncentiveSlotTimes(tc.slots, now, 96); (err == nil) != tc.valid {
				t.Fatalf("validateIncentiveSlotTimes() = %v, want valid=%v", err, tc.valid)
			}
		})
	}
}
