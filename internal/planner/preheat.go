// Package planner models an idealized thermal store in the simulator.
package planner

import "math"

const Steps = 96

// Preheat chooses lower, baseline, or higher power in each quarter-hour.
// Adjacent power levels differ by one storage unit per slot. A discharge is
// allowed only after charging has stored energy, and the day ends at baseline.
func Preheat(cost [Steps][3]float64, capacity int) [Steps]int {
	capacity = min(max(capacity, 0), Steps)
	var result [Steps]int
	next := make([]float64, capacity+1)
	for state := 1; state <= capacity; state++ {
		next[state] = math.Inf(1)
	}
	var choices [Steps][Steps + 1]int
	for i := Steps - 1; i >= 0; i-- {
		current := make([]float64, capacity+1)
		for state := range current {
			current[state] = cost[i][1] + next[state]
			for _, adjustment := range []int{-1, 1} {
				after := state + adjustment
				if after < 0 || after > capacity {
					continue
				}
				candidate := cost[i][adjustment+1] + next[after]
				if candidate < current[state] {
					current[state] = candidate
					choices[i][state] = adjustment
				}
			}
		}
		next = current
	}
	stored := 0
	for i := range result {
		result[i] = choices[i][stored]
		stored += result[i]
	}
	return result
}
