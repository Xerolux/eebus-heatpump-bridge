package eebus

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/itpcm"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	spineapi "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/spine"
	"github.com/enbility/spine-go/util"
)

const committedPlanID model.TimeSeriesIdType = 1

type committedServer struct {
	*spine.FeatureLocal
	mu          sync.Mutex
	peer        string
	negotiation *itpcm.Negotiation
	description model.IncentiveTableDescriptionType
	table       model.IncentiveTableType
	series      spineapi.FeatureLocalInterface
	observer    plant.Observer
	now         func() time.Time
	recordPlan  func(time.Time, []plant.PowerSlot)
}

func addCommittedServer(entity spineapi.EntityLocalInterface, peer string, options itpcm.Options, observer plant.Observer) (*committedServer, error) {
	negotiation, err := itpcm.NewNegotiation(options)
	if err != nil {
		return nil, err
	}
	id := model.TariffIdType(1)
	server := &committedServer{
		FeatureLocal: spine.NewFeatureLocal(entity.NextFeatureId(), entity, model.FeatureTypeTypeIncentiveTable, model.RoleTypeServer),
		peer:         peer, negotiation: negotiation, observer: observer, now: time.Now,
		description: model.IncentiveTableDescriptionType{TariffDescription: &model.TariffDescriptionDataType{
			TariffId: &id, ScopeType: util.Ptr(model.ScopeTypeTypeSimpleCommittedIncentiveTable), SlotIdSupport: util.Ptr(true),
		}},
		table: model.IncentiveTableType{Tariff: &model.TariffDataType{TariffId: &id}},
	}
	entity.AddFeature(server)
	server.AddFunctionType(model.FunctionTypeIncentiveTableDescriptionData, true, true)
	server.AddFunctionType(model.FunctionTypeIncentiveTableData, true, true)
	server.AddFunctionType(model.FunctionTypeIncentiveTableConstraintsData, true, false)
	server.SetData(model.FunctionTypeIncentiveTableConstraintsData, &model.IncentiveTableConstraintsDataType{
		IncentiveTableConstraints: []model.IncentiveTableConstraintsType{{
			Tariff: server.table.Tariff,
			TariffConstraints: &model.TariffOverallConstraintsDataType{
				MaxTiersPerTariff: util.Ptr(model.TierCountType(maxITPCMTiers)), MaxBoundariesPerTier: util.Ptr(model.TierBoundaryCountType(1)),
				MaxIncentivesPerTier: util.Ptr(model.IncentiveCountType(3)),
			},
			IncentiveSlotConstraints: &model.TimeTableConstraintsDataType{SlotCountMax: util.Ptr(model.TimeSlotCountType(maxITPCMSlots))},
		}},
	})

	server.series = entity.GetOrAddFeature(model.FeatureTypeTypeTimeSeries, model.RoleTypeServer)
	server.series.AddFunctionType(model.FunctionTypeTimeSeriesDescriptionListData, true, false)
	server.series.AddFunctionType(model.FunctionTypeTimeSeriesListData, true, false)
	server.series.SetData(model.FunctionTypeTimeSeriesDescriptionListData, &model.TimeSeriesDescriptionListDataType{
		TimeSeriesDescriptionData: []model.TimeSeriesDescriptionDataType{{
			TimeSeriesId: util.Ptr(committedPlanID), TimeSeriesType: util.Ptr(model.TimeSeriesTypeTypePlan),
			TimeSeriesWriteable: util.Ptr(false), Unit: util.Ptr(model.UnitOfMeasurementTypeW),
			ScopeType: util.Ptr(model.ScopeTypeTypeCommittedPowerPlan),
		}},
	})
	server.series.SetData(model.FunctionTypeTimeSeriesListData, &model.TimeSeriesListDataType{})
	server.publishDescription(server.now(), false)
	server.SetData(model.FunctionTypeIncentiveTableData, &model.IncentiveTableDataType{})
	return server, nil
}

func (s *committedServer) publishDescription(now time.Time, notify bool) {
	status := s.negotiation.Status(now)
	header := *s.description.TariffDescription
	header.TariffWriteable = util.Ptr(status.TableWritable)
	header.UpdateRequired = util.Ptr(status.UpdateRequired)
	s.description.TariffDescription = &header
	data := &model.IncentiveTableDescriptionDataType{IncentiveTableDescription: []model.IncentiveTableDescriptionType{s.description}}
	if notify {
		_ = s.UpdateData(model.FunctionTypeIncentiveTableDescriptionData, data, nil, nil)
	} else {
		s.SetData(model.FunctionTypeIncentiveTableDescriptionData, data)
	}
}

func (s *committedServer) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	status := s.negotiation.Status(now)
	subscribed := len(s.Device().SubscriptionManager().SubscriptionsForFeatureAddress(*s.Address())) > 0
	if !subscribed {
		s.negotiation.Reset()
	}
	if subscribed && (status.Phase == itpcm.Idle || status.Phase == itpcm.Autonomous ||
		status.Phase == itpcm.AcceptingUnsolicited) && (s.needsTable(now) || !s.planAvailable(now)) &&
		(status.Phase != itpcm.Autonomous || !now.Before(status.UnsolicitedAfter)) {
		_ = s.negotiation.Request(now)
	}
	status = s.negotiation.Status(now)
	if subscribed && status.Phase == itpcm.Idle && s.needsTable(now.Add(24*time.Hour)) {
		_ = s.negotiation.OpenUnsolicited(now)
	}
	if status := s.negotiation.Status(now); status.TableWritable != *s.description.TariffDescription.TariffWriteable ||
		status.UpdateRequired != *s.description.TariffDescription.UpdateRequired {
		s.publishDescription(now, true)
	}
}

// validUntil tracks validity from the stored UTC slot endpoints.
func (s *committedServer) needsTable(now time.Time) bool {
	for _, slot := range s.table.IncentiveSlot {
		if slot.TimeInterval.EndTime != nil {
			end, err := readSlotTime(slot.TimeInterval.EndTime)
			if err == nil && end.After(now) {
				return false
			}
		}
	}
	return true
}

func (s *committedServer) planAvailable(now time.Time) bool {
	data, ok := s.series.DataCopy(model.FunctionTypeTimeSeriesListData).(*model.TimeSeriesListDataType)
	if !ok || len(data.TimeSeriesData) != 1 || len(data.TimeSeriesData[0].TimeSeriesSlot) == 0 {
		return false
	}
	slots := data.TimeSeriesData[0].TimeSeriesSlot
	slot := slots[len(slots)-1]
	start, err := slot.TimePeriod.StartTime.GetTime()
	if err != nil {
		return false
	}
	length, err := slot.Duration.GetTimeDuration()
	return err == nil && start.Add(length).After(now)
}

func (s *committedServer) HandleMessage(message *spineapi.Message) *model.ErrorType {
	if message.CmdClassifier != model.CmdClassifierTypeWrite {
		return s.FeatureLocal.HandleMessage(message)
	}
	if message.DeviceRemote == nil || message.FeatureRemote == nil || message.RequestHeader == nil ||
		message.DeviceRemote.Ski() != s.peer || s.peer == "" ||
		message.FeatureRemote.Entity().EntityType() != model.EntityTypeTypeCEM {
		return model.NewErrorType(model.ErrorNumberTypeCommandRejected, "write requires the configured CEM")
	}
	s.mu.Lock()
	err := s.write(message.Cmd)
	s.mu.Unlock()
	if err != nil {
		return model.NewErrorType(model.ErrorNumberTypeCommandRejected, err.Error())
	}
	if ack := message.RequestHeader.AckRequest; ack != nil && *ack {
		_ = message.DeviceRemote.Sender().ResultSuccess(message.RequestHeader, s.Address())
	}
	return nil
}

func (s *committedServer) write(cmd model.CmdType) error {
	now := s.now()
	if !s.negotiation.Status(now).TableWritable {
		s.publishDescription(now, true)
		return errors.New("incentive write window is closed")
	}
	description, table, err := applyCommittedWrite(cmd, s.description, s.table)
	if err != nil {
		return err
	}
	definitions, err := validateDescription(description)
	if err != nil {
		return err
	}
	if *cmd.Function == model.FunctionTypeIncentiveTableDescriptionData {
		s.description = description
		s.publishDescription(now, true)
		return nil
	}
	if err := validateCommittedTable(table, definitions, now); err != nil {
		return err
	}

	requested := s.negotiation.Status(now).UpdateRequired
	var plan *model.TimeSeriesListDataType
	if requested {
		plan, err = s.plan(now, table, definitions)
		if err != nil {
			return err
		}
	}
	if plan != nil {
		if planErr := s.series.UpdateData(model.FunctionTypeTimeSeriesListData, plan, nil, nil); planErr != nil {
			return errors.New(planErr.String())
		}
	}
	if _, err := s.negotiation.AcceptTable(s.now()); err != nil {
		return err
	}
	// An unsolicited table is accepted once; the next cycle reopens the window.
	s.negotiation.CloseUnsolicited()
	s.table = table
	s.publishDescription(s.now(), true)
	_ = s.UpdateData(model.FunctionTypeIncentiveTableData, &model.IncentiveTableDataType{
		IncentiveTable: []model.IncentiveTableType{table},
	}, nil, nil)
	if plan != nil {
		_ = s.negotiation.FinishPlan(s.now(), true)
		slots := powerSlots(plan.TimeSeriesData[0].TimeSeriesSlot)
		if simulation, ok := s.observer.(interface{ SetSimulationSchedule([]plant.PowerSlot) }); ok {
			simulation.SetSimulationSchedule(slots)
		}
		if s.recordPlan != nil {
			s.recordPlan(s.now(), slots)
		}
	}
	return nil
}

// plan uses a fresh observation and offers flexibility only for the simulator.
func (s *committedServer) plan(now time.Time, table model.IncentiveTableType, definitions map[model.TierIdType]tierDefinition) (*model.TimeSeriesListDataType, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	state, err := s.observer.ReadState(ctx)
	if err != nil {
		return nil, errors.New("power observation unavailable")
	}
	if state.ElectricalPower < 0 || state.ObservedAt.IsZero() ||
		state.ObservedAt.Before(now.Add(-time.Minute)) || state.ObservedAt.After(s.now().Add(time.Second)) {
		return nil, errors.New("power observation is invalid or stale")
	}
	slots := []model.TimeSeriesSlotType{planSlot(now, 24*time.Hour, state.ElectricalPower)}
	if simulation, ok := s.observer.(interface {
		SimulationFlex() (plant.Watts, plant.Watts, int)
	}); ok {
		baseline, shift, capacity := simulation.SimulationFlex()
		if shift > 0 && capacity > 0 && shift <= baseline && baseline <= plant.Watts(math.MaxInt64)-shift {
			slots, err = simulatePlan(now, baseline, shift, capacity, table, definitions)
			if err != nil {
				return nil, err
			}
		}
	}
	return &model.TimeSeriesListDataType{TimeSeriesData: []model.TimeSeriesDataType{{
		TimeSeriesId: util.Ptr(committedPlanID), TimeSeriesSlot: slots,
	}}}, nil
}

func planSlot(start time.Time, duration time.Duration, power plant.Watts) model.TimeSeriesSlotType {
	return model.TimeSeriesSlotType{
		TimePeriod: &model.TimePeriodType{StartTime: model.NewAbsoluteOrRelativeTimeTypeFromTime(start.UTC())},
		Duration:   model.NewDurationType(duration),
		Value:      &model.ScaledNumberType{Number: util.Ptr(model.NumberType(power))},
	}
}
