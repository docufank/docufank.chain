package p2p_utxo

import (
	"math"
	"time"
)

const (
	anomalyWindowDuration = 5 * time.Second
	anomalyMinMessages     = 40
	anomalyMinBytes        = 256 << 10
	anomalyEWMAAlpha       = 0.2
	anomalyMinRateFactor   = 4.0
	anomalyMinRateDelta    = 20.0
	anomalyStrikeLimit     = 2
)

// trafficAnomaly is bounded per-IP telemetry used by the adaptive detector.
// It contains counters only; no payloads, wallet data, or peer fingerprints.
type trafficAnomaly struct {
	windowStart time.Time
	messages    uint64
	bytes       uint64
	ewmaMsgRate float64
	ewmaByteRate float64
	highWindows uint8
	initialized bool
	lastScore   float64
}

// AnomalyObservation is a privacy-preserving, advisory result. Score is in
// [0,1]. Enforced transport limits remain authoritative; this signal never
// changes consensus, transaction validity, or wallet state.
type AnomalyObservation struct {
	Score       float64
	Suspicious  bool
	Reason      string
}

// observeTraffic updates a bounded five-second traffic window. A peer is
// suspicious only after repeated high-rate windows, reducing sensitivity to
// short legitimate bursts. It is intentionally a statistical baseline, not
// represented as a trained deep-learning model.
func (g *peerGuard) observeTraffic(ip string, messageBytes int) AnomalyObservation {
	if ip == "" || messageBytes < 0 {
		return AnomalyObservation{Reason: "invalid_telemetry"}
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now()
	state := g.entry(ip)
	if state == nil {
		return AnomalyObservation{Reason: "telemetry_capacity"}
	}
	if state.anomaly.windowStart.IsZero() {
		state.anomaly.windowStart = now
	}
	state.anomaly.messages++
	state.anomaly.bytes += uint64(messageBytes)

	elapsed := now.Sub(state.anomaly.windowStart)
	if elapsed < anomalyWindowDuration {
		return AnomalyObservation{Score: state.anomaly.lastScore}
	}

	seconds := elapsed.Seconds()
	if seconds <= 0 {
		seconds = anomalyWindowDuration.Seconds()
	}
	msgRate := float64(state.anomaly.messages) / seconds
	byteRate := float64(state.anomaly.bytes) / seconds

	a := &state.anomaly
	suspicious := false
	reason := "baseline"
	score := 0.0
	if a.initialized {
		msgThreshold := math.Max(anomalyMinRateDelta, a.ewmaMsgRate*anomalyMinRateFactor+anomalyMinRateDelta)
		byteThreshold := math.Max(float64(anomalyMinBytes)/anomalyWindowDuration.Seconds(), a.ewmaByteRate*anomalyMinRateFactor+float64(anomalyMinBytes)/anomalyWindowDuration.Seconds())
		msgExcess := msgRate / msgThreshold
		byteExcess := byteRate / byteThreshold
		if msgRate >= anomalyMinMessages/anomalyWindowDuration.Seconds() && msgExcess > 1 {
			score = math.Min(1, (msgExcess-1)/3)
			reason = "message_rate_spike"
		}
		if byteRate >= float64(anomalyMinBytes)/anomalyWindowDuration.Seconds() && byteExcess > 1 {
			byteScore := math.Min(1, (byteExcess-1)/3)
			if byteScore > score {
				score = byteScore
				reason = "byte_rate_spike"
			}
		}
		if score >= 0.5 {
			if a.highWindows < math.MaxUint8 {
				a.highWindows++
			}
		} else if a.highWindows > 0 {
			a.highWindows--
		}
		suspicious = a.highWindows >= anomalyStrikeLimit
	} else {
		a.initialized = true
	}

	// Update the baseline only with non-anomalous windows. This limits simple
	// baseline poisoning by sustained bursts; the hard token bucket remains
	// the primary rate limiter regardless of this advisory signal.
	if score < 0.5 {
		if a.ewmaMsgRate == 0 {
			a.ewmaMsgRate = msgRate
			a.ewmaByteRate = byteRate
		} else {
			a.ewmaMsgRate = anomalyEWMAAlpha*msgRate + (1-anomalyEWMAAlpha)*a.ewmaMsgRate
			a.ewmaByteRate = anomalyEWMAAlpha*byteRate + (1-anomalyEWMAAlpha)*a.ewmaByteRate
		}
	}
	a.lastScore = score
	a.windowStart = now
	a.messages = 0
	a.bytes = 0

	return AnomalyObservation{Score: score, Suspicious: suspicious, Reason: reason}
}
