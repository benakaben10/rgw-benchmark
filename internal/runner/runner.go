// Package runner chay kich ban: preload, cac phase (tron op hoac doc nguoi), don dep; tung target lan luot.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"rgwbench/internal/report"
	"rgwbench/internal/scenario"
	"rgwbench/internal/workload"
)

type Runner struct {
	S   *scenario.Scenario
	Out io.Writer
}

var errVerify = errors.New("verify: noi dung doc ve khac noi dung da ghi")

// Run chay moi phase tren tung target, tra ket qua da thu.
func (r *Runner) Run(ctx context.Context, targets []scenario.Target) []report.Phase {
	var out []report.Phase
	for _, t := range targets {
		if ctx.Err() != nil {
			break
		}
		out = append(out, r.runTarget(ctx, t)...)
	}
	return out
}

func (r *Runner) maxConc() int {
	m := r.S.Preload.Concurrency
	for _, p := range r.S.Phases {
		if p.Concurrency > m {
			m = p.Concurrency
		}
	}
	return m
}

func (r *Runner) runTarget(ctx context.Context, t scenario.Target) []report.Phase {
	cli := NewClient(t, r.maxConc(), r.S.Safety.RequestTimeout)
	gen := workload.NewGen(r.S.Workload)
	pool := &workload.Pool{}
	fmt.Fprintf(r.Out, "== target %s: %s/%s\n", t.Name, t.Endpoint, t.Bucket)
	if t.CreateBucket {
		_, err := cli.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(t.Bucket)})
		var owned *types.BucketAlreadyOwnedByYou
		if err != nil && !errors.As(err, &owned) {
			fmt.Fprintf(r.Out, "   tao bucket loi (bo qua neu bucket da co): %v\n", err)
		}
	}
	var res []report.Phase
	if n := r.S.Preload.Objects; n > 0 {
		p := scenario.Phase{Name: "preload", Mode: "mix", Concurrency: r.S.Preload.Concurrency, Rate: r.S.Preload.Rate,
			Mix: map[string]int{"put": 1}, MaxOps: int64(n), Duration: time.Duration(r.S.Safety.MaxPhaseSeconds) * time.Second}
		pr := r.runPhase(ctx, cli, t, p, gen, pool, nil)
		res = append(res, pr)
		if pr.Aborted != "" {
			return res
		}
	}
	cold := pool.Snapshot(mrand.New(mrand.NewPCG(uint64(time.Now().UnixNano()), 1)))
	for _, p := range r.S.Phases {
		if ctx.Err() != nil {
			break
		}
		var keys []workload.Object
		if p.Mode == "cold" {
			keys, cold = cold, nil // moi object preload chi doc nguoi mot lan
			if len(keys) == 0 {
				res = append(res, report.Phase{Target: t.Name, Phase: p.Name, Mode: p.Mode, Aborted: "khong con object preload chua doc"})
				continue
			}
		}
		pr := r.runPhase(ctx, cli, t, p, gen, pool, keys)
		res = append(res, pr)
	}
	if t.Cleanup {
		r.cleanup(ctx, cli, t, pool)
	}
	return res
}

func (r *Runner) runPhase(ctx context.Context, cli *s3.Client, t scenario.Target, p scenario.Phase,
	gen *workload.Gen, pool *workload.Pool, coldKeys []workload.Object) report.Phase {
	st := newStats()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var tokens <-chan time.Time
	if p.Rate > 0 {
		tk := time.NewTicker(time.Second / time.Duration(p.Rate))
		defer tk.Stop()
		tokens = tk.C
	}
	ops, weights, total := mixTable(p.Mix)
	var issued, cursor atomic.Int64
	var aborted atomic.Value
	var wg sync.WaitGroup

	measureStart := time.Now()
	if p.Warmup > 0 {
		measureStart = measureStart.Add(p.Warmup)
		time.AfterFunc(p.Warmup, st.start)
	} else {
		st.start()
	}
	end := time.Time{}
	if p.Duration > 0 {
		end = measureStart.Add(p.Duration)
	}

	for w := 0; w < p.Concurrency; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rnd := mrand.New(mrand.NewPCG(uint64(w)+1, uint64(time.Now().UnixNano())))
			buf := make([]byte, 0, 64<<10)
			for ctx.Err() == nil {
				if !end.IsZero() && time.Now().After(end) {
					return
				}
				if p.MaxOps > 0 && issued.Add(1) > p.MaxOps {
					return
				}
				if tokens != nil {
					select {
					case <-tokens:
					case <-ctx.Done():
						return
					}
				}
				var op string
				var obj workload.Object
				if coldKeys != nil {
					i := cursor.Add(1) - 1
					if i >= int64(len(coldKeys)) {
						return
					}
					op, obj = "get", coldKeys[i]
				} else {
					op = pickOp(rnd, ops, weights, total)
				}
				buf = r.do(ctx, cli, t, op, obj, coldKeys != nil, gen, pool, st, rnd, buf)
			}
		}(w)
	}

	// Theo doi: in tien do theo khoang, dung phase khi ti le loi vuot nguong.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	tick := time.NewTicker(r.S.Safety.ReportInterval)
	defer tick.Stop()
	prev := st.snapshot()
	prevT := time.Now()
	start := time.Now()
loop:
	for {
		select {
		case <-done:
			break loop
		case now := <-tick.C:
			cur := st.snapshot()
			per := map[string][3]float64{}
			for op, o := range cur {
				po := prev[op]
				per[op] = [3]float64{float64(o.ok-po.ok) / now.Sub(prevT).Seconds(), o.h.Quantile(0.99), float64(o.errs - po.errs)}
			}
			report.Interval(r.Out, t.Name, p.Name, now.Sub(start), per)
			prev, prevT = cur, now
			ok, errs := st.totals()
			if n := ok + errs; n >= r.S.Safety.MinOps && float64(errs)/float64(n) > r.S.Safety.MaxErrorRate {
				aborted.Store(fmt.Sprintf("ti le loi %.1f%% vuot %.1f%%", 100*float64(errs)/float64(n), 100*r.S.Safety.MaxErrorRate))
				cancel()
			}
		}
	}
	secs := time.Since(measureStart).Seconds()
	if secs <= 0 {
		secs = time.Since(start).Seconds()
	}
	ph := report.Phase{Target: t.Name, Phase: p.Name, Mode: p.Mode, Concurrency: p.Concurrency, Rate: p.Rate, Mix: p.Mix,
		Started: start, Seconds: secs, Ops: map[string]report.Op{}}
	st.mu.Lock()
	var totalOK int64
	for op, o := range st.ops {
		totalOK += o.ok
		ph.Ops[op] = report.Op{OK: o.ok, Errors: o.errs, OpsPerS: float64(o.ok) / secs, MBPerS: float64(o.bytes) / 1e6 / secs,
			MeanMS: o.h.MeanMS(), P50MS: o.h.Quantile(.5), P90MS: o.h.Quantile(.9), P99MS: o.h.Quantile(.99),
			P999MS: o.h.Quantile(.999), MaxMS: o.h.MaxMS()}
	}
	if len(st.errCodes) > 0 {
		ph.ErrorCodes = st.errCodes
	}
	ph.FirstError, ph.VerifyFailures = st.firstErr, st.verifyBad
	st.mu.Unlock()
	ph.TotalOpsPerS = float64(totalOK) / secs
	if a := aborted.Load(); a != nil {
		ph.Aborted = a.(string)
		fmt.Fprintf(os.Stderr, "!! %s/%s dung: %s (loi dau: %s)\n", t.Name, p.Name, ph.Aborted, ph.FirstError)
	}
	return ph
}

func (r *Runner) do(ctx context.Context, cli *s3.Client, t scenario.Target, op string, obj workload.Object, have bool,
	gen *workload.Gen, pool *workload.Pool, st *Stats, rnd *mrand.Rand, buf []byte) []byte {
	b := aws.String(t.Bucket)
	switch op {
	case "put":
		key, size := gen.Key(rnd), gen.Size(rnd)
		if cap(buf) < size {
			buf = make([]byte, size)
		}
		body := buf[:size]
		workload.Fill(body, key)
		t0 := time.Now()
		_, err := cli.PutObject(ctx, &s3.PutObjectInput{Bucket: b, Key: aws.String(key), Body: bytes.NewReader(body), ContentLength: aws.Int64(int64(size))})
		st.record(op, time.Since(t0), int64(size), err)
		if err == nil {
			pool.Add(workload.Object{Key: key, Size: size})
		}
	case "get", "head":
		if !have {
			var ok bool
			if obj, ok = pool.Pick(rnd); !ok {
				return buf // chua co object: bo qua (khong tinh)
			}
		}
		t0 := time.Now()
		if op == "head" {
			o, err := cli.HeadObject(ctx, &s3.HeadObjectInput{Bucket: b, Key: aws.String(obj.Key)})
			if err == nil && aws.ToInt64(o.ContentLength) != int64(obj.Size) {
				err = errVerify
			}
			st.record(op, time.Since(t0), 0, err)
			return buf
		}
		o, err := cli.GetObject(ctx, &s3.GetObjectInput{Bucket: b, Key: aws.String(obj.Key)})
		var n int
		if err == nil {
			if cap(buf) < obj.Size+1 {
				buf = make([]byte, obj.Size+1)
			}
			n, err = io.ReadFull(o.Body, buf[:obj.Size])
			o.Body.Close()
			if err == nil && r.S.Workload.Verify {
				want := make([]byte, obj.Size)
				workload.Fill(want, obj.Key)
				if !bytes.Equal(want, buf[:obj.Size]) {
					err = errVerify
					st.badVerify()
				}
			}
		}
		st.record(op, time.Since(t0), int64(n), err)
	case "delete":
		var ok bool
		if obj, ok = pool.Take(rnd); !ok {
			return buf
		}
		t0 := time.Now()
		_, err := cli.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: b, Key: aws.String(obj.Key)})
		st.record(op, time.Since(t0), 0, err)
	}
	return buf
}

func (r *Runner) cleanup(ctx context.Context, cli *s3.Client, t scenario.Target, pool *workload.Pool) {
	objs := pool.Snapshot(mrand.New(mrand.NewPCG(1, 2)))
	fmt.Fprintf(r.Out, "   don dep %d object tren %s\n", len(objs), t.Name)
	var failed atomic.Int64
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i := 0; i < len(objs); i += 1000 {
		batch := objs[i:min(i+1000, len(objs))]
		ids := make([]types.ObjectIdentifier, len(batch))
		for j, o := range batch {
			ids[j] = types.ObjectIdentifier{Key: aws.String(o.Key)}
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			out, err := cli.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(t.Bucket), Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)}})
			if err != nil {
				failed.Add(int64(len(ids)))
				return
			}
			failed.Add(int64(len(out.Errors)))
		}()
	}
	wg.Wait()
	if n := failed.Load(); n > 0 {
		fmt.Fprintf(r.Out, "   %d object khong xoa duoc (target co the khong cho DELETE)\n", n)
	}
}

func mixTable(m map[string]int) ([]string, []int, int) {
	ops := make([]string, 0, len(m))
	for k := range m {
		ops = append(ops, k)
	}
	sort.Strings(ops)
	ws := make([]int, len(ops))
	total := 0
	for i, k := range ops {
		ws[i] = m[k]
		total += m[k]
	}
	return ops, ws, total
}

func pickOp(r *mrand.Rand, ops []string, ws []int, total int) string {
	x := r.IntN(total)
	for i, w := range ws {
		if x < w {
			return ops[i]
		}
		x -= w
	}
	return ops[len(ops)-1]
}
