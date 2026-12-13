package workload

import (
	"bytes"
	mrand "math/rand/v2"
	"regexp"
	"testing"

	"rgwbench/internal/scenario"
)

func TestKeyAndFill(t *testing.T) {
	g := NewGen(scenario.Workload{KeyPattern: "cam-{camera}/{ts}/{rand}-{seq}.ts", Cameras: 10, Size: scenario.SizeSpec{Min: 10, Max: 20}})
	r := mrand.New(mrand.NewPCG(1, 2))
	k := g.Key(r)
	if !regexp.MustCompile(`^cam-0000[0-9]/\d{14}/[0-9a-f]{12}-000000000001\.ts$`).MatchString(k) {
		t.Fatalf("key sai dang: %s", k)
	}
	for i := 0; i < 1000; i++ {
		if s := g.Size(r); s < 10 || s > 20 {
			t.Fatalf("size %d ngoai khoang", s)
		}
	}
	a, b := make([]byte, 4096), make([]byte, 4096)
	Fill(a, k)
	Fill(b, k)
	if !bytes.Equal(a, b) {
		t.Fatal("Fill khong xac dinh")
	}
	Fill(b, k+"x")
	if bytes.Equal(a, b) {
		t.Fatal("hai key cho cung noi dung")
	}
	d := NewGen(scenario.Workload{Cameras: 1, Size: scenario.SizeSpec{Dist: []scenario.WeightSize{{Size: 1, Weight: 9}, {Size: 2, Weight: 1}}}})
	n2 := 0
	for i := 0; i < 10000; i++ {
		if d.Size(r) == 2 {
			n2++
		}
	}
	if n2 < 800 || n2 > 1200 {
		t.Fatalf("phan bo dist lech: %d/10000", n2)
	}
}

func TestPool(t *testing.T) {
	var p Pool
	r := mrand.New(mrand.NewPCG(1, 2))
	for i := 0; i < 5; i++ {
		p.Add(Object{Key: string(rune('a' + i)), Size: i})
	}
	if _, ok := p.Take(r); !ok || p.Len() != 4 {
		t.Fatal("Take sai")
	}
	if len(p.Snapshot(r)) != 4 {
		t.Fatal("Snapshot sai")
	}
}
