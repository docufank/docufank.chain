package anomalydetect

import (
	"errors"
	"math"
	"sync"
)

var (
	ErrInvalidConfig = errors.New("anomalydetect: invalid config")
)

// Config configures a Detector.
type Config struct {
	// Alpha is the EWMA smoothing factor in (0, 1).
	// Larger = more weight on recent values. Default 0.3.
	Alpha float64
	// ZThreshold is the z-score above which a value is flagged.
	// Default 3.0.
	ZThreshold float64
	// MinSamples is the number of samples before flagging starts.
	// Default 10.
	MinSamples int
}

// Detector is an EWMA + z-score anomaly detector.
type Detector struct {
	mu          sync.Mutex
	alpha       float64
	zThreshold  float64
	minSamples  int
	ewma        float64
	ewmaVar     float64
	count       int
	initialized bool
}

// New creates a Detector.
func New(cfg Config) (*Detector, error) {
	if cfg.Alpha <= 0 || cfg.Alpha >= 1 {
		cfg.Alpha = 0.3
	}
	if cfg.ZThreshold <= 0 {
		cfg.ZThreshold = 3.0
	}
	if cfg.MinSamples <= 0 {
		cfg.MinSamples = 10
	}
	return &Detector{
		alpha:      cfg.Alpha,
		zThreshold: cfg.ZThreshold,
		minSamples: cfg.MinSamples,
	}, nil
}

// Result is the outcome of observing a value.
type Result struct {
	Value   float64
	EWMA    float64
	StdDev  float64
	ZScore  float64
	Anomaly bool
	Samples int
}

// Observe feeds a new value and returns the result.
func (d *Detector) Observe(value float64) Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.initialized {
		d.ewma = value
		d.ewmaVar = 0
		d.count = 1
		d.initialized = true
		return Result{Value: value, EWMA: value, StdDev: 0, ZScore: 0, Anomaly: false, Samples: 1}
	}
	prevStd := math.Sqrt(d.ewmaVar)
	z := 0.0
	if prevStd > 0 {
		z = math.Abs(value-d.ewma) / prevStd
	} else if value != d.ewma {
		z = math.Inf(1)
	}
	anomaly := d.count >= d.minSamples && z >= d.zThreshold
	diff := value - d.ewma
	d.ewma += d.alpha * diff
	d.ewmaVar = (1 - d.alpha) * (d.ewmaVar + d.alpha*diff*diff)
	d.count++
	return Result{
		Value:   value,
		EWMA:    d.ewma,
		StdDev:  math.Sqrt(d.ewmaVar),
		ZScore:  z,
		Anomaly: anomaly,
		Samples: d.count,
	}
}

// Stats returns the current EWMA, standard deviation, and sample count.
func (d *Detector) Stats() (ewma, stddev float64, count int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ewma, math.Sqrt(d.ewmaVar), d.count
}
