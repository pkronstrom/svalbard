package configurator

import (
	"slices"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host-cli/internal/commands"
)

func TestReadyWhenNothingPending(t *testing.T) {
	r := readyReport(commands.PlanDetail{}, nil, "keyword", commands.IndexState{Keyword: true, Sources: 3, Articles: 900})
	if !r.Ready || len(r.Checks) != 3 {
		t.Fatalf("report %+v", r)
	}
	for _, c := range r.Checks {
		if !c.OK {
			t.Errorf("check %q failed", c.Name)
		}
	}
}

func TestNotReadyListsWhatRemains(t *testing.T) {
	plan := commands.PlanDetail{Download: []commands.PlanItem{{ID: "zim-wikem"}}, Remove: []commands.PlanItem{{ID: "old"}}}
	r := readyReport(plan, []string{"kiwix-serve"}, "keyword", commands.IndexState{})
	if r.Ready {
		t.Fatal("ready with work left")
	}
	var failed []string
	for _, c := range r.Checks {
		if !c.OK {
			failed = append(failed, c.Name+": "+c.Detail)
		}
	}
	if len(failed) != 3 || !strings.Contains(failed[0], "zim-wikem") || !strings.Contains(failed[1], "kiwix-serve") {
		t.Fatalf("failed checks %v", failed)
	}
}

func TestIndexCheckSkippedForNone(t *testing.T) {
	r := readyReport(commands.PlanDetail{}, nil, "none", commands.IndexState{})
	if !r.Ready || len(r.Checks) != 2 {
		t.Fatalf("report %+v", r)
	}
}

func TestEjectRefusesPathsOutsideVolumes(t *testing.T) {
	var ran [][]string
	withEjectSeams(t, "darwin", &ran)
	res := ejectVault("/Users/me/svalbard")
	if res.Ejected || len(ran) != 0 || res.Message == "" {
		t.Fatalf("result %+v ran %v", res, ran)
	}
}

func TestEjectRunsDiskutilForVolumes(t *testing.T) {
	var ran [][]string
	withEjectSeams(t, "darwin", &ran)
	res := ejectVault("/Volumes/KINGSTON/svalbard")
	if !res.Ejected || len(ran) != 1 || !slices.Equal(ran[0], []string{"diskutil", "eject", "/Volumes/KINGSTON"}) {
		t.Fatalf("result %+v ran %v", res, ran)
	}
}

func TestEjectElsewhereExplains(t *testing.T) {
	var ran [][]string
	withEjectSeams(t, "linux", &ran)
	res := ejectVault("/media/me/STICK/svalbard")
	if res.Ejected || len(ran) != 0 || !strings.Contains(strings.ToLower(res.Message), "eject") {
		t.Fatalf("result %+v ran %v", res, ran)
	}
}

func withEjectSeams(t *testing.T, os string, ran *[][]string) {
	oldOS, oldRun, oldSync := goos, runEject, flushDisks
	goos = os
	runEject = func(args ...string) ([]byte, error) {
		*ran = append(*ran, args)
		return nil, nil
	}
	flushDisks = func() {}
	t.Cleanup(func() { goos, runEject, flushDisks = oldOS, oldRun, oldSync })
}

func TestReadyWhenTheVaultHasNothingToSearch(t *testing.T) {
	r := readyReport(commands.PlanDetail{}, nil, "keyword", commands.IndexState{NothingToIndex: true})
	if !r.Ready {
		t.Fatalf("a vault of tools only has no index to build: %+v", r)
	}
}
