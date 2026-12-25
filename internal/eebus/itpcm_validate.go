package eebus

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/enbility/spine-go/model"
)

const (
	maxITPCMTiers = 5
	maxITPCMSlots = 672
)

type tierDefinition struct {
	boundary model.TierBoundaryIdType
	prices   map[model.IncentiveIdType]model.IncentiveTypeType
}

func validateDescription(description model.IncentiveTableDescriptionType) (map[model.TierIdType]tierDefinition, error) {
	if len(description.Tier) == 0 || len(description.Tier) > maxITPCMTiers {
		return nil, errors.New("invalid number of tier descriptions")
	}
	tiers := make(map[model.TierIdType]tierDefinition)
	var currency model.CurrencyType
	var expectedKinds map[model.IncentiveTypeType]bool
	for _, tier := range description.Tier {
		info := tier.TierDescription
		if info == nil || info.TierId == nil || info.TierType == nil || *info.TierType != "dynamicCost" ||
			len(tier.BoundaryDescription) != 1 || len(tier.IncentiveDescription) == 0 || len(tier.IncentiveDescription) > 3 {
			return nil, errors.New("invalid ITPCM tier description")
		}
		boundary := tier.BoundaryDescription[0]
		if boundary.BoundaryId == nil || boundary.BoundaryType == nil || *boundary.BoundaryType != "powerBoundary" ||
			boundary.BoundaryUnit == nil || *boundary.BoundaryUnit != "W" {
			return nil, errors.New("expected a power boundary in W")
		}
		definition := tierDefinition{boundary: *boundary.BoundaryId, prices: make(map[model.IncentiveIdType]model.IncentiveTypeType)}
		kinds := make(map[model.IncentiveTypeType]bool)
		for _, incentive := range tier.IncentiveDescription {
			if incentive.IncentiveId == nil || incentive.IncentiveType == nil || incentive.Unit == nil || kinds[*incentive.IncentiveType] {
				return nil, errors.New("missing or duplicate incentive description")
			}
			switch *incentive.IncentiveType {
			case "absoluteCost":
				if *incentive.Unit != "Wh" || incentive.Currency == nil || *incentive.Currency == "" ||
					(currency != "" && currency != *incentive.Currency) {
					return nil, errors.New("absolute cost must use a common currency per Wh")
				}
				currency = *incentive.Currency
			case "renewableEnergyPercentage":
				if *incentive.Unit != "pct" {
					return nil, errors.New("renewable energy must use pct")
				}
			case "co2Emission":
				if *incentive.Unit != "kg/Wh" {
					return nil, errors.New("CO₂ emissions must use kg/Wh")
				}
			default:
				return nil, errors.New("unsupported incentive type")
			}
			kinds[*incentive.IncentiveType] = true
			definition.prices[*incentive.IncentiveId] = *incentive.IncentiveType
		}
		if !kinds["absoluteCost"] {
			return nil, errors.New("every tier requires an absolute cost")
		}
		if expectedKinds == nil {
			expectedKinds = kinds
		}
		if len(kinds) != len(expectedKinds) {
			return nil, errors.New("inconsistent incentive types across tiers")
		}
		for kind := range kinds {
			if !expectedKinds[kind] {
				return nil, errors.New("inconsistent incentive types across tiers")
			}
		}
		tiers[*info.TierId] = definition
	}
	return tiers, nil
}

func validateCommittedTable(table model.IncentiveTableType, tiers map[model.TierIdType]tierDefinition, now time.Time) error {
	if err := validateIncentiveSlotTimes(table.IncentiveSlot, now, maxITPCMSlots); err != nil {
		return err
	}
	for _, slot := range table.IncentiveSlot {
		if _, err := buildPriceBands(slot.Tier, tiers); err != nil {
			return fmt.Errorf("slot %d: %w", *slot.TimeInterval.TimeSlotId, err)
		}
	}
	return nil
}

type pricedBand struct{ low, high, rate float64 }

func buildPriceBands(tiers []model.IncentiveTableTierType, definitions map[model.TierIdType]tierDefinition) ([]pricedBand, error) {
	if len(tiers) == 0 || len(tiers) > maxITPCMTiers {
		return nil, errors.New("invalid tier count")
	}
	bands := make([]pricedBand, 0, len(tiers))
	for _, tier := range tiers {
		if tier.Tier == nil || tier.Tier.TierId == nil {
			return nil, errors.New("missing tier ID")
		}
		definition, ok := definitions[*tier.Tier.TierId]
		if !ok || len(tier.Boundary) != 1 || len(tier.Incentive) != len(definition.prices) {
			return nil, errors.New("tier does not match its description")
		}
		b := tier.Boundary[0]
		if b.BoundaryId == nil || *b.BoundaryId != definition.boundary {
			return nil, errors.New("boundary does not match its description")
		}
		low, high := math.NaN(), math.Inf(1)
		if b.LowerBoundaryValue != nil {
			var err error
			low, err = scaledValue(b.LowerBoundaryValue)
			if err != nil || low < 0 {
				return nil, errors.New("invalid lower power boundary")
			}
		}
		if b.UpperBoundaryValue != nil {
			var err error
			high, err = scaledValue(b.UpperBoundaryValue)
			if err != nil || high < 0 {
				return nil, errors.New("invalid upper power boundary")
			}
		}
		var rate float64
		for _, incentive := range tier.Incentive {
			if incentive.IncentiveId == nil {
				return nil, errors.New("missing incentive ID")
			}
			kind, ok := definition.prices[*incentive.IncentiveId]
			value, err := scaledValue(incentive.Value)
			if !ok || err != nil || (kind == "renewableEnergyPercentage" && (value < 0 || value > 100)) ||
				(kind == "co2Emission" && value <= 0) {
				return nil, errors.New("invalid incentive value")
			}
			if kind == "absoluteCost" {
				rate = value
			}
		}
		bands = append(bands, pricedBand{low: low, high: high, rate: rate})
	}
	sort.Slice(bands, func(i, j int) bool {
		a, b := bands[i], bands[j]
		aKey, bKey := a.low, b.low
		if math.IsNaN(aKey) {
			aKey = a.high
		}
		if math.IsNaN(bKey) {
			bKey = b.high
		}
		if aKey == bKey {
			return math.IsNaN(a.low) && !math.IsNaN(b.low)
		}
		return aKey < bKey
	})
	next := 0.0
	for i, b := range bands {
		low := b.low
		if math.IsNaN(low) {
			low = next
		}
		high := b.high
		if math.IsInf(high, 1) && i+1 < len(bands) {
			high = bands[i+1].low
		}
		if low != next || math.IsNaN(high) || high <= low {
			return nil, errors.New("tier power ranges overlap or have gaps")
		}
		bands[i].low, bands[i].high = low, high
		next = high
	}
	if !math.IsInf(next, 1) {
		return nil, errors.New("last tier has a finite upper power boundary")
	}
	return bands, nil
}

func scaledValue(value *model.ScaledNumberType) (float64, error) {
	if value == nil || value.Number == nil || value.Scale == nil {
		return 0, errors.New("scaled number and scale required")
	}
	if *value.Number == 0 {
		return 0, nil
	}
	result := float64(*value.Number) * math.Pow10(int(*value.Scale))
	if math.IsInf(result, 0) || result == 0 {
		return 0, errors.New("scaled number is outside representable range")
	}
	return result, nil
}
