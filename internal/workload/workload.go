// Package workload sinh key, kich thuoc va noi dung object. Noi dung suy ra tu key nen
// GET kiem duoc tung byte ma khong can luu du lieu da ghi.
package workload

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	mrand "math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rgwbench/internal/scenario"
)

// Object la mot object da ghi thanh cong.
type Object struct {
	Key  string
	Size int
}

type Gen struct {
	pattern string
	cameras int
	size    scenario.SizeSpec
	total   int
	seq     atomic.Int64
}

func NewGen(w scenario.Workload) *Gen {
	g := &Gen{pattern: w.KeyPattern, cameras: w.Cameras, size: w.Size}
	for _, d := range w.Size.Dist {
		g.total += d.Weight
	}
	return g
}

func (g *Gen) Key(r *mrand.Rand) string {
	var rb [6]byte
	_, _ = rand.Read(rb[:])
	s := g.seq.Add(1)
	return strings.NewReplacer(
		"{camera}", fmt.Sprintf("%05d", r.IntN(g.cameras)),
		"{ts}", time.Now().UTC().Format("20060102150405"),
		"{rand}", hex.EncodeToString(rb[:]),
		"{seq}", fmt.Sprintf("%012d", s),
	).Replace(g.pattern)
}

func (g *Gen) Size(r *mrand.Rand) int {
	switch {
	case g.size.Fixed > 0:
		return g.size.Fixed
	case len(g.size.Dist) > 0:
		x := r.IntN(g.total)
		for _, d := range g.size.Dist {
			if x < d.Weight {
				return d.Size
			}
			x -= d.Weight
		}
	}
	return g.size.Min + r.IntN(g.size.Max-g.size.Min+1)
}

// Fill ghi noi dung xac dinh cua key vao buf[:size] (ChaCha8, hat giong = sha256(key)).
func Fill(buf []byte, key string) {
	seed := sha256.Sum256([]byte(key))
	_, _ = mrand.NewChaCha8(seed).Read(buf)
}

// Pool la tap object da ghi, dung cho GET/HEAD/DELETE.
type Pool struct {
	mu   sync.RWMutex
	objs []Object
}

func (p *Pool) Add(o Object) {
	p.mu.Lock()
	p.objs = append(p.objs, o)
	p.mu.Unlock()
}

func (p *Pool) Len() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.objs)
}

// Pick chon ngau nhien mot object (false neu pool rong).
func (p *Pool) Pick(r *mrand.Rand) (Object, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.objs) == 0 {
		return Object{}, false
	}
	return p.objs[r.IntN(len(p.objs))], true
}

// Take lay ngau nhien va bo object khoi pool (cho DELETE).
func (p *Pool) Take(r *mrand.Rand) (Object, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.objs)
	if n == 0 {
		return Object{}, false
	}
	i := r.IntN(n)
	o := p.objs[i]
	p.objs[i] = p.objs[n-1]
	p.objs = p.objs[:n-1]
	return o, true
}

// Snapshot tra ban sao da tron (cho phase cold va don dep).
func (p *Pool) Snapshot(r *mrand.Rand) []Object {
	p.mu.RLock()
	out := append([]Object(nil), p.objs...)
	p.mu.RUnlock()
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
