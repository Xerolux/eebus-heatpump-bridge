package eebus

import (
	"testing"
	"time"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

func TestSimulationUsesTariffPrices(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cheap := sampleSlot(1, -3)
	cheap.TimeInterval.EndTime = nil
	expensive := sampleSlot(2, 8)
	expensive.TimeInterval.StartTime.DateTime = util.Ptr(model.DateTimeType("2026-01-01T00:15:00Z"))
	for _, slot := range []*model.IncentiveTableIncentiveSlotType{&cheap, &expensive} {
		slot.Tier[0].Boundary = []model.TierBoundaryDataType{{
			BoundaryId: util.Ptr(model.TierBoundaryIdType(1)),
			LowerBoundaryValue: &model.ScaledNumberType{
				Number: util.Ptr(model.NumberType(0)), Scale: util.Ptr(model.ScaleType(0)),
			},
		}}
	}
	data := model.IncentiveTableType{IncentiveSlot: []model.IncentiveTableIncentiveSlotType{cheap, expensive}}
	tiers := map[model.TierIdType]tierDefinition{1: {boundary: 1, prices: map[model.IncentiveIdType]model.IncentiveTypeType{1: "absoluteCost"}}}
	if err := validateCommittedTable(data, tiers, now); err != nil {
		t.Fatal(err)
	}
	slots, err := simulatePlan(now, 1500, 250, 1, data, tiers)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 96 || *slots[0].Value.Number != 1750 {
		t.Fatal("solver did not preheat during the cheap quarter hour")
	}
	var sum model.NumberType
	for _, slot := range slots {
		sum += *slot.Value.Number
	}
	if sum != 96*1500 {
		t.Fatal("solver changed total consumption")
	}
}
