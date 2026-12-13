package hcore

import (
	"errors"
	"io"
	"testing"
	"time"
)

// slowStart is an answer whose first slowBytes come at slowRate and the rest at fastRate, on a
// fake clock that each read moves on.
type slowStart struct {
	left, slowBytes    int64
	slowRate, fastRate float64 // bytes a second
	sent               int64
	clock              *time.Time
	fail               error
}

func (s *slowStart) Read(p []byte) (int, error) {
	if s.left == 0 {
		if s.fail != nil {
			return 0, s.fail
		}
		return 0, io.EOF
	}
	n := min(int64(len(p)), s.left, 16<<10)
	rate := s.fastRate
	if s.sent < s.slowBytes {
		rate = s.slowRate
	}
	*s.clock = s.clock.Add(time.Duration(float64(n) / rate * float64(time.Second)))
	s.left -= n
	s.sent += n
	return int(n), nil
}

func TestDownloadRateLeavesOutTheSlowStart(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		name               string
		size, slow         int64
		slowRate, fastRate float64
	}{
		// a fast link: the first megabyte at a tenth of the speed
		{"fast", 5 * mb, 1 * mb, 1 * mb, 10 * mb},
		// a slow one: the first second slow, the clock starts by time
		{"slow", 5 * mb, 100 << 10, 100 << 10, 400 << 10},
		{"steady", 5 * mb, 0, 0, 4 * mb},
	} {
		clock := time.Unix(1000, 0)
		first := clock
		body := &slowStart{left: c.size, slowBytes: c.slow, slowRate: c.slowRate, fastRate: c.fastRate, clock: &clock}
		rate, err := downloadRate(body, c.size, first, func() time.Time { return clock })
		if err != nil {
			t.Fatal(c.name, err)
		}
		whole := float64(c.size) / clock.Sub(first).Seconds()
		if got := float64(rate); got < 0.95*c.fastRate || got > 1.05*c.fastRate {
			t.Fatalf("%s: %.0f B/s, the steady speed is %.0f (first byte to last: %.0f)", c.name, got, c.fastRate, whole)
		}
	}
}

func TestDownloadRateOfAShortAnswerMeasuresAllOfIt(t *testing.T) {
	clock := time.Unix(1000, 0)
	first := clock
	// asked for 4 MB, the answer was 100 KB: nothing is past the start, the whole is measured
	body := &slowStart{left: 100 << 10, fastRate: 1 << 20, clock: &clock}
	rate, err := downloadRate(body, 4<<20, first, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	if want := float64(1 << 20); float64(rate) < 0.95*want || float64(rate) > 1.05*want {
		t.Fatalf("%d B/s, want %.0f", rate, want)
	}
}

func TestDownloadRateFailsOnABrokenAnswer(t *testing.T) {
	clock := time.Unix(1000, 0)
	broken := errors.New("reset")
	body := &slowStart{left: 1 << 20, fastRate: 1 << 20, clock: &clock, fail: broken}
	if _, err := downloadRate(body, 1<<20, clock, func() time.Time { return clock }); !errors.Is(err, broken) {
		t.Fatalf("err %v, want %v", err, broken)
	}
	if _, err := downloadRate(&slowStart{clock: &clock}, 1<<20, time.Time{}, func() time.Time { return clock }); err == nil {
		t.Fatal("no first byte time, and no error")
	}
}
