package stream

import "testing"

// Two keyframes a couple of frames apart: a read aimed at the first lands on
// the second, so a segment can only start at the second.
func TestPlanSkipsCrowdedKeyframes(t *testing.T) {
	plan := planFromKeyframes([]float64{0, 7, 14, 14.083, 21}, 30, 6)
	want := []segment{{0, 7}, {7, 14.083}, {14.083, 21}, {21, 30}}
	if len(plan) != len(want) {
		t.Fatalf("plan = %v", plan)
	}
	for i := range want {
		if plan[i] != want[i] {
			t.Errorf("segment %d = %v, want %v", i, plan[i], want[i])
		}
	}
}
