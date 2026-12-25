package eebus

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/itpcm"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"

	"github.com/enbility/eebus-go/api"
	"github.com/enbility/eebus-go/service"
	shipapi "github.com/enbility/ship-go/api"
	"github.com/enbility/ship-go/mdns"
	spineapi "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
)

type Config struct {
	LPC          *LPCConfig   `yaml:"lpc"`
	Port         int          `yaml:"port"`
	IdentityFile string       `yaml:"identity_file"`
	PeerSKI      string       `yaml:"peer_ski"`
	ITPCM        *ITPCMConfig `yaml:"itpcm"`
	Interfaces   []string     `yaml:"interfaces"`
}

type ITPCMConfig struct {
	RequestTimeout   time.Duration `yaml:"request_timeout"`
	UnsolicitedDelay time.Duration `yaml:"unsolicited_delay"`
	PlanHistoryFile  string        `yaml:"plan_history_file"`
}

func (c ITPCMConfig) options() itpcm.Options {
	return itpcm.Options{RequestTimeout: c.RequestTimeout, UnsolicitedDelay: c.UnsolicitedDelay}
}

func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 || c.IdentityFile == "" {
		return errors.New("eebus requires a port (1–65535) and identity_file")
	}
	if c.PeerSKI != "" {
		ski, err := hex.DecodeString(c.PeerSKI)
		if err != nil || len(ski) != 20 {
			return errors.New("eebus.peer_ski must be a 40-digit hexadecimal SHIP SKI")
		}
	}
	if c.LPC != nil {
		if c.LPC.Minimum != 0 && (c.LPC.Minimum < 1000 || c.LPC.Failsafe == nil || c.LPC.Minimum > *c.LPC.Failsafe) {
			return errors.New("invalid LPC lower bound")
		}
		if c.PeerSKI == "" || c.LPC.Nominal < 1 || c.LPC.Nominal > 1000000000 || c.LPC.Failsafe == nil || *c.LPC.Failsafe < 0 || *c.LPC.Failsafe > c.LPC.Nominal || c.LPC.Hold < 2*time.Hour || c.LPC.Hold > 24*time.Hour {
			return errors.New("LPC requires peer_ski, nominal_w (1..1000000000), failsafe_w (0..nominal_w) and failsafe_duration (2h..24h)")
		}
	}
	if c.ITPCM != nil {
		return c.ITPCM.options().Validate()
	}
	return nil
}

func StartWithObserver(cfg Config, id string, logger *slog.Logger, observer plant.Observer) (func(), error) {
	return startNode(cfg, id, logger, false, observer)
}

func Start(cfg Config, id string, logger *slog.Logger) (func(), error) {
	return start(cfg, id, logger, false)
}

// The CEM variant provides a second endpoint for the local transport test.
func start(cfg Config, id string, logger *slog.Logger, cem bool) (func(), error) {
	return startNode(cfg, id, logger, cem, nil)
}

func startNode(cfg Config, id string, logger *slog.Logger, cem bool, observer plant.Observer) (func(), error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	identity, err := loadIdentity(cfg.IdentityFile, id)
	if err != nil {
		return nil, err
	}
	entity := model.EntityTypeTypeHeatPumpAppliance
	device := model.DeviceTypeTypeGeneric
	if cem {
		entity = model.EntityTypeTypeCEM
		device = model.DeviceTypeTypeEnergyManagementSystem
	}

	settings, err := api.NewConfiguration("Xerolux", "Xerolux", "EEBUS-Bridge", id,
		[]shipapi.DeviceCategoryType{shipapi.DeviceCategoryTypeHVAC}, device,
		[]model.EntityTypeType{entity}, cfg.Port, identity, 4*time.Second, nil, nil)
	if err != nil {
		return nil, err
	}
	settings.SetInterfaces(cfg.Interfaces)
	settings.SetMdnsProviderSelection(mdns.MdnsProviderSelectionGoZeroConfOnly)
	handler := &events{logger: logger}
	node := service.NewService(settings, handler)
	if err := node.Setup(); err != nil {
		return nil, err
	}
	var committed *committedServer
	if cfg.ITPCM != nil && !cem {
		for _, localEntity := range node.LocalDevice().Entities() {
			if localEntity.EntityType() == entity {
				if err := addITPCMOptions(localEntity, cfg.ITPCM.options()); err != nil {
					return nil, err
				}
				if observer != nil && cfg.PeerSKI != "" {
					committed, err = addCommittedServer(localEntity, strings.ToLower(cfg.PeerSKI), cfg.ITPCM.options(), observer)
					if err != nil {
						return nil, err
					}
					if historyInfo, historyErr := os.Stat(cfg.ITPCM.PlanHistoryFile); historyErr == nil {
						if identityInfo, identityErr := os.Stat(cfg.IdentityFile); identityErr == nil && os.SameFile(historyInfo, identityInfo) {
							return nil, errors.New("plan history and SHIP identity must use different files")
						}
					}
					committed.recordPlan, err = newPlanRecorder(cfg.ITPCM.PlanHistoryFile, id, logger)
					if err != nil {
						return nil, fmt.Errorf("initialize plan history: %w", err)
					}
					localEntity.AddUseCaseSupport(model.UseCaseActorTypeEnergyConsumer,
						model.UseCaseNameTypeIncentiveTableBasedPowerConsumptionManagement, "1.0.0", "", true,
						[]model.UseCaseScenarioSupportType{1, 2, 4})
				}
			}
		}
	}
	var control *lpcServer
	if cfg.LPC != nil {
		control, err = installLPC(node, cfg, observer, logger)
		if err != nil {
			return nil, err
		}
	}
	handler.control = control
	node.SetAutoAccept(false)
	node.UserIsAbleToApproveOrCancelPairingRequests(false)
	if err := node.LocalDevice().Events().Subscribe(handler); err != nil {
		return nil, err
	}
	peer := strings.ToLower(cfg.PeerSKI)
	if peer == node.LocalService().SKI() {
		return nil, errors.New("eebus.peer_ski refers to this bridge")
	}
	if peer != "" {
		node.RegisterRemoteService(shipapi.NewServiceIdentity(peer, "", ""))
	}
	if err := node.Start(); err != nil {
		return nil, err
	}
	logger.Info("ship started", "ski", node.LocalService().SKI(), "port", cfg.Port, "peer_configured", peer != "")
	if committed == nil && control == nil {
		return node.Shutdown, nil
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if committed != nil {
					committed.tick()
				}
				if control != nil {
					control.tick()
				}
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
		if control != nil {
			control.shutdown()
		}
		node.Shutdown()
	}, nil
}

type events struct {
	logger  *slog.Logger
	control *lpcServer
}

func (e events) RemoteServiceConnected(_ api.ServiceInterface, peer shipapi.ServiceIdentity) {
	e.logger.Info("ship connected", "peer_ski", peer.SKI)
}

func (e events) RemoteServiceDisconnected(_ api.ServiceInterface, peer shipapi.ServiceIdentity) {
	if e.control != nil {
		e.control.disconnected(peer.SKI)
	}
	e.logger.Info("ship disconnected", "peer_ski", peer.SKI)
}

func (e events) VisibleRemoteMdnsServicesUpdated(_ api.ServiceInterface, peers []shipapi.RemoteMdnsService) {
	for _, peer := range peers {
		e.logger.Info("ship peer discovered", "peer_ski", peer.Ski, "name", peer.Name)
	}
}

func (events) ServiceUpdated(shipapi.ServiceIdentity) {}

func (e events) ServicePairingDetailUpdate(peer shipapi.ServiceIdentity, detail *shipapi.ConnectionStateDetail) {
	e.logger.Debug("ship pairing state changed", "peer_ski", peer.SKI, "state", detail.State())
}

func (events) ServiceAutoTrusted(api.ServiceInterface, shipapi.ServiceIdentity)              {}
func (events) ServiceAutoTrustFailed(api.ServiceInterface, shipapi.ServiceIdentity, error)   {}
func (events) ServiceAutoTrustRemoved(api.ServiceInterface, shipapi.ServiceIdentity, string) {}

func (e events) HandleEvent(event spineapi.EventPayload) {
	if event.EventType == spineapi.EventTypeEntityChange && event.ChangeType == spineapi.ElementChangeAdd && event.Entity != nil {
		e.logger.Info("spine entity discovered", "peer_ski", event.Ski, "entity_type", event.Entity.EntityType())
	}
}
