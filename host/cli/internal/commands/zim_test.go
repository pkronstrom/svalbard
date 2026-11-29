package commands

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
)

func TestDefaultZimName(t *testing.T) {
	cases := []struct {
		url     string
		want    string
		wantErr bool
	}{
		{url: "https://opensourcelowtech.org/", want: "opensourcelowtech"},
		{url: "https://www.example.com/path", want: "example"},
		{url: "http://docs.example.com", want: "docs"},
		{url: "not a url", wantErr: true},
		{url: "", wantErr: true},
	}
	for _, c := range cases {
		got, err := DefaultZimName(c.url)
		if c.wantErr {
			if err == nil {
				t.Errorf("DefaultZimName(%q): expected error, got %q", c.url, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("DefaultZimName(%q): %v", c.url, err)
			continue
		}
		if got != c.want {
			t.Errorf("DefaultZimName(%q) = %q, want %q", c.url, got, c.want)
		}
	}
}

func TestZimRecipeShape(t *testing.T) {
	item := zimRecipe("lowtech", "https://opensourcelowtech.org/")

	if item.ID != "lowtech" || item.Type != "zim" || item.Strategy != "build" {
		t.Fatalf("unexpected item identity: %+v", item)
	}
	if item.Build == nil || len(item.Build.Steps) != 2 {
		t.Fatalf("expected 2 build steps, got %+v", item.Build)
	}
	exec := item.Build.Steps[0]
	// No image of its own: the pipeline picks the browser tools image for
	// zimit and refuses any other.
	if exec.Exec != "zimit" || exec.DockerImage != "" {
		t.Errorf("unexpected exec step: %+v", exec)
	}
	joined := strings.Join(exec.Args, " ")
	for _, want := range []string{"{source_url}", "--zim-file", "lowtech.zim", "{vault}/zim"} {
		if !strings.Contains(joined, want) {
			t.Errorf("exec args missing %q: %s", want, joined)
		}
	}
	verify := item.Build.Steps[1]
	if verify.Verify != "{output}" || verify.MinSize < 1 {
		t.Errorf("unexpected verify step: %+v", verify)
	}
	if item.Build.Output != "lowtech.zim" {
		t.Errorf("Output = %q, want lowtech.zim", item.Build.Output)
	}
}

// A crawl named like a catalog recipe, or like another installed item,
// would take over that item's id and orphan its files.
func TestBuildZimRefusesAnIDInUse(t *testing.T) {
	for name, tc := range map[string]struct {
		opts      ZimOptions
		installed manifest.RealizedEntry
	}{
		"catalog recipe": {opts: ZimOptions{Name: "wikem"}},
		"installed item": {opts: ZimOptions{Name: "mine"}, installed: manifest.RealizedEntry{ID: "mine", Type: "pdf", RelativePath: "books/mine.pdf"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			m := manifest.New("vault")
			if tc.installed.ID != "" {
				m.Realized.Entries = append(m.Realized.Entries, tc.installed)
			}
			if err := manifest.Save(filepath.Join(root, "manifest.yaml"), m); err != nil {
				t.Fatal(err)
			}
			_, err := BuildZim(context.Background(), root, "https://wikem.org/", tc.opts, nil)
			if err == nil || !strings.Contains(err.Error(), "--name") {
				t.Fatalf("BuildZim = %v, want a refusal that suggests --name", err)
			}
		})
	}
}

// Crawling the same site again replaces the earlier crawl.
func TestZimNameMayRepeatAnEarlierCrawl(t *testing.T) {
	m := manifest.New("vault")
	m.Realized.Entries = append(m.Realized.Entries, manifest.RealizedEntry{ID: "mysite", Type: "zim", RelativePath: "zim/mysite.zim"})
	if err := zimNameFree(m, nil, "mysite"); err != nil {
		t.Fatalf("zimNameFree = %v, want an earlier crawl to be replaceable", err)
	}
}
