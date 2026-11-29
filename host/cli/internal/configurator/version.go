package configurator

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// releasesURL is where the newest release is asked for.
var releasesURL = "https://api.github.com/repos/pkronstrom/svalbard/releases/latest"

// releaseInfo is the newest published release, and whether it is newer than
// this binary.
type releaseInfo struct {
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
	Newer   bool   `json:"newer,omitempty"`
}

// latestRelease asks GitHub at most once an hour, in the background, so the
// page never waits on the network; offline it stays empty.
// SVALBARD_NO_UPDATE_CHECK turns the check off.
type latestRelease struct {
	mu       sync.Mutex
	info     releaseInfo
	asked    time.Time
	checking bool
}

func (l *latestRelease) get(current string) releaseInfo {
	if os.Getenv("SVALBARD_NO_UPDATE_CHECK") != "" {
		return releaseInfo{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.checking && time.Since(l.asked) > time.Hour {
		l.checking = true
		go l.check()
	}
	info := l.info
	info.Newer = info.Version != "" && newer(info.Version, current)
	return info
}

func (l *latestRelease) check() {
	var info releaseInfo
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err == nil {
		req.Header.Set("Accept", "application/vnd.github+json")
		if res, err := http.DefaultClient.Do(req); err == nil {
			var body struct {
				Tag string `json:"tag_name"`
				URL string `json:"html_url"`
			}
			if res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&body) == nil {
				info = releaseInfo{Version: strings.TrimPrefix(body.Tag, "v"), URL: body.URL}
			}
			res.Body.Close()
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.checking = false
	l.asked = time.Now()
	if info.Version != "" {
		l.info = info
	}
}

// newer reports whether release a is later than b, both as X.Y.Z; a
// development build ("dev") is never behind.
func newer(a, b string) bool {
	pa, okA := releaseNumbers(a)
	pb, okB := releaseNumbers(b)
	if !okA || !okB {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func releaseNumbers(v string) ([3]int, bool) {
	var n [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil {
			return n, false
		}
		n[i] = x
	}
	return n, true
}
