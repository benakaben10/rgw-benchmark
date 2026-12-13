package hist

import (
	"math"
	"testing"
	"time"
)

func TestQuantiles(t *testing.T) {
	var h H
	for i := 1; i <= 10000; i++ {
		h.Record(time.Duration(i) * time.Millisecond / 10) // 0.1ms .. 1000ms deu
	}
	for _, c := range []struct{ q, want float64 }{{0.5, 500}, {0.9, 900}, {0.99, 990}, {1, 1000}} {
		got := h.Quantile(c.q)
		if math.Abs(got-c.want)/c.want > 0.015 {
			t.Errorf("q=%v: %v, muon ~%v", c.q, got, c.want)
		}
	}
	if m := h.MeanMS(); math.Abs(m-500.05) > 0.01 {
		t.Errorf("mean %v", m)
	}
	var a, b H
	a.Record(time.Millisecond)
	b.Record(3 * time.Millisecond)
	a.Merge(&b)
	if a.Count() != 2 || a.MaxMS() != 3 || a.MinMS() != 1 {
		t.Errorf("merge sai: %d %v %v", a.Count(), a.MaxMS(), a.MinMS())
	}
}
