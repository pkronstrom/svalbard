package configurator

import (
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pkronstrom/svalbard/host-cli/internal/commands"
)

// ReadyReport says whether a vault holds what it should. There is no
// integrity check yet, so it reports exactly the checks it made.
type ReadyReport struct {
	Ready  bool    `json:"ready"`
	Checks []Check `json:"checks"`
}

// Check is one condition of the ready report.
type Check struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
	OK     bool   `json:"ok"`
}

// readyReport checks a vault's fresh plan, the updates still staged for it
// and, unless its strategy is none, its search index.
func readyReport(plan commands.PlanDetail, staged []string, strategy string, index commands.IndexState) ReadyReport {
	var ids []string
	for _, item := range append(append([]commands.PlanItem{}, plan.Download...), plan.Remove...) {
		ids = append(ids, item.ID)
	}
	checks := []Check{
		{Name: "Everything you chose is on the drive", OK: len(ids) == 0, Detail: pending(ids)},
		{Name: "The updates you chose are installed", OK: len(staged) == 0, Detail: pending(staged)},
	}
	if strategy != "none" {
		c := Check{Name: "Keyword search is ready", OK: index.Keyword || index.NothingToIndex}
		if index.Keyword {
			c.Detail = fmt.Sprintf("%d sources, %d articles indexed", index.Sources, index.Articles)
		} else if index.NothingToIndex {
			c.Detail = "nothing on the vault to search yet"
		} else {
			c.Detail = "the search index is not built yet"
		}
		checks = append(checks, c)
	}
	report := ReadyReport{Ready: true, Checks: checks}
	for _, c := range checks {
		report.Ready = report.Ready && c.OK
	}
	return report
}

func pending(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return "still pending: " + strings.Join(ids, ", ")
}

// ready reports the ready check of the vault at ?root=.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	root := filepath.Clean(r.URL.Query().Get("root"))
	if s.deps.Load == nil || s.deps.Draft == nil {
		writeError(w, errUnsupported)
		return
	}
	m, err := s.deps.Load(root)
	if err != nil {
		writeError(w, err)
		return
	}
	plan := s.deps.Draft(root, m, m.Desired.Items, m.Desired.Options.HostPlatforms)
	var staged []string
	s.mu.Lock()
	if d, ok := s.drafts[vaultDraftID(root)]; ok {
		staged = sortedKeys(d.Updates)
	}
	s.mu.Unlock()
	var index commands.IndexState
	if s.deps.IndexState != nil {
		index, _ = s.deps.IndexState(root)
	}
	strategy := m.Desired.Options.IndexStrategy
	if strategy == "" {
		strategy = "keyword"
	}
	writeJSON(w, 200, readyReport(plan.Detail, staged, strategy, index))
}

// EjectResult says whether the drive was ejected, and what to do if not.
type EjectResult struct {
	Ejected bool   `json:"ejected"`
	Message string `json:"message"`
}

// Seams for tests.
var (
	goos       = runtime.GOOS
	flushDisks = func() { _ = exec.Command("sync").Run() }
	runEject   = func(args ...string) ([]byte, error) { return exec.Command(args[0], args[1:]...).CombinedOutput() }
)

// ejectVault flushes writes and, on macOS, ejects the volume under
// /Volumes that holds root.
func ejectVault(root string) EjectResult {
	flushDisks()
	rest, onVolume := strings.CutPrefix(filepath.Clean(root), "/Volumes/")
	if goos != "darwin" {
		return EjectResult{Message: "Writes are flushed. Eject the drive from your file manager before unplugging it."}
	}
	if !onVolume || rest == "" {
		return EjectResult{Message: "Writes are flushed. This vault is not on a removable volume, so there is nothing to eject."}
	}
	mount := "/Volumes/" + strings.SplitN(rest, "/", 2)[0]
	if out, err := runEject("diskutil", "eject", mount); err != nil {
		return EjectResult{Message: "The drive could not be ejected: " + strings.TrimSpace(string(out)) + ". Close anything using it, such as the atlas, and try again."}
	}
	return EjectResult{Ejected: true, Message: filepath.Base(mount) + " is ejected and safe to unplug."}
}

func (s *Server) eject(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root string }
	if !readJSON(w, r, &req) {
		return
	}
	if !s.openRoot(filepath.Clean(req.Root)) {
		writeError(w, errNoDraft)
		return
	}
	if s.jobs.Running(filepath.Clean(req.Root)) {
		writeError(w, ErrJobRunning)
		return
	}
	writeJSON(w, 200, ejectVault(req.Root))
}
