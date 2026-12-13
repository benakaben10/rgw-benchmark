package runner

import (
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/aws/smithy-go"

	"rgwbench/internal/hist"
)

// opStats la so lieu cua mot loai thao tac.
type opStats struct {
	ok, errs, bytes int64
	h               hist.H
}

// Stats gom so lieu cua mot phase; khoa ngan vi moi op chi ghi vai truong.
type Stats struct {
	mu        sync.Mutex
	ops       map[string]*opStats
	errCodes  map[string]int64
	firstErr  string
	verifyBad int64
	recording bool
}

func newStats() *Stats {
	return &Stats{ops: map[string]*opStats{}, errCodes: map[string]int64{}}
}

func (s *Stats) get(op string) *opStats {
	o := s.ops[op]
	if o == nil {
		o = &opStats{}
		s.ops[op] = o
	}
	return o
}

func (s *Stats) record(op string, d time.Duration, n int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.recording {
		return
	}
	o := s.get(op)
	if err != nil {
		o.errs++
		s.errCodes[op+":"+errCode(err)]++
		if s.firstErr == "" {
			s.firstErr = op + ": " + err.Error()
		}
		return
	}
	o.ok++
	o.bytes += n
	o.h.Record(d)
}

func (s *Stats) badVerify() {
	s.mu.Lock()
	s.verifyBad++
	s.mu.Unlock()
}

func (s *Stats) start() {
	s.mu.Lock()
	s.recording = true
	s.mu.Unlock()
}

// totals tra tong ok va loi.
func (s *Stats) totals() (ok, errs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.ops {
		ok += o.ok
		errs += o.errs
	}
	return
}

// snapshot sao chep so lieu (de in theo khoang hoac ket thuc).
func (s *Stats) snapshot() map[string]opStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]opStats, len(s.ops))
	for k, v := range s.ops {
		out[k] = *v
	}
	return out
}

func errCode(err error) string {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		return ae.ErrorCode()
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return "conn_refused"
	case strings.Contains(msg, "connection reset"), strings.Contains(msg, "EOF"):
		return "conn_reset"
	case strings.Contains(msg, "verify"):
		return "verify"
	}
	return "other"
}
