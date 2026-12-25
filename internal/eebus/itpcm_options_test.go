package eebus

import (
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/itpcm"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/spine"
)

func TestITPCMOptionData(t *testing.T) {
	device := spine.NewDeviceLocal("Test", "Bridge", "1", "test", "d:_n:Test_Bridge-1", model.DeviceTypeTypeGeneric, model.NetworkManagementFeatureSetTypeSmart)
	entity := spine.NewEntityLocal(device, model.EntityTypeTypeHeatPumpAppliance, []model.AddressEntityType{1}, time.Second)
	options := itpcm.Options{RequestTimeout: 30 * time.Second, UnsolicitedDelay: 10 * time.Second}
	if err := addITPCMOptions(entity, options); err != nil {
		t.Fatal(err)
	}
	feature := entity.FeatureOfTypeAndRole(model.FeatureTypeTypeDeviceConfiguration, model.RoleTypeServer)
	descriptions, err := spine.LocalFeatureDataCopyOfType[*model.DeviceConfigurationKeyValueDescriptionListDataType](
		feature, model.FunctionTypeDeviceConfigurationKeyValueDescriptionListData)
	if err != nil {
		t.Fatal(err)
	}
	values, err := spine.LocalFeatureDataCopyOfType[*model.DeviceConfigurationKeyValueListDataType](
		feature, model.FunctionTypeDeviceConfigurationKeyValueListData)
	if err != nil {
		t.Fatal(err)
	}

	names := []model.DeviceConfigurationKeyNameType{
		model.DeviceConfigurationKeyNameTypeIncentivesSimulationCyclesMax,
		model.DeviceConfigurationKeyNameTypeIncentivesSimulationConcurrent,
		model.DeviceConfigurationKeyNameTypeIncentivesTimeoutIncentiveRequest,
		model.DeviceConfigurationKeyNameTypeIncentivesWaitIncentiveWriteable,
	}
	if len(descriptions.DeviceConfigurationKeyValueDescriptionData) != len(names) ||
		len(values.DeviceConfigurationKeyValueData) != len(names) {
		t.Fatal("expected four option descriptions and values")
	}
	for index, name := range names {
		description := descriptions.DeviceConfigurationKeyValueDescriptionData[index]
		value := values.DeviceConfigurationKeyValueData[index]
		if *description.KeyName != name || *description.KeyId != *value.KeyId {
			t.Fatalf("unexpected option %v: description %+v, value %+v", name, description, value)
		}
	}
	data := values.DeviceConfigurationKeyValueData
	if *data[0].Value.Integer != 0 || *data[1].Value.Boolean {
		t.Fatal("unexpected preliminary negotiation support")
	}
	for i, expected := range []time.Duration{options.RequestTimeout, options.UnsolicitedDelay} {
		got, err := data[i+2].Value.Duration.GetTimeDuration()
		if err != nil || got != expected {
			t.Fatalf("duration = %s, err = %v, want %s", got, err, expected)
		}
	}
}
