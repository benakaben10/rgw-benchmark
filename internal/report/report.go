// Package report dinh nghia ket qua (JSON) va in bang tom tat/so sanh.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

type Op struct {
	OK      int64   `json:"ok"`
	Errors  int64   `json:"errors"`
	OpsPerS float64 `json:"ops_per_s"`
	MBPerS  float64 `json:"mb_per_s"`
	MeanMS  float64 `json:"mean_ms"`
	P50MS   float64 `json:"p50_ms"`
	P90MS   float64 `json:"p90_ms"`
	P99MS   float64 `json:"p99_ms"`
	P999MS  float64 `json:"p999_ms"`
	MaxMS   float64 `json:"max_ms"`
}

type Phase struct {
	Target         string           `json:"target"`
	Phase          string           `json:"phase"`
	Mode           string           `json:"mode"`
	Concurrency    int              `json:"concurrency"`
	Rate           int              `json:"rate,omitempty"`
	Mix            map[string]int   `json:"mix,omitempty"`
	Started        time.Time        `json:"started"`
	Seconds        float64          `json:"seconds"`
	TotalOpsPerS   float64          `json:"total_ops_per_s"`
	Ops            map[string]Op    `json:"ops"`
	ErrorCodes     map[string]int64 `json:"error_codes,omitempty"`
	FirstError     string           `json:"first_error,omitempty"`
	VerifyFailures int64            `json:"verify_failures"`
	Aborted        string           `json:"aborted,omitempty"`
}

type Run struct {
	Scenario string    `json:"scenario"`
	Started  time.Time `json:"started"`
	Host     string    `json:"host"`
	Phases   []Phase   `json:"phases"`
}

func (r *Run) Save(path string) error {
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func Load(path string) (*Run, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Run
	return &r, json.Unmarshal(b, &r)
}

func opNames(ps []Phase) []string {
	set := map[string]bool{}
	for _, p := range ps {
		for k := range p.Ops {
			set[k] = true
		}
	}
	order := []string{"put", "get", "head", "delete"}
	var out []string
	for _, k := range order {
		if set[k] {
			out = append(out, k)
		}
	}
	return out
}

// Table in bang theo phase: moi dong mot target va mot loai op.
func Table(w io.Writer, ps []Phase) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "phase\ttarget\top\tok\terr\top/s\tMB/s\tmean ms\tp50\tp90\tp99\tp99.9\tmax\tverify_bad\t")
	for _, p := range ps {
		for _, op := range opNames([]Phase{p}) {
			o := p.Ops[op]
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%.1f\t%.2f\t%.1f\t%.1f\t%.1f\t%.1f\t%.1f\t%.1f\t%d\t\n",
				p.Phase, p.Target, op, o.OK, o.Errors, o.OpsPerS, o.MBPerS, o.MeanMS, o.P50MS, o.P90MS, o.P99MS, o.P999MS, o.MaxMS, p.VerifyFailures)
		}
		if p.Aborted != "" {
			fmt.Fprintf(tw, "%s\t%s\tDUNG\t\t\t\t\t\t\t\t\t\t\t\t\n", p.Phase, p.Target)
		}
	}
	tw.Flush()
}

// Compare in so sanh moi target voi target dau tien (baseline) cho tung phase va op.
func Compare(w io.Writer, ps []Phase) {
	byPhase := map[string][]Phase{}
	var order []string
	for _, p := range ps {
		if _, ok := byPhase[p.Phase]; !ok {
			order = append(order, p.Phase)
		}
		byPhase[p.Phase] = append(byPhase[p.Phase], p)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "phase\top\ttarget\top/s\tvs base\tp99 ms\tvs base\t")
	for _, name := range order {
		group := byPhase[name]
		if len(group) < 2 {
			continue
		}
		base := group[0]
		for _, op := range opNames(group) {
			for _, p := range group {
				o, b := p.Ops[op], base.Ops[op]
				fmt.Fprintf(tw, "%s\t%s\t%s\t%.1f\t%s\t%.1f\t%s\t\n", name, op, p.Target, o.OpsPerS, ratio(o.OpsPerS, b.OpsPerS), o.P99MS, ratio(o.P99MS, b.P99MS))
			}
		}
	}
	tw.Flush()
}

func ratio(a, b float64) string {
	if b == 0 {
		return "-"
	}
	return fmt.Sprintf("%+.0f%%", (a/b-1)*100)
}

// Interval in mot dong tien do.
func Interval(w io.Writer, target, phase string, elapsed time.Duration, per map[string][3]float64) {
	keys := make([]string, 0, len(per))
	for k := range per {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		v := per[k]
		parts = append(parts, fmt.Sprintf("%s %.0f op/s p99(luy ke) %.0fms loi %.0f", k, v[0], v[1], v[2]))
	}
	fmt.Fprintf(w, "[%s/%s %4.0fs] %s\n", target, phase, elapsed.Seconds(), strings.Join(parts, " | "))
}
