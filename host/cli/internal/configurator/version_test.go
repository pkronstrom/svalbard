package configurator

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/host/cli/internal/buildinfo"
)

// The page shows this computer's Svalbard and the newest release, asked of
// GitHub in the background so a page never waits on the network.
func TestStateNamesThisVersionAndTheNewestRelease(t *testing.T) {
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v0.13.0","html_url":"https://example.test/releases/v0.13.0"}`))
	}))
	defer github.Close()
	previousURL, previousVersion := releasesURL, buildinfo.Version
	releasesURL, buildinfo.Version = github.URL, "0.12.0"
	t.Cleanup(func() { releasesURL, buildinfo.Version = previousURL, previousVersion })
	t.Setenv("SVALBARD_NO_UPDATE_CHECK", "")

	c := newTestServer(t, testDeps(vaultWith()))
	var state struct {
		Version string
		Latest  releaseInfo
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		c.do("GET", "/api/state", "", &state)
		if state.Latest.Version != "" || time.Now().After(deadline) {
			break
		}
	}
	if state.Version != "0.12.0" || state.Latest.Version != "0.13.0" || !state.Latest.Newer || state.Latest.URL == "" {
		t.Fatalf("state = %+v", state)
	}
}

func TestUpdateCheckCanBeTurnedOff(t *testing.T) {
	asked := false
	github := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer github.Close()
	previous := releasesURL
	releasesURL = github.URL
	t.Cleanup(func() { releasesURL = previous })
	t.Setenv("SVALBARD_NO_UPDATE_CHECK", "1")
	c := newTestServer(t, testDeps(vaultWith()))
	c.do("GET", "/api/state", "", nil)
	time.Sleep(100 * time.Millisecond)
	if asked {
		t.Fatal("asked GitHub although SVALBARD_NO_UPDATE_CHECK is set")
	}
}

func TestNewerComparesReleaseNumbers(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{{"0.13.0", "0.12.0", true}, {"0.12.0", "0.12.0", false}, {"0.9.9", "0.12.0", false}, {"0.12.1", "0.12.0", true}, {"0.13.0", "dev", false}} {
		if got := newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("newer(%s, %s) = %v", tc.latest, tc.current, got)
		}
	}
}

// A vault page opened directly, with no welcome page before it, still gets
// this computer's version for the overview's Svalbard line.
func TestVaultCarriesThisComputersVersion(t *testing.T) {
	defer func(v string) { buildinfo.Version = v }(buildinfo.Version)
	buildinfo.Version = "0.13.0"
	c := newTestServer(t, testDeps(vaultWith("zim-wikem")))
	var vault struct{ Version string }
	if code := c.do("GET", "/api/vault?root=/v", "", &vault); code != 200 || vault.Version != "0.13.0" {
		t.Fatalf("vault = %d %+v, want version 0.13.0", code, vault)
	}
}
