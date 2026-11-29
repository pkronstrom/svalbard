package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "svalbard-rates-")
	if err != nil {
		panic(err)
	}
	ratesPath = func() string { return filepath.Join(dir, "index-rates.json") }
	inventoryPath = func() string { return filepath.Join(dir, "video-inventory.json") }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestRatesStartFromDefaultsAndKeepMeasurements(t *testing.T) {
	if _, measured := LoadRates().PassageRate("rates-test-model"); measured {
		t.Fatal("an unmeasured model reads as measured")
	}
	recordPassageRate("rates-test-model", 100, time.Second)
	if _, measured := LoadRates().PassageRate("rates-test-model"); measured {
		t.Fatal("a run too small to say anything was kept")
	}
	recordPassageRate("rates-test-model", 1200, 40*time.Second)
	if rate, measured := LoadRates().PassageRate("rates-test-model"); !measured || rate != 30 {
		t.Fatalf("measured rate = %v, %v", rate, measured)
	}
	recordSpeechRate(10*time.Minute, 20*time.Second)
	if perMinute, perVideo, measured := LoadRates().SpeechRate(); !measured || perMinute != 2 || perVideo != 10 {
		t.Fatalf("speech rate = %v, %v, %v", perMinute, perVideo, measured)
	}
}
