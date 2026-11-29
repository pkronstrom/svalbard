package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
	"github.com/pkronstrom/svalbard/host/cli/internal/videotext"
)

// DefaultEmbeddingModel is the embedding recipe meaning search uses unless a
// person picks another.
const DefaultEmbeddingModel = index.DefaultEmbeddingModel

// IndexPlan says what the opt-in indexing of a vault would do: what each
// archive holds, what is left out, and how long the work takes on this
// computer. It reads the vault and writes nothing.
type IndexPlan struct {
	Settings manifest.IndexSettings `json:"settings"`
	Keyword  KeywordPlan            `json:"keyword"`
	Meaning  MeaningPlan            `json:"meaning"`
	Speech   SpeechPlan             `json:"speech"`
	Archives []IndexArchive         `json:"archives"`
	// Pending are items being added that are counted after they download.
	Pending []string `json:"pending,omitempty"`
}

// KeywordPlan is the keyword index as it stands.
type KeywordPlan struct {
	Off      bool  `json:"off"`
	Sources  int   `json:"sources"`
	Articles int64 `json:"articles"`
}

// MeaningPlan is the meaning-search stage.
type MeaningPlan struct {
	Model        string            `json:"model"`          // recipe ID
	ModelOnVault bool              `json:"model_on_vault"` // installed, not only chosen
	ModelGB      float64           `json:"model_gb"`
	Models       []EmbeddingChoice `json:"models"`
	State        string            `json:"state"`   // "", "building" or "complete"
	Rebuild      bool              `json:"rebuild"` // the chosen model differs from the built one
	Passages     int64             `json:"passages"`
	Embedded     int64             `json:"embedded"`
	Pending      int64             `json:"pending"`
	Seconds      float64           `json:"seconds"`
	Measured     bool              `json:"measured"` // the rate was measured on this computer
}

// EmbeddingChoice is an embedding model a person may pick.
type EmbeddingChoice struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	SizeGB      float64 `json:"size_gb"`
}

// SpeechPlan is the video-speech stage.
type SpeechPlan struct {
	Blocked     string  `json:"blocked,omitempty"` // why this computer cannot transcribe
	Videos      int     `json:"videos"`
	Transcribed int     `json:"transcribed"`
	Pending     int     `json:"pending"`
	Seconds     float64 `json:"seconds"`
	Measured    bool    `json:"measured"`
}

// IndexArchive is one item's sources: its own pages, the documents inside
// it and its videos, each with its own inclusion.
type IndexArchive struct {
	Item  string `json:"item"`
	Label string `json:"label"`
	// BuiltinKeyword says its pages are searched through the archive's own
	// index and cannot be embedded; its documents and videos still can.
	BuiltinKeyword bool          `json:"builtin_keyword"`
	Passages       int64         `json:"passages"`
	Pending        int64         `json:"pending"`
	Meaning        bool          `json:"meaning"` // any of its text is included
	Videos         int           `json:"videos"`
	Transcribed    int           `json:"transcribed"`
	Speech         bool          `json:"speech"` // any of its videos is included
	Seconds        float64       `json:"seconds"`
	Sources        []IndexSource `json:"sources"`
}

// IndexSource is one source a person can include or leave out.
type IndexSource struct {
	Selector    string `json:"selector"`
	Title       string `json:"title"`
	Video       bool   `json:"video,omitempty"`
	Articles    int64  `json:"articles"`
	Passages    int64  `json:"passages"`
	Pending     int64  `json:"pending"`
	Transcribed bool   `json:"transcribed,omitempty"`
	Meaning     bool   `json:"meaning"`
	Speech      bool   `json:"speech,omitempty"`
}

// speechCheck reports whether this computer can transcribe; tests replace it.
var speechCheck = func(ctx context.Context) error { _, err := videotext.Available(ctx); return err }

// PlanIndex works out the IndexPlan for a vault under settings, which may
// differ from the saved ones while a person is choosing. adding are the
// items a staged change downloads, and removing the ones it takes away,
// whose sources the plan leaves out.
func PlanIndex(ctx context.Context, root string, cat *catalog.Catalog, settings manifest.IndexSettings, adding, removing []string) (IndexPlan, error) {
	// A vault not created yet has nothing indexed: everything it will hold
	// is counted after download.
	m := manifest.New("")
	if root != "" {
		loaded, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
		switch {
		case err == nil:
			m = loaded
		case !errors.Is(err, fs.ErrNotExist):
			return IndexPlan{}, err
		default:
			root = ""
		}
	}
	p := IndexPlan{Settings: settings, Keyword: KeywordPlan{Off: m.Desired.Options.KeywordOff()}}
	owners := index.OwnersFrom(m.Realized.Entries)
	rates := index.LoadRates()

	// Meaning search's model: the chosen one, whether it is on the vault,
	// and whether it differs from the one the vectors were built with.
	p.Meaning.Model = settings.Model
	if p.Meaning.Model == "" {
		p.Meaning.Model = DefaultEmbeddingModel
	}
	modelFile := ""
	for _, e := range m.Realized.Entries {
		if e.ID == p.Meaning.Model {
			p.Meaning.ModelOnVault, modelFile = true, e.Filename
		}
	}
	if cat != nil {
		for _, it := range cat.AllRecipes() {
			if it.Type == "gguf-embed" {
				p.Meaning.Models = append(p.Meaning.Models, EmbeddingChoice{ID: it.ID, Description: it.Description, SizeGB: it.SizeGB})
				if it.ID == p.Meaning.Model {
					p.Meaning.ModelGB = it.SizeGB
				}
			}
		}
		sort.Slice(p.Meaning.Models, func(i, j int) bool { return p.Meaning.Models[i].ID < p.Meaning.Models[j].ID })
	}

	var coverage []searchdb.SourceCoverage
	dbPath := filepath.Join(root, "data", "search.db")
	if _, err := os.Stat(dbPath); root != "" && err == nil {
		db, err := searchdb.OpenReadOnly(dbPath)
		if err != nil {
			return IndexPlan{}, err
		}
		defer db.Close()
		if coverage, err = db.Coverage(ctx); err != nil {
			return IndexPlan{}, err
		}
		contract, state, err := db.LoadSemanticContract()
		if err != nil {
			return IndexPlan{}, err
		}
		p.Meaning.State = state
		if state != "" && contract.Model != "" {
			built := strings.TrimPrefix(contract.Model, "models/embed/")
			p.Meaning.Rebuild = modelFile != "" && built != modelFile || modelFile == "" && settings.Model != ""
		}
	}
	var videos map[string][]index.InventoryVideo
	if root != "" {
		var err error
		if videos, err = index.VideoInventory(ctx, root); err != nil {
			return IndexPlan{}, err
		}
	}

	archives := map[string]*IndexArchive{}
	archive := func(item string) *IndexArchive {
		a := archives[item]
		if a == nil {
			a = &IndexArchive{Item: item, Label: item}
			archives[item] = a
		}
		return a
	}
	transcribed := map[string]bool{}
	for _, c := range coverage {
		p.Keyword.Sources++
		p.Keyword.Articles += c.Articles
		item, inner := owners.Owner(c.Filename)
		a := archive(item)
		if _, rest, isZIM := index.ZIMOf(c.Filename); isZIM && rest == "" {
			if c.Title != "" {
				a.Label = c.Title
			}
			if c.Articles == 0 {
				a.BuiltinKeyword = true
				continue
			}
		}
		selector := c.Filename
		if _, _, isZIM := index.ZIMOf(c.Filename); isZIM {
			selector = item + "/" + inner
		}
		video, speech := index.VideoReader(c.ReaderVersion)
		if video {
			transcribed[c.Filename] = speech
		}
		if c.Articles == 0 && !video {
			continue
		}
		s := IndexSource{Selector: selector, Title: c.Title, Video: video, Articles: c.Articles, Passages: c.Passages, Pending: c.PendingPassages,
			Transcribed: transcribed[c.Filename], Meaning: settings.Meaning && !owners.Excluded(c.Filename, settings.Exclude)}
		if p.Meaning.Rebuild {
			s.Pending = s.Passages
		}
		if video {
			s.Speech = settings.Speech && !owners.Excluded(c.Filename, settings.SpeechExclude)
		}
		a.Sources = append(a.Sources, s)
	}
	for zim, list := range videos {
		for _, v := range list {
			if _, seen := transcribed[v.Source]; seen {
				continue
			}
			item, inner := owners.Owner(v.Source)
			a := archive(item)
			if a.Label == item {
				a.Label = strings.TrimSuffix(zim, ".zim")
			}
			a.Sources = append(a.Sources, IndexSource{Selector: item + "/" + inner, Title: v.Title, Video: true,
				Speech: settings.Speech && !owners.Excluded(v.Source, settings.SpeechExclude)})
		}
	}

	passageRate, measured := rates.PassageRate(strings.TrimSuffix(modelFile, filepath.Ext(modelFile)))
	p.Meaning.Measured = measured
	speechSeconds, minutesPerVideo, speechMeasured := rates.SpeechRate()
	p.Speech.Measured = speechMeasured
	if err := speechCheck(ctx); err != nil {
		p.Speech.Blocked = err.Error()
	}
	for _, id := range removing {
		delete(archives, id)
	}
	for _, a := range archives {
		sort.Slice(a.Sources, func(i, j int) bool { return a.Sources[i].Title < a.Sources[j].Title })
		for _, s := range a.Sources {
			a.Passages += s.Passages
			if s.Meaning {
				a.Meaning = true
				a.Pending += s.Pending
			}
			if s.Video {
				a.Videos++
				if s.Transcribed {
					a.Transcribed++
				} else if s.Speech {
					a.Speech = true
					a.Seconds += speechSeconds * minutesPerVideo
					p.Speech.Pending++
				}
				if s.Transcribed && s.Speech {
					a.Speech = true
				}
			}
		}
		a.Seconds += float64(a.Pending) / passageRate
		p.Meaning.Passages += a.Passages
		p.Meaning.Pending += a.Pending
		p.Speech.Videos += a.Videos
		p.Speech.Transcribed += a.Transcribed
		if len(a.Sources) > 0 || a.BuiltinKeyword {
			p.Archives = append(p.Archives, *a)
		}
	}
	p.Meaning.Embedded = p.Meaning.Passages - sumPending(coverage)
	if !settings.Meaning {
		p.Meaning.Pending = 0
	}
	p.Meaning.Seconds = float64(p.Meaning.Pending) / passageRate
	// Speech runs before embedding, and its transcripts are embedded too.
	if !settings.Speech || p.Speech.Blocked != "" {
		p.Speech.Pending = 0
	}
	p.Speech.Seconds = float64(p.Speech.Pending) * speechSeconds * minutesPerVideo
	sort.Slice(p.Archives, func(i, j int) bool {
		a, b := p.Archives[i], p.Archives[j]
		if (len(a.Sources) == 0) != (len(b.Sources) == 0) {
			return len(a.Sources) > 0
		}
		if a.Passages != b.Passages {
			return a.Passages > b.Passages
		}
		return a.Label < b.Label
	})
	have := map[string]bool{}
	for _, e := range m.Realized.Entries {
		have[e.ID] = true
	}
	for _, id := range adding {
		if !have[id] {
			p.Pending = append(p.Pending, id)
		}
	}
	return p, nil
}

func sumPending(coverage []searchdb.SourceCoverage) int64 {
	var n int64
	for _, c := range coverage {
		n += c.PendingPassages
	}
	return n
}

// WriteIndexPlan prints what meaning search and video speech would do on a
// vault with its saved exclusions, whether or not they are switched on.
func WriteIndexPlan(ctx context.Context, w io.Writer, root string, cat *catalog.Catalog) error {
	m, err := manifest.Load(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		return err
	}
	saved := m.Desired.Options.IndexSettings()
	settings := saved
	settings.Meaning, settings.Speech = true, true
	p, err := PlanIndex(ctx, root, cat, settings, nil, nil)
	if err != nil {
		return err
	}
	onOff := map[bool]string{true: "on", false: "off"}
	fmt.Fprintf(w, "Keyword search: %d sources, %d articles\n", p.Keyword.Sources, p.Keyword.Articles)
	fmt.Fprintf(w, "Meaning search (%s): %s, %d of about %d passages left, %s\n", onOff[saved.Meaning], p.Meaning.Model, p.Meaning.Pending, p.Meaning.Passages, Duration(p.Meaning.Seconds, p.Meaning.Measured))
	if p.Speech.Blocked != "" {
		fmt.Fprintf(w, "Video speech (%s): %d of %d videos transcribed; %s\n", onOff[saved.Speech], p.Speech.Transcribed, p.Speech.Videos, p.Speech.Blocked)
	} else {
		fmt.Fprintf(w, "Video speech (%s): %d of %d videos transcribed, %d left, %s\n", onOff[saved.Speech], p.Speech.Transcribed, p.Speech.Videos, p.Speech.Pending, Duration(p.Speech.Seconds, p.Speech.Measured))
	}
	for _, a := range p.Archives {
		switch {
		case len(a.Sources) == 0:
			fmt.Fprintf(w, "  %-40s keyword only, through its own index\n", a.Label)
		default:
			fmt.Fprintf(w, "  %-40s %7d passages left  %3d videos  %s\n", a.Label, a.Pending, a.Videos-a.Transcribed, Duration(a.Seconds, p.Meaning.Measured))
		}
	}
	return nil
}

// Duration says how long work takes, roughly, and whether it is a guess.
func Duration(seconds float64, measured bool) string { return index.About(seconds, measured) }
