// rgwbench: benchmark S3 cho Ceph RGW (va gateway S3 bat ky) theo kich ban YAML.
//
//	rgwbench example > scenario.yaml
//	rgwbench run -f scenario.yaml [-targets rgw,packgw] [-out results]
//	rgwbench report results/<file>.json
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"rgwbench/internal/report"
	"rgwbench/internal/runner"
	"rgwbench/internal/scenario"
)

//go:embed example.yaml
var example string

const usage = `rgwbench: benchmark S3 cho Ceph RGW theo kich ban YAML

  rgwbench example                 in kich ban mau
  rgwbench run -f scenario.yaml    chay (tuy chon: -targets a,b  -out thu-muc)
  rgwbench report file.json        in lai bang ket qua va so sanh

Credential lay tu bien moi truong ghi trong kich ban (access_key_env, secret_key_env).
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "example":
		fmt.Print(example)
	case "run":
		os.Exit(run(os.Args[2:]))
	case "report":
		if len(os.Args) < 3 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		r, err := report.Load(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		printAll(r)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func run(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	file := fs.String("f", "scenario.yaml", "kich ban")
	only := fs.String("targets", "", "chi chay cac target nay (cach nhau dau phay)")
	outDir := fs.String("out", "results", "thu muc ghi ket qua JSON")
	_ = fs.Parse(args)
	s, err := scenario.Load(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	targets := s.Targets
	if *only != "" {
		want := strings.Split(*only, ",")
		targets = slices.DeleteFunc(slices.Clone(targets), func(t scenario.Target) bool { return !slices.Contains(want, t.Name) })
		if len(targets) == 0 {
			fmt.Fprintln(os.Stderr, "khong co target nao khop -targets")
			return 1
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	host, _ := os.Hostname()
	r := &report.Run{Scenario: s.Name, Started: time.Now().UTC(), Host: host}
	r.Phases = (&runner.Runner{S: s, Out: os.Stdout}).Run(ctx, targets)
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	path := filepath.Join(*outDir, fmt.Sprintf("%s-%s.json", s.Name, r.Started.Format("20060102-150405")))
	if err := r.Save(path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println()
	printAll(r)
	fmt.Println("\nket qua:", path)
	for _, p := range r.Phases {
		if p.Aborted != "" || p.VerifyFailures > 0 {
			return 3
		}
	}
	return 0
}

func printAll(r *report.Run) {
	fmt.Printf("kich ban %s, bat dau %s, may %s\n\n", r.Scenario, r.Started.Format(time.RFC3339), r.Host)
	report.Table(os.Stdout, r.Phases)
	var main []report.Phase
	for _, p := range r.Phases {
		if p.Phase != "preload" {
			main = append(main, p)
		}
	}
	fmt.Println("\nso voi target dau tien:")
	report.Compare(os.Stdout, main)
}
