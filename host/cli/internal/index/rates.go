package index

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Rates are how fast this computer embedded and transcribed, measured on
// real runs and kept on the host, so an estimate before a run is this
// computer's and not a guess. Keys are the platform and the model.
type Rates struct {
	PassagesPerSecond map[string]float64 `json:"passages_per_second,omitempty"`
	// SpeechSecondsPerMinute is the time one minute of audio takes.
	SpeechSecondsPerMinute map[string]float64 `json:"speech_seconds_per_minute,omitempty"`
	// MinutesPerVideo is the average length of the videos transcribed.
	MinutesPerVideo float64 `json:"minutes_per_video,omitempty"`
}

// Defaults until a run measures this computer: embeddinggemma-2 Q8 embedded
// about 35 passages a second on an Apple silicon Mac (2026-11-29); Parakeet
// took 1.4–3.9 s per audio minute there (video transcript design). Other
// computers are assumed slower.
const (
	defaultPassagesPerSecondARM = 30
	defaultPassagesPerSecond    = 10
	defaultSpeechSeconds        = 4
	defaultMinutesPerVideo      = 10
	speechModelKey              = "parakeet-tdt-v3-int8"
)

var ratesMu sync.Mutex

// ratesPath is where the rates are kept; tests replace it.
var ratesPath = func() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "svalbard", "index-rates.json")
}

func rateKey(model string) string { return runtime.GOOS + "-" + runtime.GOARCH + "/" + model }

// LoadRates reads the measured rates; a missing or unreadable file is none.
func LoadRates() Rates {
	ratesMu.Lock()
	defer ratesMu.Unlock()
	return loadRatesLocked()
}

func loadRatesLocked() Rates {
	var r Rates
	if path := ratesPath(); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &r)
		}
	}
	return r
}

// PassageRate returns passages per second for a model on this computer and
// whether it was measured here.
func (r Rates) PassageRate(model string) (float64, bool) {
	if v := r.PassagesPerSecond[rateKey(model)]; v > 0 {
		return v, true
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		return defaultPassagesPerSecondARM, false
	}
	return defaultPassagesPerSecond, false
}

// SpeechRate returns seconds per audio minute, minutes per video, and
// whether they were measured here.
func (r Rates) SpeechRate() (secondsPerMinute, minutesPerVideo float64, measured bool) {
	secondsPerMinute, measured = r.SpeechSecondsPerMinute[rateKey(speechModelKey)], true
	if secondsPerMinute <= 0 {
		secondsPerMinute, measured = defaultSpeechSeconds, false
	}
	minutesPerVideo = r.MinutesPerVideo
	if minutesPerVideo <= 0 {
		minutesPerVideo = defaultMinutesPerVideo
	}
	return secondsPerMinute, minutesPerVideo, measured
}

// updateRates changes the stored rates. A rate that cannot be stored is
// lost, and the next estimate uses the previous one.
func updateRates(change func(*Rates)) {
	ratesMu.Lock()
	defer ratesMu.Unlock()
	path := ratesPath()
	if path == "" {
		return
	}
	r := loadRatesLocked()
	change(&r)
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// recordPassageRate keeps a run's embedding speed when it embedded enough to
// say something.
func recordPassageRate(model string, passages int, spent time.Duration) {
	if passages < 200 || spent <= 0 {
		return
	}
	updateRates(func(r *Rates) {
		if r.PassagesPerSecond == nil {
			r.PassagesPerSecond = map[string]float64{}
		}
		r.PassagesPerSecond[rateKey(model)] = float64(passages) / spent.Seconds()
	})
}

// recordSpeechRate keeps one transcription's speed and length, averaged
// with what was measured before.
func recordSpeechRate(audio, spent time.Duration) {
	if audio < time.Minute || spent <= 0 {
		return
	}
	minutes := audio.Minutes()
	updateRates(func(r *Rates) {
		if r.SpeechSecondsPerMinute == nil {
			r.SpeechSecondsPerMinute = map[string]float64{}
		}
		key := rateKey(speechModelKey)
		rate := spent.Seconds() / minutes
		if old := r.SpeechSecondsPerMinute[key]; old > 0 {
			rate = (old*3 + rate) / 4
		}
		r.SpeechSecondsPerMinute[key] = rate
		if r.MinutesPerVideo > 0 {
			minutes = (r.MinutesPerVideo*3 + minutes) / 4
		}
		r.MinutesPerVideo = minutes
	})
}

// timedServer counts what an embedding server embeds and how long the
// batches take, leaving out server start and the dimension probe.
type timedServer struct {
	embeddingServer
	passages int
	spent    time.Duration
}

func (s *timedServer) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	start := time.Now()
	vectors, err := s.embeddingServer.EmbedBatch(ctx, texts)
	if err == nil {
		s.passages += len(texts)
		s.spent += time.Since(start)
	}
	return vectors, err
}

// About says how long work takes, roughly, and marks a guess as one.
func About(seconds float64, measured bool) string {
	var s string
	switch {
	case seconds < 60:
		s = "under a minute"
	case seconds < 3600:
		s = fmt.Sprintf("about %d min", int(seconds/60+0.5))
	default:
		h := int(seconds / 3600)
		s = fmt.Sprintf("about %d h %d min", h, int((seconds-float64(h)*3600)/60+0.5))
	}
	if !measured && seconds >= 60 {
		s += " (estimate)"
	}
	return s
}
