package eebus

import (
	"errors"
	"fmt"
	"slices"

	"github.com/enbility/spine-go/model"
)

// mergeCommittedDescription applies CEM-owned fields only. Tariff flags and
// scope are owned by the Energy Consumer, including during delete-add.
func mergeCommittedDescription(current, update model.IncentiveTableDescriptionType, replace bool) (model.IncentiveTableDescriptionType, error) {
	if current.TariffDescription == nil || update.TariffDescription == nil ||
		!sameID(current.TariffDescription.TariffId, update.TariffDescription.TariffId) {
		return model.IncentiveTableDescriptionType{}, errors.New("description tariff ID does not match the committed tariff")
	}
	if !onlyID(update.TariffDescription) {
		return model.IncentiveTableDescriptionType{}, errors.New("CEM must only supply the tariff ID in tariffDescription")
	}
	base := current.Tier
	if replace {
		base = nil
	}
	tiers, err := mergeByID(base, update.Tier, func(t model.IncentiveTableDescriptionTierType) *model.TierIdType {
		if t.TierDescription == nil {
			return nil
		}
		return t.TierDescription.TierId
	}, mergeTierDescription)
	if err != nil {
		return model.IncentiveTableDescriptionType{}, fmt.Errorf("tier descriptions: %w", err)
	}
	current.Tier = tiers
	return current, nil
}

func onlyID(d *model.TariffDescriptionDataType) bool {
	return *d == (model.TariffDescriptionDataType{TariffId: d.TariffId})
}

func mergeTierDescription(old, patch model.IncentiveTableDescriptionTierType) (model.IncentiveTableDescriptionTierType, error) {
	info := overlay(old.TierDescription, patch.TierDescription, func(to *model.TierDescriptionDataType, from model.TierDescriptionDataType) {
		set(&to.TierType, from.TierType)
		set(&to.Label, from.Label)
		set(&to.Description, from.Description)
	})
	boundaries, err := mergeByID(old.BoundaryDescription, patch.BoundaryDescription, func(b model.TierBoundaryDescriptionDataType) *model.TierBoundaryIdType {
		return b.BoundaryId
	}, func(a, b model.TierBoundaryDescriptionDataType) (model.TierBoundaryDescriptionDataType, error) {
		set(&a.BoundaryId, b.BoundaryId)
		set(&a.BoundaryType, b.BoundaryType)
		set(&a.BoundaryUnit, b.BoundaryUnit)
		return a, nil
	})
	if err != nil {
		return model.IncentiveTableDescriptionTierType{}, fmt.Errorf("boundary descriptions: %w", err)
	}
	incentives, err := mergeByID(old.IncentiveDescription, patch.IncentiveDescription, func(i model.IncentiveDescriptionDataType) *model.IncentiveIdType {
		return i.IncentiveId
	}, func(a, b model.IncentiveDescriptionDataType) (model.IncentiveDescriptionDataType, error) {
		set(&a.IncentiveId, b.IncentiveId)
		set(&a.IncentiveType, b.IncentiveType)
		set(&a.Currency, b.Currency)
		set(&a.Unit, b.Unit)
		return a, nil
	})
	return model.IncentiveTableDescriptionTierType{
		TierDescription: info, BoundaryDescription: boundaries, IncentiveDescription: incentives,
	}, err
}

// mergeCommittedTable reconstructs the candidate without mutating stored data.
// The caller must validate the entire result before publishing or acknowledging it.
func mergeCommittedTable(current, update model.IncentiveTableType, replace bool) (model.IncentiveTableType, error) {
	if current.Tariff == nil || update.Tariff == nil || !sameID(current.Tariff.TariffId, update.Tariff.TariffId) ||
		len(update.Tariff.ActiveTierId) != 0 {
		return model.IncentiveTableType{}, errors.New("table must identify only the committed tariff")
	}
	base := current.IncentiveSlot
	if replace {
		base = nil
	}
	slots, err := mergeByID(base, update.IncentiveSlot, func(s model.IncentiveTableIncentiveSlotType) *model.TimeSlotIdType {
		if s.TimeInterval == nil {
			return nil
		}
		return s.TimeInterval.TimeSlotId
	}, mergeSlot)
	if err != nil {
		return model.IncentiveTableType{}, fmt.Errorf("incentive slots: %w", err)
	}
	current.IncentiveSlot = slots
	return current, nil
}

func mergeSlot(old, patch model.IncentiveTableIncentiveSlotType) (model.IncentiveTableIncentiveSlotType, error) {
	interval := overlay(old.TimeInterval, patch.TimeInterval, func(to *model.TimeTableDataType, from model.TimeTableDataType) {
		set(&to.StartTime, from.StartTime)
		set(&to.EndTime, from.EndTime)
	})
	tiers, err := mergeByID(old.Tier, patch.Tier, func(t model.IncentiveTableTierType) *model.TierIdType {
		if t.Tier == nil {
			return nil
		}
		return t.Tier.TierId
	}, mergeTier)
	return model.IncentiveTableIncentiveSlotType{TimeInterval: interval, Tier: tiers}, err
}

func mergeTier(old, patch model.IncentiveTableTierType) (model.IncentiveTableTierType, error) {
	boundaries, err := mergeByID(old.Boundary, patch.Boundary, func(b model.TierBoundaryDataType) *model.TierBoundaryIdType {
		return b.BoundaryId
	}, func(a, b model.TierBoundaryDataType) (model.TierBoundaryDataType, error) {
		set(&a.BoundaryId, b.BoundaryId)
		a.LowerBoundaryValue = mergeNumber(a.LowerBoundaryValue, b.LowerBoundaryValue)
		a.UpperBoundaryValue = mergeNumber(a.UpperBoundaryValue, b.UpperBoundaryValue)
		return a, nil
	})
	if err != nil {
		return model.IncentiveTableTierType{}, fmt.Errorf("boundaries: %w", err)
	}
	incentives, err := mergeByID(old.Incentive, patch.Incentive, func(i model.IncentiveDataType) *model.IncentiveIdType {
		return i.IncentiveId
	}, func(a, b model.IncentiveDataType) (model.IncentiveDataType, error) {
		set(&a.IncentiveId, b.IncentiveId)
		a.Value = mergeNumber(a.Value, b.Value)
		return a, nil
	})
	return model.IncentiveTableTierType{Tier: patch.Tier, Boundary: boundaries, Incentive: incentives}, err
}

func mergeNumber(old, patch *model.ScaledNumberType) *model.ScaledNumberType {
	return overlay(old, patch, func(to *model.ScaledNumberType, from model.ScaledNumberType) {
		set(&to.Number, from.Number)
		set(&to.Scale, from.Scale)
	})
}

func overlay[T any](old, patch *T, apply func(*T, T)) *T {
	if old == nil {
		return patch
	}
	result := *old
	if patch != nil {
		apply(&result, *patch)
	}
	return &result
}

func set[T any](target **T, source *T) {
	if source != nil {
		*target = source
	}
}

func sameID[K comparable](a, b *K) bool {
	return a != nil && b != nil && *a == *b
}

// A new entry also runs through merge so nested missing or duplicate keys are
// caught on initial submissions and delete-add requests.
func mergeByID[T any, K comparable](current, patch []T, id func(T) *K, merge func(T, T) (T, error)) ([]T, error) {
	result := slices.Clone(current)
	positions := make(map[K]int, len(current))
	for i, item := range current {
		key := id(item)
		if key == nil {
			return nil, errors.New("stored entry has no ID")
		}
		if _, exists := positions[*key]; exists {
			return nil, fmt.Errorf("duplicate stored ID %v", *key)
		}
		positions[*key] = i
	}
	seen := make(map[K]bool, len(patch))
	for _, item := range patch {
		key := id(item)
		if key == nil {
			return nil, errors.New("entry has no ID")
		}
		if seen[*key] {
			return nil, fmt.Errorf("duplicate ID %v", *key)
		}
		seen[*key] = true
		var base T
		position, exists := positions[*key]
		if exists {
			base = result[position]
		} else {
			position = len(result)
			result = append(result, base)
		}
		updated, err := merge(base, item)
		if err != nil {
			return nil, fmt.Errorf("ID %v: %w", *key, err)
		}
		result[position] = updated
	}
	return result, nil
}

// applyCommittedWrite handles the partial and delete-add patterns in ITPCM
// §§ 3.4.2.4.1.3–1.4. It returns candidates for validation before commit.
func applyCommittedWrite(
	cmd model.CmdType,
	description model.IncentiveTableDescriptionType,
	table model.IncentiveTableType,
) (model.IncentiveTableDescriptionType, model.IncentiveTableType, error) {
	invalid := errors.New("expected one committed tariff and a matching SPINE write filter")
	if cmd.Function == nil || description.TariffDescription == nil || table.Tariff == nil {
		return description, table, invalid
	}

	var partial, replace bool
	for _, filter := range cmd.Filter {
		if filter.CmdControl == nil {
			return description, table, invalid
		}
		switch {
		case filter.CmdControl.Partial != nil && filter.CmdControl.Delete == nil && !partial:
			// For the ITPCM write patterns, the payload identifies what to merge.
			if filter != (model.FilterType{CmdControl: filter.CmdControl, FilterId: filter.FilterId}) {
				return description, table, invalid
			}
			partial = true
		case filter.CmdControl.Delete != nil && filter.CmdControl.Partial == nil && !replace:
			expected := model.FilterType{CmdControl: filter.CmdControl, FilterId: filter.FilterId}
			switch *cmd.Function {
			case model.FunctionTypeIncentiveTableDescriptionData:
				selector := filter.IncentiveTableDescriptionDataSelectors
				if selector == nil || selector.TariffDescription == nil ||
					!sameID(selector.TariffDescription.TariffId, description.TariffDescription.TariffId) ||
					*selector.TariffDescription != (model.TariffDescriptionListDataSelectorsType{TariffId: selector.TariffDescription.TariffId}) {
					return description, table, invalid
				}
				expected.IncentiveTableDescriptionDataSelectors = selector
			case model.FunctionTypeIncentiveTableData:
				selector := filter.IncentiveTableDataSelectors
				if selector == nil || selector.Tariff == nil || selector.Tariff.ActiveTierId != nil ||
					!sameID(selector.Tariff.TariffId, table.Tariff.TariffId) {
					return description, table, invalid
				}
				expected.IncentiveTableDataSelectors = selector
			}
			if expected != filter {
				return description, table, invalid
			}
			replace = true
		default:
			return description, table, invalid
		}
	}
	if replace && !partial {
		return description, table, invalid
	}

	switch *cmd.Function {
	case model.FunctionTypeIncentiveTableDescriptionData:
		data := cmd.IncentiveTableDescriptionData
		if data == nil || len(data.IncentiveTableDescription) != 1 || cmd.IncentiveTableData != nil {
			return description, table, invalid
		}
		candidate, err := mergeCommittedDescription(description, data.IncentiveTableDescription[0], replace || !partial)
		if err != nil {
			return description, table, err
		}
		return candidate, table, nil
	case model.FunctionTypeIncentiveTableData:
		data := cmd.IncentiveTableData
		if data == nil || len(data.IncentiveTable) != 1 || cmd.IncentiveTableDescriptionData != nil {
			return description, table, invalid
		}
		candidate, err := mergeCommittedTable(table, data.IncentiveTable[0], replace || !partial)
		if err != nil {
			return description, table, err
		}
		return description, candidate, nil
	default:
		return description, table, invalid
	}
}
