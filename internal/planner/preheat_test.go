package planner

import "testing"

func TestPreheatShiftsEnergyWithinStorageLimit(t *testing.T) {
	var cost [Steps][3]float64
	for i := range cost {
		cost[i] = [3]float64{0, 5, 10}
	}
	cost[0] = [3]float64{0, 1, 2}
	cost[1] = [3]float64{0, 20, 40}
	result := Preheat(cost, 1)
	if result[0] != 1 || result[1] != -1 {
		t.Fatalf("first slots = %v, want charge then discharge", result[:2])
	}
	stored := 0
	for _, adjustment := range result {
		stored += adjustment
		if stored < 0 || stored > 1 {
			t.Fatalf("storage = %d", stored)
		}
	}
	if stored != 0 {
		t.Fatal("plan changed net energy")
	}
}
