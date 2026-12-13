// Package hist la histogram do tre log-tuyen tinh: bo nho co dinh, sai so tuong doi ~1%,
// gop duoc giua cac worker va giua cac khoang thoi gian.
package hist

import (
	"math"
	"time"
)

const (
	growth  = 1.01
	minUS   = 1.0
	buckets = 2048 // 1us .. ~ 7 gio
)

var logG = math.Log(growth)

type H struct {
	counts [buckets]uint64
	n      uint64
	sumUS  float64
	maxUS  float64
	minUS  float64
}

func index(us float64) int {
	if us <= minUS {
		return 0
	}
	i := int(math.Log(us/minUS)/logG) + 1
	if i >= buckets {
		i = buckets - 1
	}
	return i
}

func upper(i int) float64 { return minUS * math.Pow(growth, float64(i)) }

func (h *H) Record(d time.Duration) {
	us := float64(d.Nanoseconds()) / 1e3
	h.counts[index(us)]++
	h.n++
	h.sumUS += us
	if us > h.maxUS {
		h.maxUS = us
	}
	if h.n == 1 || us < h.minUS {
		h.minUS = us
	}
}

func (h *H) Merge(o *H) {
	if o.n == 0 {
		return
	}
	for i, c := range o.counts {
		h.counts[i] += c
	}
	if h.n == 0 || o.minUS < h.minUS {
		h.minUS = o.minUS
	}
	h.n += o.n
	h.sumUS += o.sumUS
	if o.maxUS > h.maxUS {
		h.maxUS = o.maxUS
	}
}

func (h *H) Reset() { *h = H{} }

func (h *H) Count() uint64 { return h.n }

// Quantile tra do tre (ms) o phan vi q (0..1).
func (h *H) Quantile(q float64) float64 {
	if h.n == 0 {
		return 0
	}
	if q >= 1 {
		return h.maxUS / 1e3
	}
	target := uint64(math.Ceil(q * float64(h.n)))
	if target == 0 {
		target = 1
	}
	var acc uint64
	for i, c := range h.counts {
		acc += c
		if acc >= target {
			v := upper(i)
			if v > h.maxUS {
				v = h.maxUS
			}
			return v / 1e3
		}
	}
	return h.maxUS / 1e3
}

func (h *H) MeanMS() float64 {
	if h.n == 0 {
		return 0
	}
	return h.sumUS / float64(h.n) / 1e3
}

func (h *H) MaxMS() float64 { return h.maxUS / 1e3 }
func (h *H) MinMS() float64 { return h.minUS / 1e3 }
