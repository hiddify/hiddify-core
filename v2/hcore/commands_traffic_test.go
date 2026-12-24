package hcore

import "testing"

func TestTrafficSince(t *testing.T) {
	for _, c := range []struct{ previous, current, want int64 }{
		{0, 0, 0},
		{100, 150, 50},
		{5000, 20, 20}, // the core started again
	} {
		if got := trafficSince(c.previous, c.current); got != c.want {
			t.Errorf("trafficSince(%d, %d) = %d, want %d", c.previous, c.current, got, c.want)
		}
	}
}
