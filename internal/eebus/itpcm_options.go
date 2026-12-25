package eebus

import (
	"fmt"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/itpcm"
	spineapi "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

// addITPCMOptions initializes the read-only server data in ITPCM tables 14 and 15.
func addITPCMOptions(entity spineapi.EntityLocalInterface, options itpcm.Options) error {
	if err := options.Validate(); err != nil {
		return err
	}

	entries := []struct {
		name  model.DeviceConfigurationKeyNameType
		kind  model.DeviceConfigurationKeyValueTypeType
		value model.DeviceConfigurationKeyValueValueType
	}{
		{
			model.DeviceConfigurationKeyNameTypeIncentivesSimulationCyclesMax,
			model.DeviceConfigurationKeyValueTypeTypeInteger,
			model.DeviceConfigurationKeyValueValueType{Integer: util.Ptr(int64(0))},
		},
		{
			model.DeviceConfigurationKeyNameTypeIncentivesSimulationConcurrent,
			model.DeviceConfigurationKeyValueTypeTypeBoolean,
			model.DeviceConfigurationKeyValueValueType{Boolean: util.Ptr(false)},
		},
		{
			model.DeviceConfigurationKeyNameTypeIncentivesTimeoutIncentiveRequest,
			model.DeviceConfigurationKeyValueTypeTypeDuration,
			model.DeviceConfigurationKeyValueValueType{Duration: model.NewDurationType(options.RequestTimeout)},
		},
		{
			model.DeviceConfigurationKeyNameTypeIncentivesWaitIncentiveWriteable,
			model.DeviceConfigurationKeyValueTypeTypeDuration,
			model.DeviceConfigurationKeyValueValueType{Duration: model.NewDurationType(options.UnsolicitedDelay)},
		},
	}
	descriptions := &model.DeviceConfigurationKeyValueDescriptionListDataType{}
	values := &model.DeviceConfigurationKeyValueListDataType{}
	for index, entry := range entries {
		key := model.DeviceConfigurationKeyIdType(index + 1)
		descriptions.DeviceConfigurationKeyValueDescriptionData = append(
			descriptions.DeviceConfigurationKeyValueDescriptionData,
			model.DeviceConfigurationKeyValueDescriptionDataType{
				KeyId: &key, KeyName: &entry.name, ValueType: &entry.kind,
			})
		values.DeviceConfigurationKeyValueData = append(values.DeviceConfigurationKeyValueData,
			model.DeviceConfigurationKeyValueDataType{KeyId: &key, Value: &entry.value})
	}

	feature := entity.GetOrAddFeature(model.FeatureTypeTypeDeviceConfiguration, model.RoleTypeServer)
	descriptionFunction := model.FunctionTypeDeviceConfigurationKeyValueDescriptionListData
	valueFunction := model.FunctionTypeDeviceConfigurationKeyValueListData
	feature.AddFunctionType(descriptionFunction, true, false)
	feature.AddFunctionType(valueFunction, true, false)
	if err := feature.UpdateData(descriptionFunction, descriptions, nil, nil); err != nil {
		return fmt.Errorf("ITPCM option descriptions: %s", err.String())
	}
	if err := feature.UpdateData(valueFunction, values, nil, nil); err != nil {
		return fmt.Errorf("ITPCM option values: %s", err.String())
	}
	return nil
}
