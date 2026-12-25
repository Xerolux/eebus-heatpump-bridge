package eebus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/enbility/eebus-go/api"
	"github.com/enbility/eebus-go/features/client"
	"github.com/enbility/eebus-go/service"
	shipapi "github.com/enbility/ship-go/api"
	"github.com/enbility/ship-go/mdns"
	spineapi "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

type testCEMEvents struct {
	events
	peer   string
	remote chan spineapi.EntityRemoteInterface
}

func (e *testCEMEvents) HandleEvent(event spineapi.EventPayload) {
	e.events.HandleEvent(event)
	if event.Ski == e.peer && event.EventType == spineapi.EventTypeEntityChange &&
		event.ChangeType == spineapi.ElementChangeAdd && event.Entity != nil &&
		event.Entity.EntityType() == model.EntityTypeTypeHeatPumpAppliance {
		select {
		case e.remote <- event.Entity:
		default:
		}
	}
}

// RunTestCEM runs one synthetic ITPCM transaction with the configured simulator peer.
// With no peer configured, it only provisions an identity and reports its SKI.
func RunTestCEM(ctx context.Context, cfg Config, logger *slog.Logger, expectedWatts int64) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	identity, err := loadIdentity(cfg.IdentityFile, "ITPCM-Test-CEM")
	if err != nil {
		return err
	}
	peer := strings.ToLower(cfg.PeerSKI)
	handler := &testCEMEvents{events: events{logger: logger}, peer: peer, remote: make(chan spineapi.EntityRemoteInterface, 1)}
	settings, err := api.NewConfiguration("Xerolux", "Xerolux", "ITPCM-Test-CEM", "standalone",
		[]shipapi.DeviceCategoryType{shipapi.DeviceCategoryTypeEnergyManagementSystem},
		model.DeviceTypeTypeEnergyManagementSystem, []model.EntityTypeType{model.EntityTypeTypeCEM},
		cfg.Port, identity, 4*time.Second, nil, nil)
	if err != nil {
		return err
	}
	settings.SetInterfaces(cfg.Interfaces)
	settings.SetMdnsProviderSelection(mdns.MdnsProviderSelectionGoZeroConfOnly)
	node := service.NewService(settings, handler)
	if err := node.Setup(); err != nil {
		return err
	}
	logger.Info("test CEM identity", "ski", node.LocalService().SKI())
	if peer == "" {
		return nil
	}
	if peer == node.LocalService().SKI() {
		return errors.New("bridge SKI matches test CEM identity")
	}
	var local spineapi.EntityLocalInterface
	for _, entity := range node.LocalDevice().Entities() {
		if entity.EntityType() == model.EntityTypeTypeCEM {
			local = entity
			break
		}
	}
	if local == nil {
		return errors.New("local CEM entity unavailable")
	}
	for _, feature := range []model.FeatureTypeType{
		model.FeatureTypeTypeDeviceConfiguration, model.FeatureTypeTypeIncentiveTable, model.FeatureTypeTypeTimeSeries,
	} {
		local.GetOrAddFeature(feature, model.RoleTypeClient)
	}
	if err := node.LocalDevice().Events().Subscribe(handler); err != nil {
		return err
	}
	node.RegisterRemoteService(shipapi.NewServiceIdentity(peer, "", ""))
	if err := node.Start(); err != nil {
		return err
	}
	defer node.Shutdown()
	select {
	case remote := <-handler.remote:
		return exerciseTestCEM(ctx, local, remote, logger, expectedWatts)
	case <-ctx.Done():
		return fmt.Errorf("waiting for heat pump discovery: %w", ctx.Err())
	}
}

func exerciseTestCEM(ctx context.Context, local spineapi.EntityLocalInterface, remote spineapi.EntityRemoteInterface,
	logger *slog.Logger, expectedWatts int64) error {
	incentives, err := client.NewIncentiveTable(local, remote)
	if err != nil {
		return err
	}
	series, err := client.NewTimeSeries(local, remote)
	if err != nil {
		return err
	}
	options, err := client.NewFeature(model.FeatureTypeTypeDeviceConfiguration, local, remote)
	if err != nil {
		return err
	}
	feature := local.FeatureOfTypeAndRole(model.FeatureTypeTypeIncentiveTable, model.RoleTypeClient)
	target := remote.FeatureOfTypeAndRole(model.FeatureTypeTypeIncentiveTable, model.RoleTypeServer)
	results := make(chan spineapi.ResponseMessage, 16)
	onResult := func(message spineapi.ResponseMessage) {
		select {
		case results <- message:
		default:
		}
	}
	// Bind and Subscribe are sent by NodeManagement. Writes return Results
	// to the IncentiveTable client feature.
	local.Device().NodeManagement().AddResultCallback(onResult)
	feature.AddResultCallback(onResult)
	acknowledged := func(stage string, send func() (*model.MsgCounterType, error)) error {
		counter, err := send()
		if err != nil {
			return fmt.Errorf("%s: %w", stage, err)
		}
		if counter == nil {
			return nil
		}
		for {
			select {
			case result := <-results:
				if result.MsgCounterReference != *counter {
					continue
				}
				data, ok := result.Data.(*model.ResultDataType)
				if !ok || data.ErrorNumber == nil {
					return fmt.Errorf("%s: malformed SPINE result", stage)
				}
				if *data.ErrorNumber != model.ErrorNumberTypeNoError {
					return fmt.Errorf("%s: %s", stage, model.NewErrorTypeFromResult(data).String())
				}
				return nil
			case <-ctx.Done():
				return fmt.Errorf("waiting for %s acknowledgement: %w", stage, ctx.Err())
			}
		}
	}
	for _, step := range []struct {
		name string
		send func() (*model.MsgCounterType, error)
	}{
		{"DeviceConfiguration subscription", options.Subscribe},
		{"TimeSeries subscription", series.Subscribe},
		{"IncentiveTable binding", incentives.Bind},
		{"IncentiveTable subscription", incentives.Subscribe},
	} {
		if err := acknowledged(step.name, step.send); err != nil {
			return err
		}
	}
	if _, err := incentives.RequestDescriptions(); err != nil {
		return err
	}
	if _, err := series.RequestDescriptions(nil, nil); err != nil {
		return err
	}
	tariffScope := model.TariffDescriptionDataType{ScopeType: util.Ptr(model.ScopeTypeTypeSimpleCommittedIncentiveTable)}
	var tariffID model.TariffIdType
	if err := waitCEM(ctx, "writable incentive request", func() bool {
		descriptions, err := incentives.GetDescriptionsForFilter(tariffScope)
		if err != nil {
			return false
		}
		for _, description := range descriptions {
			d := description.TariffDescription
			if d != nil && d.TariffId != nil && d.TariffWriteable != nil && *d.TariffWriteable &&
				d.UpdateRequired != nil && *d.UpdateRequired {
				tariffID = *d.TariffId
				return true
			}
		}
		return false
	}); err != nil {
		return err
	}
	write := func(cmd model.CmdType) error {
		return acknowledged(string(*cmd.Function), func() (*model.MsgCounterType, error) {
			return remote.Device().Sender().Write(feature.Address(), target.Address(), cmd)
		})
	}
	description, table := syntheticTariff(tariffID, time.Now().UTC())
	if err := write(description); err != nil {
		return err
	}
	if err := write(table); err != nil {
		return err
	}
	if _, err := series.RequestData(nil, nil); err != nil {
		return err
	}

	var slots []model.TimeSeriesSlotType
	scope := model.TimeSeriesDescriptionDataType{ScopeType: util.Ptr(model.ScopeTypeTypeCommittedPowerPlan)}
	if err := waitCEM(ctx, "committed power plan", func() bool {
		plans, err := series.GetDataForFilter(scope)
		if err != nil || len(plans) != 1 || len(plans[0].TimeSeriesSlot) == 0 {
			return false
		}
		slots = plans[0].TimeSeriesSlot
		return true
	}); err != nil {
		return err
	}
	if err := checkTestPlan(slots, expectedWatts); err != nil {
		return err
	}
	logger.Info("ITPCM test passed", "tariff_id", tariffID, "plan_slots", len(slots), "expected_mean_w", expectedWatts)
	return nil
}

func waitCEM(ctx context.Context, stage string, ready func() bool) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", stage, ctx.Err())
		case <-ticker.C:
		}
	}
	return nil
}
