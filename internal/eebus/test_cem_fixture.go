package eebus

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

func syntheticTariff(id model.TariffIdType, now time.Time) (model.CmdType, model.CmdType) {
	description := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableDescriptionData),
		Filter: []model.FilterType{
			{
				CmdControl: &model.CmdControlType{Delete: new(model.ElementTagType)},
				IncentiveTableDescriptionDataSelectors: &model.IncentiveTableDescriptionDataSelectorsType{
					TariffDescription: &model.TariffDescriptionListDataSelectorsType{TariffId: &id},
				},
			},
			*model.NewFilterTypePartial(),
		},
		IncentiveTableDescriptionData: &model.IncentiveTableDescriptionDataType{
			IncentiveTableDescription: []model.IncentiveTableDescriptionType{{
				TariffDescription: &model.TariffDescriptionDataType{TariffId: &id},
				Tier: []model.IncentiveTableDescriptionTierType{{
					TierDescription: &model.TierDescriptionDataType{
						TierId: util.Ptr(model.TierIdType(1)), TierType: util.Ptr(model.TierTypeType("dynamicCost")),
					},
					BoundaryDescription: []model.TierBoundaryDescriptionDataType{{
						BoundaryId: util.Ptr(model.TierBoundaryIdType(1)), BoundaryType: util.Ptr(model.TierBoundaryTypeType("powerBoundary")),
						BoundaryUnit: util.Ptr(model.UnitOfMeasurementTypeW),
					}},
					IncentiveDescription: []model.IncentiveDescriptionDataType{{
						IncentiveId: util.Ptr(model.IncentiveIdType(1)), IncentiveType: util.Ptr(model.IncentiveTypeType("absoluteCost")),
						Currency: util.Ptr(model.CurrencyType("EUR")), Unit: util.Ptr(model.UnitOfMeasurementType("Wh")),
					}},
				}},
			}},
		},
	}

	slot := func(slotID model.TimeSlotIdType, start, end time.Time, price model.NumberType) model.IncentiveTableIncentiveSlotType {
		return model.IncentiveTableIncentiveSlotType{
			TimeInterval: &model.TimeTableDataType{
				TimeSlotId: &slotID,
				StartTime:  &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType(start.Format(time.RFC3339)))},
				EndTime:    &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType(end.Format(time.RFC3339)))},
			},
			Tier: []model.IncentiveTableTierType{{
				Tier: &model.TierDataType{TierId: util.Ptr(model.TierIdType(1))},
				Boundary: []model.TierBoundaryDataType{{
					BoundaryId: util.Ptr(model.TierBoundaryIdType(1)),
					LowerBoundaryValue: &model.ScaledNumberType{
						Number: util.Ptr(model.NumberType(0)), Scale: util.Ptr(model.ScaleType(0)),
					},
				}},
				Incentive: []model.IncentiveDataType{{
					IncentiveId: util.Ptr(model.IncentiveIdType(1)),
					Value:       &model.ScaledNumberType{Number: &price, Scale: util.Ptr(model.ScaleType(-5))},
				}},
			}},
		}
	}
	split := now.Add(time.Hour)
	table := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableData),
		Filter: []model.FilterType{
			{
				CmdControl: &model.CmdControlType{Delete: new(model.ElementTagType)},
				IncentiveTableDataSelectors: &model.IncentiveTableDataSelectorsType{
					Tariff: &model.TariffListDataSelectorsType{TariffId: &id},
				},
			},
			*model.NewFilterTypePartial(),
		},
		IncentiveTableData: &model.IncentiveTableDataType{IncentiveTable: []model.IncentiveTableType{{
			Tariff: &model.TariffDataType{TariffId: &id},
			IncentiveSlot: []model.IncentiveTableIncentiveSlotType{
				slot(1, now.Add(-time.Minute), split, -10),
				slot(2, split, now.Add(25*time.Hour), 30),
			},
		}}},
	}
	return description, table
}

func checkTestPlan(slots []model.TimeSeriesSlotType, expectedWatts int64) error {
	var end time.Time
	var total time.Duration
	var wattHours float64
	for _, slot := range slots {
		if slot.TimePeriod == nil || slot.TimePeriod.StartTime == nil || slot.Duration == nil ||
			slot.Value == nil || slot.Value.Number == nil {
			return errors.New("returned plan slot lacks start, duration or power")
		}
		start, startErr := slot.TimePeriod.StartTime.GetTime()
		duration, durationErr := slot.Duration.GetTimeDuration()
		if startErr != nil || durationErr != nil || duration <= 0 || (!end.IsZero() && !end.Equal(start)) {
			return errors.New("returned plan has invalid or discontinuous time intervals")
		}
		value := *slot.Value
		if value.Scale == nil {
			value.Scale = util.Ptr(model.ScaleType(0))
		}
		power, err := scaledValue(&value)
		if err != nil || power < 0 {
			return errors.New("returned plan has invalid electrical power")
		}
		total += duration
		end = start.Add(duration)
		wattHours += power * duration.Hours()
	}
	if total != 24*time.Hour {
		return fmt.Errorf("expected a 24h simulator plan, got %s", total)
	}
	if mean := wattHours / total.Hours(); math.Abs(mean-float64(expectedWatts)) > 0.01 {
		return fmt.Errorf("returned plan mean %.2f W, want %d W", mean, expectedWatts)
	}
	return nil
}
