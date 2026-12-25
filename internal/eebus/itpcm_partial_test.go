package eebus

import (
	"testing"
	"time"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

func TestCommittedTablePartialWrite(t *testing.T) {
	id := model.TariffIdType(1)
	tariff := &model.TariffDataType{TariffId: &id}
	description := model.IncentiveTableDescriptionType{TariffDescription: &model.TariffDescriptionDataType{TariffId: &id}}
	old := model.IncentiveTableType{Tariff: tariff, IncentiveSlot: []model.IncentiveTableIncentiveSlotType{sampleSlot(1, 3)}}
	patch := sampleSlot(1, 5)
	patch.TimeInterval.StartTime = nil
	patch.TimeInterval.EndTime = nil
	patch.Tier[0].Incentive[0].Value.Scale = nil
	cmd := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableData: &model.IncentiveTableDataType{IncentiveTable: []model.IncentiveTableType{
			{Tariff: tariff, IncentiveSlot: []model.IncentiveTableIncentiveSlotType{patch}},
		}},
	}
	_, result, err := applyCommittedWrite(cmd, description, old)
	if err != nil {
		t.Fatal(err)
	}
	got := result.IncentiveSlot[0].Tier[0].Incentive[0].Value
	if *got.Number != 5 || *got.Scale != -4 {
		t.Fatalf("got %v × 10^%v", *got.Number, *got.Scale)
	}
	if *old.IncentiveSlot[0].Tier[0].Incentive[0].Value.Number != 3 {
		t.Fatal("partial update mutated stored table")
	}
	if err := validateIncentiveSlotTimes(result.IncentiveSlot, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 96); err != nil {
		t.Fatal(err)
	}
}

func TestCommittedDescriptionDeleteAdd(t *testing.T) {
	id := model.TariffIdType(1)
	header := &model.TariffDescriptionDataType{TariffId: &id, TariffWriteable: util.Ptr(true), UpdateRequired: util.Ptr(true)}
	tier := func(id model.TierIdType) model.IncentiveTableDescriptionTierType {
		return model.IncentiveTableDescriptionTierType{TierDescription: &model.TierDescriptionDataType{TierId: &id}}
	}
	description := model.IncentiveTableDescriptionType{TariffDescription: header, Tier: []model.IncentiveTableDescriptionTierType{tier(1), tier(2)}}
	table := model.IncentiveTableType{Tariff: &model.TariffDataType{TariffId: &id}}
	deleteFilter := model.FilterType{
		CmdControl: &model.CmdControlType{Delete: new(model.ElementTagType)},
		IncentiveTableDescriptionDataSelectors: &model.IncentiveTableDescriptionDataSelectorsType{
			TariffDescription: &model.TariffDescriptionListDataSelectorsType{TariffId: &id},
		},
	}
	cmd := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableDescriptionData),
		Filter:   []model.FilterType{deleteFilter, *model.NewFilterTypePartial()},
		IncentiveTableDescriptionData: &model.IncentiveTableDescriptionDataType{
			IncentiveTableDescription: []model.IncentiveTableDescriptionType{
				{TariffDescription: &model.TariffDescriptionDataType{TariffId: &id}, Tier: []model.IncentiveTableDescriptionTierType{tier(3)}},
			},
		},
	}
	result, _, err := applyCommittedWrite(cmd, description, table)
	if err != nil {
		t.Fatal(err)
	}
	if result.TariffDescription != header || len(result.Tier) != 1 || *result.Tier[0].TierDescription.TierId != 3 {
		t.Fatalf("unexpected replacement: %+v", result)
	}

	cmd.Filter[0].IncentiveTableDescriptionDataSelectors.TariffDescription.TariffId = util.Ptr(model.TariffIdType(2))
	if _, _, err := applyCommittedWrite(cmd, description, table); err == nil {
		t.Fatal("mismatched delete selector was accepted")
	}
	cmd.Filter[0] = *model.NewFilterTypePartial()
	cmd.Filter = cmd.Filter[:1]
	cmd.IncentiveTableDescriptionData.IncentiveTableDescription[0].TariffDescription.UpdateRequired = util.Ptr(false)
	if _, _, err := applyCommittedWrite(cmd, description, table); err == nil {
		t.Fatal("CEM patched an Energy Consumer flag")
	}
}

func TestCommittedTableRejectsDuplicateNestedIDs(t *testing.T) {
	tariff := &model.TariffDataType{TariffId: util.Ptr(model.TariffIdType(1))}
	old := model.IncentiveTableType{Tariff: tariff}
	slot := sampleSlot(1, 3)
	slot.Tier[0].Incentive = append(slot.Tier[0].Incentive, slot.Tier[0].Incentive[0])
	update := model.IncentiveTableType{Tariff: tariff, IncentiveSlot: []model.IncentiveTableIncentiveSlotType{slot}}
	if _, err := mergeCommittedTable(old, update, true); err == nil {
		t.Fatal("duplicate incentive ID accepted during replacement")
	}
}

func sampleSlot(id model.TimeSlotIdType, number model.NumberType) model.IncentiveTableIncentiveSlotType {
	return model.IncentiveTableIncentiveSlotType{
		TimeInterval: &model.TimeTableDataType{
			TimeSlotId: &id,
			StartTime:  &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType("2026-01-01T00:00:00Z"))},
			EndTime:    &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType("2026-01-02T00:00:00Z"))},
		},
		Tier: []model.IncentiveTableTierType{{
			Tier: &model.TierDataType{TierId: util.Ptr(model.TierIdType(1))},
			Incentive: []model.IncentiveDataType{{
				IncentiveId: util.Ptr(model.IncentiveIdType(1)),
				Value:       &model.ScaledNumberType{Number: &number, Scale: util.Ptr(model.ScaleType(-4))},
			}},
		}},
	}
}
