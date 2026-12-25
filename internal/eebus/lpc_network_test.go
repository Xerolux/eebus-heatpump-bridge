package eebus

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/simulator"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	"github.com/enbility/eebus-go/api"
	"github.com/enbility/eebus-go/service"
	uc "github.com/enbility/eebus-go/usecases/api"
	eg "github.com/enbility/eebus-go/usecases/eg/lpc"
	ship "github.com/enbility/ship-go/api"
	"github.com/enbility/ship-go/mdns"
	spine "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
)

// The stack reuses the mutable limit list across notifications. Signal
// arrival without reading it in an asynchronous event handler.
type guardEvents struct {
	*eg.LPC
	updated chan struct{}
}

func (g *guardEvents) HandleEvent(p spine.EventPayload) {
	if _, ok := p.Data.(*model.LoadControlLimitListDataType); ok {
		select {
		case g.updated <- struct{}{}:
		default:
		}
		return
	}
	g.LPC.HandleEvent(p)
}

func TestLPCNetwork(t *testing.T) {
	iface := os.Getenv("EEBUS_TEST_INTERFACE")
	if iface == "" {
		t.Skip("requires multicast test interface")
	}
	dir := t.TempDir()
	guard := filepath.Join(dir, "guard.pem")
	fallback := plant.Watts(4200)
	cfg := Config{Port: freePort(t), Interfaces: []string{iface}, IdentityFile: filepath.Join(dir, "bridge.pem"), PeerSKI: testSKI(t, guard, "guard"), LPC: &LPCConfig{Nominal: 8000, Failsafe: &fallback, Hold: 2 * time.Hour, StatusDir: dir}}
	peer := testSKI(t, cfg.IdentityFile, "bridge")
	sim := &simulator.Simulator{Power: 6500}
	logger := slog.Default()
	stop, err := StartWithObserver(cfg, "bridge", logger, sim)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	check := func(w plant.Watts) {
		t.Helper()
		until := time.Now().Add(6 * time.Second)
		for {
			state, err := sim.ReadState(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if state.ElectricalPower == w {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("expected %d, got %d", w, state.ElectricalPower)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	check(4200)
	send, waitUpdate, _ := startGuard(t, guard, peer, cfg.Interfaces)
	send(uc.LoadLimit{Value: 9000, IsActive: true}, false)
	check(4200)
	send(uc.LoadLimit{Value: 3200, IsActive: true, Duration: 3 * time.Second}, true)
	check(3200)
	waitUpdate()
	send(uc.LoadLimit{Value: 9000, IsActive: true}, false)
	check(3200)
	check(6500)
	waitUpdate()
	send(uc.LoadLimit{Value: 0, IsActive: true}, true)
	check(0)
	waitUpdate()
	send(uc.LoadLimit{IsActive: false, DeleteDuration: true}, true)
	check(6500)
}

func startGuard(t *testing.T, guard, peer string, interfaces []string) (func(uc.LoadLimit, bool), func(), *eg.LPC) {
	t.Helper()
	logger := slog.Default()
	cert, err := loadIdentity(guard, "guard")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := api.NewConfiguration("Xerolux", "Xerolux", "TestGuard", "guard", []ship.DeviceCategoryType{ship.DeviceCategoryTypeGridConnectionHub}, model.DeviceTypeTypeElectricitySupplySystem, []model.EntityTypeType{model.EntityTypeTypeGridGuard}, freePort(t), cert, 4*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings.SetInterfaces(interfaces)
	settings.SetMdnsProviderSelection(mdns.MdnsProviderSelectionGoZeroConfOnly)
	node := service.NewService(settings, &events{logger: logger})
	if err := node.Setup(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan spine.EntityRemoteInterface, 1)
	guardUC := eg.NewLPC(node.LocalDevice().EntityForType(model.EntityTypeTypeGridGuard), func(ski string, _ spine.DeviceRemoteInterface, e spine.EntityRemoteInterface, event api.EventType) {
		if ski == peer && event == eg.DataUpdateHeartbeat {
			select {
			case ready <- e:
			default:
			}
		}
	})
	bus := node.LocalDevice().Events()
	if err := bus.Unsubscribe(guardUC); err != nil {
		t.Fatal(err)
	}
	listener := &guardEvents{guardUC, make(chan struct{}, 8)}
	if err := bus.Subscribe(listener); err != nil {
		t.Fatal(err)
	}
	if err := node.AddUseCase(guardUC); err != nil {
		t.Fatal(err)
	}
	node.SetAutoAccept(false)
	node.RegisterRemoteService(ship.NewServiceIdentity(peer, "", ""))
	if err := node.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(node.Shutdown)
	var remote spine.EntityRemoteInterface
	select {
	case remote = <-ready:
	case <-time.After(25 * time.Second):
		t.Fatal("no CS heartbeat")
	}
	send := func(req uc.LoadLimit, want bool) {
		t.Helper()
		result := make(chan bool, 1)
		_, err := guardUC.WriteConsumptionLimit(remote, req, func(r model.ResultDataType, _ model.MsgCounterType) {
			result <- r.ErrorNumber != nil && *r.ErrorNumber == model.ErrorNumberTypeNoError
		})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case ok := <-result:
			if ok != want {
				t.Fatalf("accepted=%v for %+v", ok, req)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing write response")
		}
	}
	waitUpdate := func() {
		t.Helper()
		select {
		case <-listener.updated:
		case <-time.After(6 * time.Second):
			t.Fatal("missing limit notification")
		}
	}
	waitUpdate()
	// Receipt of a CS heartbeat only proves one direction. Wait for the CS to
	// report our heartbeat as well before issuing the first command.
	path := filepath.Join(filepath.Dir(guard), "lpc-status.json")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var status lpcStatus
		if err = json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.Heartbeat != nil && time.Since(*status.Heartbeat) < 10*time.Second {
			return send, waitUpdate, guardUC
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("CS did not report the Energy Guard heartbeat")
	return nil, nil, nil
}

// TestHeartbeatLoss uses wall time to cover the actual stack and the one-second
// status publisher together. Keep the two-hour hold boundary in the unit test.
func TestHeartbeatLoss(t *testing.T) {
	iface := os.Getenv("EEBUS_TEST_INTERFACE")
	if iface == "" || os.Getenv("EEBUS_LONG_TEST") != "1" {
		t.Skip("requires isolated network and EEBUS_LONG_TEST=1")
	}
	dir := t.TempDir()
	guard := filepath.Join(dir, "guard.pem")
	fallback := plant.Watts(4200)
	cfg := Config{
		Port: freePort(t), Interfaces: []string{iface}, IdentityFile: filepath.Join(dir, "bridge.pem"),
		PeerSKI: testSKI(t, guard, "guard"),
		LPC:     &LPCConfig{Nominal: 8000, Failsafe: &fallback, Hold: 2 * time.Hour, StatusDir: dir},
		ITPCM:   &ITPCMConfig{RequestTimeout: 15 * time.Second, UnsolicitedDelay: time.Second},
	}
	peer := testSKI(t, cfg.IdentityFile, "bridge")
	sim := &simulator.Simulator{Power: 6500}
	stop, err := StartWithObserver(cfg, "bridge", slog.Default(), sim)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	send, update, ucGuard := startGuard(t, guard, peer, cfg.Interfaces)
	wait := func(state phase, w plant.Watts, beat bool) lpcStatus {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for time.Now().Before(until) {
			raw, err := os.ReadFile(filepath.Join(dir, "lpc-status.json"))
			if err != nil {
				t.Fatal(err)
			}
			var status lpcStatus
			if err = json.Unmarshal(raw, &status); err != nil {
				t.Fatal(err)
			}
			sample, err := sim.ReadState(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if status.Simulated && status.State == state && status.Ceiling != nil && *status.Ceiling == w && sample.ElectricalPower == w && (status.Heartbeat != nil) == beat && time.Since(status.At) < 3*time.Second {
				return status
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("no matching %s status at %d W", state, w)
		return lpcStatus{}
	}
	send(uc.LoadLimit{Value: 2700, IsActive: true}, true)
	update()
	ucGuard.StopHeartbeat()
	initial := wait(limited, 2700, true)
	time.Sleep(time.Until(initial.Heartbeat.Add(117 * time.Second)))
	wait(limited, 2700, true)
	fallbackStatus := wait(failsafe, 4200, false)
	if fallbackStatus.At.Sub(*initial.Heartbeat) < 120*time.Second {
		t.Fatal("early fallback")
	}
	send(uc.LoadLimit{Value: 1000, IsActive: true}, false)
	wait(failsafe, 4200, false)
	ucGuard.StartHeartbeat()
	wait(failsafe, 4200, true)
	send(uc.LoadLimit{Value: 9000, IsActive: true}, false)
	wait(failsafe, 4200, true)
	send(uc.LoadLimit{Value: 2400, IsActive: true}, true)
	wait(limited, 2400, true)
}
