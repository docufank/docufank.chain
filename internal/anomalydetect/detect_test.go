package anomalydetect

import "testing"

func TestNormalValuesNotAnomaly(t *testing.T) {
	d, _ := New(Config{Alpha: 0.3, ZThreshold: 3.0, MinSamples: 5})
	for i := 0; i < 20; i++ {
		r := d.Observe(100.0)
		if r.Anomaly {
			t.Fatalf("constant 100 flagged as anomaly at %d", i)
		}
	}
}

func TestSpikeFlaggedAsAnomaly(t *testing.T) {
	d, _ := New(Config{Alpha: 0.3, ZThreshold: 3.0, MinSamples: 5})
	for i := 0; i < 20; i++ {
		d.Observe(100.0)
	}
	r := d.Observe(10000.0)
	if !r.Anomaly {
		t.Fatalf("expected anomaly for spike, got %+v", r)
	}
	if r.ZScore < 3.0 {
		t.Fatalf("zscore too low: %v", r.ZScore)
	}
}

func TestMinSamplesRespected(t *testing.T) {
	d, _ := New(Config{Alpha: 0.3, ZThreshold: 1.0, MinSamples: 10})
	for i := 0; i < 3; i++ {
		r := d.Observe(100.0)
		if r.Anomaly {
			t.Fatalf("anomaly flagged before minSamples at %d", i)
		}
	}
}
