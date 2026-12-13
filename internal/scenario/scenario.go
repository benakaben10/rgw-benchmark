// Package scenario doc kich ban benchmark tu YAML. Credential chi lay tu bien moi truong.
package scenario

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

type Scenario struct {
	Name     string   `yaml:"name"`
	Targets  []Target `yaml:"targets"`
	Workload Workload `yaml:"workload"`
	Preload  Preload  `yaml:"preload"`
	Phases   []Phase  `yaml:"phases"`
	Safety   Safety   `yaml:"safety"`
}

type Target struct {
	Name         string `yaml:"name"`
	Endpoint     string `yaml:"endpoint"`
	Bucket       string `yaml:"bucket"`
	Region       string `yaml:"region"`
	AccessKeyEnv string `yaml:"access_key_env"`
	SecretKeyEnv string `yaml:"secret_key_env"`
	PathStyle    *bool  `yaml:"path_style"`
	InsecureTLS  bool   `yaml:"insecure_tls"`
	// when_required (mac dinh): PUT thuong. when_supported: SDK gui aws-chunked kem checksum (qua HTTPS).
	Checksum     string `yaml:"checksum"`
	CreateBucket bool   `yaml:"create_bucket"`
	Cleanup      bool   `yaml:"cleanup"` // xoa object da ghi khi xong (target phai cho phep DELETE)
	AccessKey    string `yaml:"-"`
	SecretKey    string `yaml:"-"`
}

type Workload struct {
	// Placeholder: {camera} (so camera, 5 chu so), {ts} (yyyymmddhhmmss UTC), {rand} (12 hex), {seq} (so thu tu).
	KeyPattern string   `yaml:"key_pattern"`
	Cameras    int      `yaml:"cameras"`
	Size       SizeSpec `yaml:"size"`
	Verify     bool     `yaml:"verify"` // GET so sanh tung byte voi noi dung da PUT
}

type SizeSpec struct {
	Fixed int          `yaml:"fixed"`
	Min   int          `yaml:"min"`
	Max   int          `yaml:"max"`
	Dist  []WeightSize `yaml:"dist"`
}

type WeightSize struct {
	Size   int `yaml:"size"`
	Weight int `yaml:"weight"`
}

type Preload struct {
	Objects     int `yaml:"objects"`
	Concurrency int `yaml:"concurrency"`
	Rate        int `yaml:"rate"`
}

type Phase struct {
	Name        string         `yaml:"name"`
	Mode        string         `yaml:"mode"` // mix (mac dinh) | cold: doc moi object preload dung mot lan
	Duration    time.Duration  `yaml:"duration"`
	Warmup      time.Duration  `yaml:"warmup"` // khong tinh vao ket qua
	Concurrency int            `yaml:"concurrency"`
	Rate        int            `yaml:"rate"` // op/s toi da cho ca phase; 0 = khong gioi han (vong kin)
	Mix         map[string]int `yaml:"mix"`  // put, get, head, delete -> trong so
	MaxOps      int64          `yaml:"max_ops"`
}

type Safety struct {
	MaxErrorRate    float64       `yaml:"max_error_rate"` // dung phase khi ti le loi vuot muc (sau min_ops)
	MinOps          int64         `yaml:"min_ops"`
	ReportInterval  time.Duration `yaml:"report_interval"`
	MaxConcurrency  int           `yaml:"max_concurrency"` // chan tren cho moi phase (tranh dat nham lam treo cum)
	MaxPhaseSeconds int           `yaml:"max_phase_seconds"`
	RequestTimeout  time.Duration `yaml:"request_timeout"`
}

var ops = map[string]bool{"put": true, "get": true, "head": true, "delete": true}
var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func Load(path string) (*Scenario, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Scenario
	dec := yaml.NewDecoder(bytesReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("scenario: %w", err)
	}
	s.defaults()
	return &s, s.validate()
}

func (s *Scenario) defaults() {
	if s.Name == "" {
		s.Name = "bench"
	}
	if s.Workload.KeyPattern == "" {
		s.Workload.KeyPattern = "cam-{camera}/{ts}/{rand}.ts"
	}
	if s.Workload.Cameras == 0 {
		s.Workload.Cameras = 1000
	}
	if s.Preload.Concurrency == 0 {
		s.Preload.Concurrency = 16
	}
	if s.Safety.MaxErrorRate == 0 {
		s.Safety.MaxErrorRate = 0.05
	}
	if s.Safety.MinOps == 0 {
		s.Safety.MinOps = 200
	}
	if s.Safety.ReportInterval == 0 {
		s.Safety.ReportInterval = 10 * time.Second
	}
	if s.Safety.MaxConcurrency == 0 {
		s.Safety.MaxConcurrency = 256
	}
	if s.Safety.MaxPhaseSeconds == 0 {
		s.Safety.MaxPhaseSeconds = 1800
	}
	if s.Safety.RequestTimeout == 0 {
		s.Safety.RequestTimeout = 2 * time.Minute
	}
	for i := range s.Targets {
		t := &s.Targets[i]
		if t.Region == "" {
			t.Region = "default"
		}
		if t.PathStyle == nil {
			v := true
			t.PathStyle = &v
		}
		if t.Checksum == "" {
			t.Checksum = "when_required"
		}
		t.AccessKey, t.SecretKey = os.Getenv(t.AccessKeyEnv), os.Getenv(t.SecretKeyEnv)
	}
	for i := range s.Phases {
		p := &s.Phases[i]
		if p.Mode == "" {
			p.Mode = "mix"
		}
		if p.Concurrency == 0 {
			p.Concurrency = 16
		}
		if p.Name == "" {
			p.Name = fmt.Sprintf("phase%d", i+1)
		}
	}
}

func (s *Scenario) validate() error {
	if len(s.Targets) == 0 {
		return errors.New("scenario: can it nhat mot target")
	}
	seen := map[string]bool{}
	for _, t := range s.Targets {
		if !nameRe.MatchString(t.Name) || seen[t.Name] {
			return fmt.Errorf("scenario: ten target %q khong hop le hoac bi trung", t.Name)
		}
		seen[t.Name] = true
		if t.Endpoint == "" || t.Bucket == "" {
			return fmt.Errorf("target %s: can endpoint va bucket", t.Name)
		}
		if t.AccessKey == "" || t.SecretKey == "" {
			return fmt.Errorf("target %s: bien %s / %s chua dat", t.Name, t.AccessKeyEnv, t.SecretKeyEnv)
		}
		if t.Checksum != "when_required" && t.Checksum != "when_supported" {
			return fmt.Errorf("target %s: checksum phai la when_required hoac when_supported", t.Name)
		}
	}
	sz := s.Workload.Size
	switch {
	case sz.Fixed > 0:
	case sz.Min > 0 && sz.Max >= sz.Min:
	case len(sz.Dist) > 0:
		for _, d := range sz.Dist {
			if d.Size <= 0 || d.Weight <= 0 {
				return errors.New("workload.size.dist: size va weight phai > 0")
			}
		}
	default:
		return errors.New("workload.size: dat fixed, min/max hoac dist")
	}
	if len(s.Phases) == 0 {
		return errors.New("scenario: can it nhat mot phase")
	}
	for _, p := range s.Phases {
		if p.Concurrency > s.Safety.MaxConcurrency {
			return fmt.Errorf("phase %s: concurrency %d vuot safety.max_concurrency %d", p.Name, p.Concurrency, s.Safety.MaxConcurrency)
		}
		switch p.Mode {
		case "cold":
			if s.Preload.Objects == 0 {
				return fmt.Errorf("phase %s: mode cold can preload.objects > 0", p.Name)
			}
		case "mix":
			if p.Duration <= 0 && p.MaxOps <= 0 {
				return fmt.Errorf("phase %s: can duration hoac max_ops", p.Name)
			}
			if p.Duration > time.Duration(s.Safety.MaxPhaseSeconds)*time.Second {
				return fmt.Errorf("phase %s: duration vuot safety.max_phase_seconds", p.Name)
			}
			total := 0
			for op, w := range p.Mix {
				if !ops[op] || w < 0 {
					return fmt.Errorf("phase %s: mix co op khong hop le %q", p.Name, op)
				}
				total += w
			}
			if total == 0 {
				return fmt.Errorf("phase %s: mix trong", p.Name)
			}
		default:
			return fmt.Errorf("phase %s: mode %q khong hop le", p.Name, p.Mode)
		}
	}
	return nil
}
