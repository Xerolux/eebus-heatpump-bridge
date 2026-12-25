package itpcm

import (
	"testing"
	"time"
)

func TestCommittedNegotiation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	negotiation, err := NewNegotiation(Options{RequestTimeout: time.Minute, UnsolicitedDelay: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}

	if err := negotiation.Request(now); err != nil {
		t.Fatal(err)
	}
	if status := negotiation.Status(now); !status.TableWritable || !status.UpdateRequired {
		t.Fatalf("request flags = %+v", status)
	}
	if err := negotiation.OpenUnsolicited(now); err == nil {
		t.Fatal("unsolicited window opened during request")
	}
	updatePlan, err := negotiation.AcceptTable(now.Add(time.Second))
	if err != nil || !updatePlan {
		t.Fatalf("solicited table: update=%v err=%v", updatePlan, err)
	}
	if status := negotiation.Status(now); status.TableWritable || status.UpdateRequired {
		t.Fatalf("write window stayed open: %+v", status)
	}
	if err := negotiation.FinishPlan(now.Add(2*time.Second), true); err != nil {
		t.Fatal(err)
	}
	if err := negotiation.OpenUnsolicited(now.Add(6 * time.Second)); err == nil {
		t.Fatal("unsolicited window opened before holdoff")
	}
	afterHoldoff := now.Add(7 * time.Second)
	if err := negotiation.OpenUnsolicited(afterHoldoff); err != nil {
		t.Fatal(err)
	}
	if status := negotiation.Status(afterHoldoff); !status.TableWritable || status.UpdateRequired {
		t.Fatalf("unsolicited flags = %+v", status)
	}
	updatePlan, err = negotiation.AcceptTable(afterHoldoff)
	if err != nil || updatePlan {
		t.Fatalf("unsolicited table: update=%v err=%v", updatePlan, err)
	}
	negotiation.CloseUnsolicited()
	if _, err := negotiation.AcceptTable(afterHoldoff); err == nil {
		t.Fatal("table accepted after closing window")
	}
}

func TestRequestTimeout(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	negotiation, err := NewNegotiation(Options{RequestTimeout: time.Minute, UnsolicitedDelay: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := negotiation.Request(now); err != nil {
		t.Fatal(err)
	}
	deadline := now.Add(time.Minute)
	if _, err := negotiation.AcceptTable(deadline); err == nil {
		t.Fatal("late table accepted")
	}
	if status := negotiation.Status(deadline); status.Phase != Autonomous || status.TableWritable || status.UpdateRequired {
		t.Fatalf("timeout status = %+v", status)
	}
	if err := negotiation.OpenUnsolicited(deadline); err == nil {
		t.Fatal("unsolicited window opened before holdoff")
	}
	if err := negotiation.Request(deadline); err != nil {
		t.Fatalf("retry: %v", err)
	}
}
