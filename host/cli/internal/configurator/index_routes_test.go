package configurator

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

func (c *testClient) setIndex(d DraftView, settings string) DraftView {
	c.t.Helper()
	var out DraftView
	if code := c.do("POST", "/api/drafts/"+d.ID+"/index", fmt.Sprintf(`{"rev":%d,"index":%s}`, d.Rev, settings), &out); code != 200 {
		c.t.Fatalf("index change: %d", code)
	}
	return out
}

func TestMeaningSearchIsAStagedChangeThatBringsItsModel(t *testing.T) {
	f := vaultWith("zim-wikem", "kiwix-serve")
	f.installed["/v"] = []string{"zim-wikem", "kiwix-serve"}
	deps := testDeps(f)
	deps.Lock = func(ctx context.Context, _ string) (context.Context, func(), error) { return ctx, func() {}, nil }
	c := newTestServer(t, deps)
	d := c.open("/v")
	if d.Changes != 0 || d.Index.Meaning {
		t.Fatalf("a fresh draft: %d changes, %+v", d.Changes, d.Index)
	}

	d = c.setIndex(d, `{"meaning":true}`)
	if !d.IndexStaged || !d.Index.Meaning || !slices.Contains(d.Items, commands.DefaultEmbeddingModel) {
		t.Fatalf("ticking meaning search: staged %v, %+v, items %v", d.IndexStaged, d.Index, d.Items)
	}
	if d.Changes != 2 || !d.Unsaved {
		t.Fatalf("ticking meaning search counts %d changes, unsaved %v; want the setting and the model", d.Changes, d.Unsaved)
	}

	d = c.setIndex(d, `{"meaning":false}`)
	if d.IndexStaged || slices.Contains(d.Items, commands.DefaultEmbeddingModel) || d.Changes != 0 {
		t.Fatalf("unticking: staged %v, items %v, %d changes", d.IndexStaged, d.Items, d.Changes)
	}

	d = c.setIndex(d, `{"meaning":true,"exclude":["zim-wikem"]}`)
	var saved DraftView
	if code := c.do("POST", "/api/drafts/"+d.ID+"/save", fmt.Sprintf(`{"rev":%d}`, d.Rev), &saved); code != 200 {
		t.Fatalf("save: %d", code)
	}
	m, _ := f.load("/v")
	got := m.Desired.Options.IndexSettings()
	if !got.Meaning || !slices.Equal(got.Exclude, []string{"zim-wikem"}) || !slices.Contains(m.Desired.Items, commands.DefaultEmbeddingModel) {
		t.Fatalf("saved %+v with items %v", got, m.Desired.Items)
	}
	if saved.IndexStaged || saved.Changes != 1 {
		t.Fatalf("after save: staged %v, %d changes (the model still downloads)", saved.IndexStaged, saved.Changes)
	}
}

func TestIndexPlanUsesTheStagedSettings(t *testing.T) {
	f := vaultWith("zim-wikem", "kiwix-serve")
	deps := testDeps(f)
	var asked manifest.IndexSettings
	var adding []string
	deps.IndexPlan = func(_ context.Context, root string, s manifest.IndexSettings, add, _ []string) (commands.IndexPlan, error) {
		asked, adding = s, add
		return commands.IndexPlan{Settings: s}, nil
	}
	c := newTestServer(t, deps)
	d := c.setIndex(c.open("/v"), `{"speech":true}`)
	var plan commands.IndexPlan
	if code := c.do("GET", "/api/drafts/"+d.ID+"/index-plan", "", &plan); code != 200 {
		t.Fatalf("plan: %d", code)
	}
	if !asked.Speech || len(adding) != 2 {
		t.Fatalf("planned %+v adding %v", asked, adding)
	}
}
