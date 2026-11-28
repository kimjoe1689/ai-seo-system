package scheduler

import (
	"testing"
	"time"
)

func TestDueSlots(t *testing.T) {
	cases := []struct {
		elapsed time.Duration
		daily   int
		want    int
	}{
		{0, 3, 1},                            // first slot opens at midnight
		{7*time.Hour + 59*time.Minute, 3, 1}, // interval is 8h
		{8 * time.Hour, 3, 2},
		{16 * time.Hour, 3, 3},
		{23*time.Hour + 59*time.Minute, 3, 3}, // never above the daily quota
		{12 * time.Hour, 1, 1},
		{5 * time.Hour, 0, 0},
	}
	for _, c := range cases {
		if got := DueSlots(c.elapsed, c.daily); got != c.want {
			t.Errorf("DueSlots(%v, %d) = %d, want %d", c.elapsed, c.daily, got, c.want)
		}
	}
}
