package eebus

import (
	"context"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/itpcm"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	spineapi "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/spine"
	"github.com/enbility/spine-go/util"
)

type fixedObservation struct{ state plant.State }

func (o fixedObservation) Capabilities(context.Context) (plant.Capabilities, error) {
	return plant.Capabilities{ReportsElectricalPower: true}, nil
}

func (o fixedObservation) ReadState(context.Context) (plant.State, error) { return o.state, nil }

type testPeer struct {
	spineapi.DeviceRemoteInterface
	ski    string
	sender *testSender
}

func (p testPeer) Ski() string                      { return p.ski }
func (p testPeer) Sender() spineapi.SenderInterface { return p.sender }

type testCEMFeature struct {
	spineapi.FeatureRemoteInterface
}

func (testCEMFeature) Entity() spineapi.EntityRemoteInterface { return testCEMEntity{} }

type testCEMEntity struct {
	spineapi.EntityRemoteInterface
}

func (testCEMEntity) EntityType() model.EntityTypeType { return model.EntityTypeTypeCEM }

type testSender struct {
	spineapi.SenderInterface
	acknowledgements int
}

func (s *testSender) ResultSuccess(*model.HeaderType, *model.FeatureAddressType) error {
	s.acknowledgements++
	return nil
}

func TestCommittedServerNegotiatesAndPreservesPlanOnUnsolicitedUpdate(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	device := spine.NewDeviceLocal("Test", "Bridge", "1", "test", "d:_n:Test_Bridge-1", model.DeviceTypeTypeGeneric, model.NetworkManagementFeatureSetTypeSmart)
	entity := spine.NewEntityLocal(device, model.EntityTypeTypeHeatPumpAppliance, []model.AddressEntityType{1}, time.Second)
	s, err := addCommittedServer(entity, "test-ski", itpcm.Options{RequestTimeout: time.Minute, UnsolicitedDelay: time.Second},
		fixedObservation{plant.State{ObservedAt: now, ElectricalPower: 1500}})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	var recordedPlans int
	s.recordPlan = func(_ time.Time, slots []plant.PowerSlot) {
		recordedPlans++
		if len(slots) != 1 || slots[0].Power != 1500 {
			t.Fatalf("unexpected recorded power profile: %+v", slots)
		}
	}
	sender := &testSender{}
	write := func(ski string, cmd model.CmdType) *model.ErrorType {
		return s.HandleMessage(&spineapi.Message{
			Cmd: cmd, CmdClassifier: model.CmdClassifierTypeWrite,
			DeviceRemote: testPeer{ski: ski, sender: sender}, FeatureRemote: testCEMFeature{},
			RequestHeader: &model.HeaderType{AckRequest: util.Ptr(true)},
		})
	}
	if err := s.negotiation.Request(now); err != nil {
		t.Fatal(err)
	}
	id := util.Ptr(model.TariffIdType(1))
	description := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableDescriptionData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableDescriptionData: &model.IncentiveTableDescriptionDataType{IncentiveTableDescription: []model.IncentiveTableDescriptionType{{
			TariffDescription: &model.TariffDescriptionDataType{TariffId: id},
			Tier: []model.IncentiveTableDescriptionTierType{{
				TierDescription: &model.TierDescriptionDataType{TierId: util.Ptr(model.TierIdType(1)), TierType: util.Ptr(model.TierTypeType("dynamicCost"))},
				BoundaryDescription: []model.TierBoundaryDescriptionDataType{{
					BoundaryId: util.Ptr(model.TierBoundaryIdType(1)), BoundaryType: util.Ptr(model.TierBoundaryTypeType("powerBoundary")),
					BoundaryUnit: util.Ptr(model.UnitOfMeasurementTypeW),
				}},
				IncentiveDescription: []model.IncentiveDescriptionDataType{{
					IncentiveId: util.Ptr(model.IncentiveIdType(1)), IncentiveType: util.Ptr(model.IncentiveTypeType("absoluteCost")),
					Currency: util.Ptr(model.CurrencyType("EUR")), Unit: util.Ptr(model.UnitOfMeasurementType("Wh")),
				}},
			}},
		}}},
	}
	if err := write("unknown-ski", description); err == nil || sender.acknowledgements != 0 {
		t.Fatal("unknown peer was accepted")
	}
	if err := write("test-ski", description); err != nil {
		t.Fatal(err)
	}
	slot := sampleSlot(1, -3)
	cmd := model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableData: &model.IncentiveTableDataType{IncentiveTable: []model.IncentiveTableType{{
			Tariff: &model.TariffDataType{TariffId: id}, IncentiveSlot: []model.IncentiveTableIncentiveSlotType{slot},
		}}},
	}
	if err := write("test-ski", cmd); err == nil || s.negotiation.Status(now).Phase != itpcm.AwaitingTable {
		t.Fatal("table with incomplete boundary was accepted or ended the request")
	}
	slot.Tier[0].Boundary = []model.TierBoundaryDataType{{
		BoundaryId:         util.Ptr(model.TierBoundaryIdType(1)),
		LowerBoundaryValue: &model.ScaledNumberType{Number: util.Ptr(model.NumberType(0)), Scale: util.Ptr(model.ScaleType(0))},
	}}
	cmd.IncentiveTableData.IncentiveTable[0].IncentiveSlot[0] = slot
	if err := write("test-ski", cmd); err != nil {
		t.Fatal(err)
	}
	published := func() model.TimeSeriesSlotType {
		t.Helper()
		data := s.series.DataCopy(model.FunctionTypeTimeSeriesListData).(*model.TimeSeriesListDataType)
		return data.TimeSeriesData[0].TimeSeriesSlot[0]
	}
	first := published()
	if *first.Value.Number != 1500 || s.negotiation.Status(now).TableWritable {
		t.Fatal("plan was not published or negotiation window remained open")
	}
	now = now.Add(time.Second)
	if err := s.negotiation.OpenUnsolicited(now); err != nil {
		t.Fatal(err)
	}
	slot.TimeInterval.EndTime = &model.AbsoluteOrRecurringTimeType{DateTime: util.Ptr(model.DateTimeType("2026-01-02T01:00:00Z"))}
	cmd.IncentiveTableData.IncentiveTable[0].IncentiveSlot[0] = slot
	if err := write("test-ski", cmd); err != nil {
		t.Fatal(err)
	}
	if second := published(); *second.TimePeriod.StartTime != *first.TimePeriod.StartTime {
		t.Fatal("unsolicited update changed the committed plan")
	}
	if recordedPlans != 1 {
		t.Fatalf("recorded %d plans, want 1", recordedPlans)
	}
	if s.negotiation.Status(now).TableWritable {
		t.Fatal("unsolicited write window stayed open after an accepted table")
	}
	if sender.acknowledgements != 3 {
		t.Fatalf("got %d successful write acknowledgements, want 3", sender.acknowledgements)
	}
}

type failingSeries struct{ spineapi.FeatureLocalInterface }

func (failingSeries) UpdateData(model.FunctionType, any, *model.FilterType, *model.FilterType) *model.ErrorType {
	return model.NewErrorType(model.ErrorNumberTypeCommandRejected, "plan unavailable")
}

func TestCommittedServerKeepsStateWhenPlanPublicationFails(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	device := spine.NewDeviceLocal("Test", "Bridge", "1", "test", "d:_n:Test_Bridge-2", model.DeviceTypeTypeGeneric, model.NetworkManagementFeatureSetTypeSmart)
	entity := spine.NewEntityLocal(device, model.EntityTypeTypeHeatPumpAppliance, []model.AddressEntityType{1}, time.Second)
	s, err := addCommittedServer(entity, "test-ski", itpcm.Options{RequestTimeout: time.Minute, UnsolicitedDelay: time.Second},
		fixedObservation{plant.State{ObservedAt: now, ElectricalPower: 1500}})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	write := func(cmd model.CmdType) *model.ErrorType {
		return s.HandleMessage(&spineapi.Message{
			Cmd: cmd, CmdClassifier: model.CmdClassifierTypeWrite,
			DeviceRemote: testPeer{ski: "test-ski", sender: &testSender{}}, FeatureRemote: testCEMFeature{},
			RequestHeader: &model.HeaderType{AckRequest: util.Ptr(true)},
		})
	}
	if err := s.negotiation.Request(now); err != nil {
		t.Fatal(err)
	}
	if err := write(validDescription()); err != nil {
		t.Fatal(err)
	}
	working := s.series
	s.series = failingSeries{working}
	if err := write(validTable()); err == nil {
		t.Fatal("a write with an unpublished plan was acknowledged")
	}
	if len(s.table.IncentiveSlot) != 0 || s.negotiation.Status(now).Phase != itpcm.AwaitingTable {
		t.Fatal("table was committed although its plan was not published")
	}
	s.series = working
	if err := write(validTable()); err != nil {
		t.Fatalf("retry after a publication failure was rejected: %v", err)
	}
	if len(s.table.IncentiveSlot) != 1 || s.negotiation.Status(now).TableWritable {
		t.Fatal("retry did not commit the table or left the window open")
	}
}

func validDescription() model.CmdType {
	return model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableDescriptionData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableDescriptionData: &model.IncentiveTableDescriptionDataType{IncentiveTableDescription: []model.IncentiveTableDescriptionType{{
			TariffDescription: &model.TariffDescriptionDataType{TariffId: util.Ptr(model.TariffIdType(1))},
			Tier: []model.IncentiveTableDescriptionTierType{{
				TierDescription:      &model.TierDescriptionDataType{TierId: util.Ptr(model.TierIdType(1)), TierType: util.Ptr(model.TierTypeType("dynamicCost"))},
				BoundaryDescription:  []model.TierBoundaryDescriptionDataType{{BoundaryId: util.Ptr(model.TierBoundaryIdType(1)), BoundaryType: util.Ptr(model.TierBoundaryTypeType("powerBoundary")), BoundaryUnit: util.Ptr(model.UnitOfMeasurementTypeW)}},
				IncentiveDescription: []model.IncentiveDescriptionDataType{{IncentiveId: util.Ptr(model.IncentiveIdType(1)), IncentiveType: util.Ptr(model.IncentiveTypeType("absoluteCost")), Currency: util.Ptr(model.CurrencyType("EUR")), Unit: util.Ptr(model.UnitOfMeasurementTypeWh)}},
			}},
		}}},
	}
}

func validTable() model.CmdType {
	slot := sampleSlot(1, -3)
	slot.Tier[0].Boundary = []model.TierBoundaryDataType{{
		BoundaryId:         util.Ptr(model.TierBoundaryIdType(1)),
		LowerBoundaryValue: &model.ScaledNumberType{Number: util.Ptr(model.NumberType(0)), Scale: util.Ptr(model.ScaleType(0))},
	}}
	return model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableData: &model.IncentiveTableDataType{IncentiveTable: []model.IncentiveTableType{{
			Tariff:        &model.TariffDataType{TariffId: util.Ptr(model.TariffIdType(1))},
			IncentiveSlot: []model.IncentiveTableIncentiveSlotType{slot},
		}}},
	}
}
