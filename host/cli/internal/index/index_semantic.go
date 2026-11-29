package index

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/embedder"
	"github.com/pkronstrom/svalbard/host/cli/internal/searchdb"
	"github.com/pkronstrom/svalbard/host/cli/internal/vaultlock"
)

const embeddingBatchSize = 32

const (
	embeddingTextMaxRunes = 1800
	embeddingTextMaxWords = 220
	chunkWordLimit        = 500
)

var sentenceEndRe = regexp.MustCompile(`([.!?])\s+`)

// embeddingServer is the small portion of the embedder used by semantic
// indexing. Keeping construction behind this seam lets lifecycle tests drive
// the command through its real database pipeline without a llama binary.
type embeddingServer interface {
	EmbedBatch(context.Context, []string) ([][]float32, error)
	Stop()
}

var (
	findEmbeddingModel   = embedder.FindEmbeddingModel
	startEmbeddingServer = func(ctx context.Context, modelPath, root string, maxInputTokens int) (embeddingServer, error) {
		return embedder.StartServer(ctx, modelPath, root, maxInputTokens)
	}
)

// loadEmbeddingSpec reads the .embedding.json sidecar next to the GGUF model.
// Returns an empty spec (no prefixes) if the sidecar doesn't exist.
func loadEmbeddingSpec(modelPath string) catalog.EmbeddingSpec {
	sidecar := strings.TrimSuffix(modelPath, filepath.Ext(modelPath)) + ".embedding.json"
	data, err := os.ReadFile(sidecar)
	if err != nil {
		return catalog.EmbeddingSpec{}
	}
	var spec catalog.EmbeddingSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return catalog.EmbeddingSpec{}
	}
	return spec
}

// Conservative worst-case tokens/word used to size chunks against a model's
// context window. English prose averages ~1.3; technical content can exceed
// 2.0. 1.5 gives headroom while still catching grossly undersized models.
const tokensPerWordSafety = 1.5

// preflightEmbeddingSpec refuses to start indexing when the installed model's
// declared capabilities are incompatible with the chunker's settings. A spec
// with no declared capabilities (legacy recipe) passes — the shrink-retry path
// handles edge cases at runtime.
func preflightEmbeddingSpec(spec catalog.EmbeddingSpec, modelID string) error {
	if spec.Dims > 0 && !spec.Matryoshka {
		return fmt.Errorf(
			"embedding model %q sets dims=%d but matryoshka=false — truncating "+
				"a non-matryoshka vector destroys its semantics. Either remove "+
				"dims from the recipe or set matryoshka: true if the model actually "+
				"supports it",
			modelID, spec.Dims,
		)
	}
	if spec.MaxInputTokens > 0 {
		required := int(float64(chunkWordLimit) * tokensPerWordSafety)
		if spec.MaxInputTokens < required {
			return fmt.Errorf(
				"embedding model %q supports only %d input tokens but chunks can "+
					"reach ~%d tokens (chunkWordLimit=%d × %.1f tokens/word). Install "+
					"a larger-context embedding model",
				modelID, spec.MaxInputTokens, required, chunkWordLimit, tokensPerWordSafety,
			)
		}
	}
	return nil
}

// SemanticProgress reports per-source embedding progress.
type SemanticProgress struct {
	File    string // ZIM filename (or "" for global events)
	Status  string // "starting", "embedding", "skip", "done", "failed"
	Detail  string // human-readable detail
	Current int64  // articles embedded so far for this source
	Total   int64  // total articles for this source
}

// IndexSemantic generates embeddings for all unembedded articles in the search
// database, reporting progress per source (ZIM file).
//
// The keyword index must already exist (run IndexVaultContext first).
func IndexSemantic(ctx context.Context, root string, force bool, w io.Writer, onProgress func(SemanticProgress)) error {
	return IndexSemanticSelected(ctx, root, force, w, onProgress, nil, "")
}

// IndexSemanticSelected limits embeddings to already indexed source paths.
// A subsequent run without selectors resumes the selection on disk.
func IndexSemanticSelected(ctx context.Context, root string, force bool, w io.Writer, onProgress func(SemanticProgress), selectors []string, model string) error {
	ctx, releaseVault, err := vaultlock.Lock(ctx, root)
	if err != nil {
		return err
	}
	defer releaseVault()
	releaseLock, err := acquireIndexWriterLock(root)
	if err != nil {
		return err
	}
	defer releaseLock()
	return indexSemanticSelectedUnlocked(ctx, root, force, w, onProgress, selectors, model)
}

// indexSemanticUnlocked performs semantic indexing while its caller holds the
// vault writer lock. A later combined index runner can retain that lock across
// keyword and semantic stages.
func indexSemanticUnlocked(ctx context.Context, root string, force bool, w io.Writer, onProgress func(SemanticProgress)) error {
	return indexSemanticSelectedUnlocked(ctx, root, force, w, onProgress, nil, "")
}

func indexSemanticSelectedUnlocked(ctx context.Context, root string, force bool, w io.Writer, onProgress func(SemanticProgress), selectors []string, model string) error {
	return indexSemanticPicked(ctx, root, force, w, onProgress, func(sources []searchdb.SourceInfo, recorded string) ([]searchdb.SourceInfo, string, error) {
		return selectSemanticSources(sources, selectors, recorded)
	}, model)
}

// errNothingSelected says a configured build has no source left to embed.
var errNothingSelected = errors.New("every source with text is left out of meaning search")

// indexSemanticConfiguredUnlocked embeds what a vault's index settings
// select: every source with text except the excluded ones, always as an
// explicit list (see IncludeList), with the chosen model file if any.
func indexSemanticConfiguredUnlocked(ctx context.Context, root string, w io.Writer, onProgress func(SemanticProgress), exclude []string, owners Owners, model string) error {
	err := indexSemanticPicked(ctx, root, false, w, onProgress, func(sources []searchdb.SourceInfo, _ string) ([]searchdb.SourceInfo, string, error) {
		include := IncludeList(sources, exclude, owners)
		if len(include) == 0 {
			return nil, "", errNothingSelected
		}
		return selectSemanticSources(sources, include, "")
	}, model)
	if errors.Is(err, errNothingSelected) {
		// Leaving every source out leaves out their vectors too.
		db, openErr := searchdb.Open(filepath.Join(root, "data", "search.db"))
		if openErr != nil {
			return openErr
		}
		defer db.Close()
		if clearErr := db.ClearSemantic(ctx); clearErr != nil {
			return clearErr
		}
	}
	return err
}

// indexSemanticPicked embeds the sources pick chooses from the indexed ones,
// given the selection the stored contract records.
func indexSemanticPicked(ctx context.Context, root string, force bool, w io.Writer, onProgress func(SemanticProgress), pick func(sources []searchdb.SourceInfo, recorded string) ([]searchdb.SourceInfo, string, error), model string) error {
	dataDir := filepath.Join(root, "data")
	dbPath := filepath.Join(dataDir, "search.db")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("search database not found — run keyword indexing first")
	}

	db, err := searchdb.Open(dbPath)
	if err != nil {
		return fmt.Errorf("opening search database: %w", err)
	}
	defer db.Close()

	sources, err := db.Sources()
	if err != nil {
		return fmt.Errorf("listing sources: %w", err)
	}
	if len(sources) == 0 {
		return fmt.Errorf("no indexed sources — run keyword indexing first")
	}
	previous, _, err := db.LoadSemanticContract()
	if err != nil {
		return err
	}
	sources, selection, err := pick(sources, previous.SourceSelectors)
	if err != nil {
		return err
	}

	notify := func(p SemanticProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	// Find the embedding model and load its spec BEFORE any destructive work.
	// Preflight must be able to refuse without losing existing embeddings.
	modelPath, err := resolveSemanticModel(root, model, previous.Model)
	if err != nil {
		return err
	}
	modelID := strings.TrimSuffix(filepath.Base(modelPath), filepath.Ext(modelPath))
	embSpec := loadEmbeddingSpec(modelPath)
	if err := preflightEmbeddingSpec(embSpec, modelID); err != nil {
		return err
	}
	modelHash, err := hashEmbeddingModel(ctx, modelPath)
	if err != nil {
		return err
	}

	notify(SemanticProgress{Status: "starting", Detail: "Starting embedding server..."})
	server, err := startEmbeddingServer(ctx, modelPath, root, embSpec.MaxInputTokens)
	if err != nil {
		return fmt.Errorf("starting embedding server: %w", err)
	}
	defer server.Stop()

	probe, err := server.EmbedBatch(ctx, []string{"semantic contract probe"})
	if err != nil {
		return fmt.Errorf("probing embedding dimensions: %w", err)
	}
	nativeDims := len(probe[0])
	dims := nativeDims
	if embSpec.Dims > 0 {
		if embSpec.Dims > nativeDims {
			return fmt.Errorf("embedding model returns %d dimensions, below configured %d", nativeDims, embSpec.Dims)
		}
		if embSpec.Dims < nativeDims && !embSpec.Matryoshka {
			return fmt.Errorf("embedding model truncation requires Matryoshka support")
		}
		dims = embSpec.Dims
	}
	relativeModel, err := filepath.Rel(root, modelPath)
	if err != nil {
		return fmt.Errorf("resolving embedding model path: %w", err)
	}
	contract := searchdb.SemanticContract{Version: 1, Model: filepath.ToSlash(relativeModel), ModelSHA256: modelHash, DocPrefix: embSpec.DocPrefix, QueryPrefix: embSpec.QueryPrefix, Dimensions: dims, Matryoshka: embSpec.Matryoshka, SourceSelectors: selection}
	if _, err := db.BeginSemanticContract(ctx, contract, force); err != nil {
		return fmt.Errorf("starting semantic contract: %w", err)
	}

	// Report all sources upfront so progress view populates immediately.
	anyWork := false
	for _, src := range sources {
		embedded, _ := db.EmbeddingCountBySource(src.ID)
		if embedded >= src.ArticleCount {
			notify(SemanticProgress{
				File: src.Filename, Status: "skip",
				Detail:  "already embedded",
				Current: src.ArticleCount, Total: src.ArticleCount,
			})
		} else {
			anyWork = true
			notify(SemanticProgress{File: src.Filename, Status: "queued"})
		}
	}
	if !anyWork {
		state, _ := db.SemanticState()
		if state == "building" {
			if err := db.CompleteSemanticContract(ctx, contract, semanticMetadata(modelID)); err != nil {
				return fmt.Errorf("completing semantic contract: %w", err)
			}
		}
		return nil
	}

	// Replace the sticky "Starting..." banner with the active model so the
	// progress view shows which model is actually embedding.
	modelBanner := fmt.Sprintf("Embedding with %s", modelID)
	if dims > 0 {
		modelBanner = fmt.Sprintf("Embedding with %s (%d dims)", modelID, dims)
	}
	notify(SemanticProgress{Status: "starting", Detail: modelBanner})

	// Embed each source separately for per-file progress.
	timed := &timedServer{embeddingServer: server}
	defer func() { recordPassageRate(modelID, timed.passages, timed.spent) }()
	var left int64
	for _, src := range sources {
		embedded, _ := db.EmbeddingCountBySource(src.ID)
		left += max(0, src.ArticleCount-embedded)
	}
	total, started := left, time.Now()
	for _, src := range sources {
		embedded, _ := db.EmbeddingCountBySource(src.ID)
		if err := embedSource(ctx, db, timed, src, embSpec.DocPrefix, dims, notify); err != nil {
			return err
		}
		left -= max(0, src.ArticleCount-embedded)
		if done := total - left; done > 0 && left > 0 {
			// What is left takes as long per article as what is done.
			remaining := time.Since(started).Seconds() * float64(left) / float64(done)
			fmt.Fprintf(w, "Meaning search: %d articles left, %s\n", left, About(remaining, true))
		}
	}
	if err := db.CompleteSemanticContract(ctx, contract, semanticMetadata(modelID)); err != nil {
		return fmt.Errorf("completing semantic contract: %w", err)
	}

	return nil
}

func selectSemanticSources(sources []searchdb.SourceInfo, requested []string, recorded string) ([]searchdb.SourceInfo, string, error) {
	selectors := slices.Clone(requested)
	if len(selectors) == 0 && recorded != "" {
		if err := json.Unmarshal([]byte(recorded), &selectors); err != nil {
			return nil, "", fmt.Errorf("reading semantic source selection: %w", err)
		}
	}
	if len(selectors) == 0 {
		return sources, "", nil
	}
	for i, selector := range selectors {
		selectors[i] = filepath.ToSlash(strings.TrimSpace(selector))
		if selectors[i] == "" {
			return nil, "", fmt.Errorf("empty semantic source selector")
		}
	}
	slices.Sort(selectors)
	selectors = slices.Compact(selectors)
	var selected []searchdb.SourceInfo
	matched := map[string]bool{}
	for _, source := range sources {
		include := false
		for _, selector := range selectors {
			if source.Filename == selector || strings.HasSuffix(selector, "/") && strings.HasPrefix(source.Filename, selector) {
				include = true
				matched[selector] = matched[selector] || source.ArticleCount > 0
			}
		}
		if include && source.ArticleCount > 0 {
			selected = append(selected, source)
		}
	}
	for _, selector := range selectors {
		if !matched[selector] {
			return nil, "", fmt.Errorf("no indexed text for semantic source %q", selector)
		}
	}
	raw, err := json.Marshal(selectors)
	return selected, string(raw), err
}

func resolveSemanticModel(root, requested, recorded string) (string, error) {
	switch {
	case requested == "" && recorded == "":
		return findEmbeddingModel(root)
	case requested == "":
		if !strings.HasPrefix(recorded, "models/embed/") || filepath.ToSlash(filepath.Clean(recorded)) != recorded {
			return "", fmt.Errorf("invalid recorded embedding model %q", recorded)
		}
		return filepath.Join(root, filepath.FromSlash(recorded)), nil
	case filepath.Base(requested) != requested || !strings.EqualFold(filepath.Ext(requested), ".gguf"):
		return "", fmt.Errorf("embedding model must be a GGUF filename under models/embed/")
	}
	return filepath.Join(root, "models", "embed", requested), nil
}

func semanticMetadata(modelID string) searchdb.SemanticCompletionMetadata {
	return searchdb.SemanticCompletionMetadata{IndexedAt: time.Now().UTC().Format(time.RFC3339), Model: modelID}
}

func hashEmbeddingModel(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("opening embedding model: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			if _, err := h.Write(buf[:n]); err != nil {
				return "", err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("reading embedding model: %w", readErr)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// Chunk represents a single embedding unit derived from an article section.
type Chunk struct {
	Header string // "Article Title" or "Article Title > Section Heading"
	Text   string // full embedding input with doc prefix
}

// buildChunks creates multiple chunks from an article's sections JSON.
// Returns nil if sectionsJSON is empty or invalid (caller should fall back to
// single-chunk mode using title+body).
func buildChunks(docPrefix, title, sectionsJSON string) []Chunk {
	if sectionsJSON == "" {
		return nil
	}

	var sections []struct {
		Heading string `json:"heading"`
		Body    string `json:"body"`
	}
	if err := json.Unmarshal([]byte(sectionsJSON), &sections); err != nil {
		return nil
	}
	if len(sections) == 0 {
		return nil
	}

	// Merge adjacent small sections (<80 words).
	type merged struct {
		heading string
		body    string
	}
	var groups []merged
	for _, s := range sections {
		body := strings.TrimSpace(s.Body)
		if len(groups) > 0 && wordCount(groups[len(groups)-1].body) < 80 {
			prev := &groups[len(groups)-1]
			if prev.body == "" {
				prev.body = body
			} else {
				prev.body += "\n\n" + body
			}
			// Keep the first non-empty heading.
			if prev.heading == "" && s.Heading != "" {
				prev.heading = s.Heading
			}
		} else {
			groups = append(groups, merged{heading: s.Heading, body: body})
		}
	}

	// Split large sections (>500 words) at paragraph boundaries.
	var chunks []Chunk
	for _, g := range groups {
		header := title
		if g.heading != "" {
			header = title + " > " + g.heading
		}

		if wordCount(g.body) <= chunkWordLimit {
			text := docPrefix + header + ": " + g.body
			chunks = append(chunks, Chunk{Header: header, Text: text})
			continue
		}

		// Split on double-newline paragraph boundaries, pre-expanding any
		// paragraph that by itself exceeds the word limit.
		var paragraphs []string
		for _, p := range strings.Split(g.body, "\n\n") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			paragraphs = append(paragraphs, splitOversizedParagraph(p, chunkWordLimit)...)
		}

		var buf strings.Builder
		for _, p := range paragraphs {
			if buf.Len() > 0 && wordCount(buf.String()+"\n\n"+p) > chunkWordLimit {
				// Flush current buffer as a chunk.
				text := docPrefix + header + ": " + buf.String()
				chunks = append(chunks, Chunk{Header: header, Text: text})
				buf.Reset()
			}
			if buf.Len() > 0 {
				buf.WriteString("\n\n")
			}
			buf.WriteString(p)
		}
		if buf.Len() > 0 {
			text := docPrefix + header + ": " + buf.String()
			chunks = append(chunks, Chunk{Header: header, Text: text})
		}
	}

	if len(chunks) == 0 {
		return nil
	}
	return chunks
}

// wordCount returns the number of whitespace-delimited words in s.
func wordCount(s string) int {
	return len(strings.Fields(s))
}

// splitOversizedParagraph splits a paragraph that exceeds the word limit into
// smaller pieces. It prefers sentence boundaries; if a single "sentence" is
// still oversized (or the text has no sentence punctuation), it hard-splits
// by word count.
func splitOversizedParagraph(p string, limit int) []string {
	if wordCount(p) <= limit {
		return []string{p}
	}
	sentences := splitSentences(p)
	var out []string
	var buf []string
	bufWords := 0
	flush := func() {
		if len(buf) > 0 {
			out = append(out, strings.Join(buf, " "))
			buf = buf[:0]
			bufWords = 0
		}
	}
	for _, s := range sentences {
		sw := wordCount(s)
		if sw > limit {
			flush()
			words := strings.Fields(s)
			for i := 0; i < len(words); i += limit {
				end := i + limit
				if end > len(words) {
					end = len(words)
				}
				out = append(out, strings.Join(words[i:end], " "))
			}
			continue
		}
		if bufWords > 0 && bufWords+sw > limit {
			flush()
		}
		buf = append(buf, s)
		bufWords += sw
	}
	flush()
	return out
}

// splitSentences splits text at sentence terminators, keeping the punctuation
// attached to the preceding sentence. Returns the whole input as a single
// element when no terminator is found.
func splitSentences(text string) []string {
	locs := sentenceEndRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return []string{text}
	}
	var out []string
	start := 0
	for _, loc := range locs {
		end := loc[0] + 1 // include the terminator
		seg := strings.TrimSpace(text[start:end])
		if seg != "" {
			out = append(out, seg)
		}
		start = loc[1]
	}
	if start < len(text) {
		if seg := strings.TrimSpace(text[start:]); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// embedSource embeds all unembedded articles for a single source, using a
// pipeline: the next DB batch is pre-fetched while the current one is being
// embedded by llama-server.
func embedSource(
	ctx context.Context,
	db *searchdb.DB,
	server embeddingServer,
	src searchdb.SourceInfo,
	docPrefix string,
	dims int,
	notify func(SemanticProgress),
) error {
	embedded, _ := db.EmbeddingCountBySource(src.ID)
	if embedded >= src.ArticleCount {
		notify(SemanticProgress{
			File: src.Filename, Status: "skip",
			Detail:  "already embedded",
			Current: src.ArticleCount, Total: src.ArticleCount,
		})
		return nil
	}

	notify(SemanticProgress{
		File: src.Filename, Status: "embedding",
		Detail:  fmt.Sprintf("%d / %d", embedded, src.ArticleCount),
		Current: embedded, Total: src.ArticleCount,
	})

	// Pipeline: pre-fetch the next batch while embedding the current one.
	type fetchResult struct {
		articles []searchdb.UnembeddedArticle
		err      error
	}

	var afterID int64
	prefetch := func(after int64) <-chan fetchResult {
		ch := make(chan fetchResult, 1)
		go func() {
			arts, err := db.UnembeddedArticlesBySource(src.ID, after, embeddingBatchSize)
			ch <- fetchResult{arts, err}
		}()
		return ch
	}

	// Kick off the first fetch.
	nextCh := prefetch(afterID)

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Wait for the pre-fetched batch.
		result := <-nextCh
		if result.err != nil {
			return fmt.Errorf("fetching unembedded articles for %s: %w", src.Filename, result.err)
		}
		batch := result.articles
		if len(batch) == 0 {
			break
		}

		// Start pre-fetching the next batch while we embed this one.
		afterID = batch[len(batch)-1].ID
		nextCh = prefetch(afterID)

		// Build chunks for each article in the batch.
		type articleChunks struct {
			articleID int64
			chunks    []Chunk
		}
		var allArticleChunks []articleChunks
		var allTexts []string

		for _, a := range batch {
			chunks := buildChunks(docPrefix, a.Title, a.Sections)
			if len(chunks) == 0 {
				// Fallback: single chunk from title+body (old behavior).
				chunks = []Chunk{{
					Header: a.Title,
					Text:   prepareEmbeddingText(docPrefix, a.Title, a.Body),
				}}
			}
			allArticleChunks = append(allArticleChunks, articleChunks{
				articleID: a.ID,
				chunks:    chunks,
			})
			for _, c := range chunks {
				allTexts = append(allTexts, c.Text)
			}
		}

		vectors, err := server.EmbedBatch(ctx, allTexts)
		if err != nil {
			notify(SemanticProgress{
				File: src.Filename, Status: "failed",
				Detail: err.Error(), Current: embedded, Total: src.ArticleCount,
			})
			return fmt.Errorf("embedding %s: %w", src.Filename, err)
		}

		// Truncate dims if configured.
		if dims > 0 {
			for i := range vectors {
				if len(vectors[i]) < dims {
					return fmt.Errorf("embedding %s returned %d dimensions, want at least %d", src.Filename, len(vectors[i]), dims)
				}
				vectors[i] = embedder.TruncateDims(vectors[i], dims)
			}
		}

		// Map vectors back to chunk embeddings.
		var chunkEmbeddings []searchdb.ChunkEmbedding
		vecIdx := 0
		for _, ac := range allArticleChunks {
			for ci, c := range ac.chunks {
				chunkEmbeddings = append(chunkEmbeddings, searchdb.ChunkEmbedding{
					ArticleID:  ac.articleID,
					ChunkIndex: ci,
					Header:     c.Header,
					Vector:     embedder.VectorToBlob(vectors[vecIdx]),
				})
				vecIdx++
			}
		}

		if err := db.InsertChunkEmbeddings(chunkEmbeddings); err != nil {
			return fmt.Errorf("storing embeddings for %s: %w", src.Filename, err)
		}

		embedded += int64(len(batch))

		pct := int(100 * embedded / src.ArticleCount)
		notify(SemanticProgress{
			File: src.Filename, Status: "embedding",
			Detail:  fmt.Sprintf("%d%% (%d / %d)", pct, embedded, src.ArticleCount),
			Current: embedded, Total: src.ArticleCount,
		})
	}

	notify(SemanticProgress{
		File: src.Filename, Status: "done",
		Detail:  fmt.Sprintf("%d articles", src.ArticleCount),
		Current: src.ArticleCount, Total: src.ArticleCount,
	})
	return nil
}

func prepareEmbeddingText(prefix, title, body string) string {
	title = strings.TrimSpace(title)
	body = strings.Join(strings.Fields(body), " ")

	base := prefix + title
	if strings.Contains(prefix, "{title}") {
		base = strings.TrimRight(strings.ReplaceAll(prefix, "{title}", title), " ")
	}
	if body == "" {
		return truncateRunes(base, embeddingTextMaxRunes)
	}

	body, wordTruncated := truncateWords(body, embeddingTextMaxWords)

	full := base + " " + body
	if len([]rune(full)) <= embeddingTextMaxRunes && !wordTruncated {
		return full
	}

	if len([]rune(base)) >= embeddingTextMaxRunes-3 {
		return truncateRunes(base, embeddingTextMaxRunes-3) + "..."
	}

	remaining := embeddingTextMaxRunes - len([]rune(base)) - 1
	if remaining <= 3 {
		return truncateRunes(base, embeddingTextMaxRunes-3) + "..."
	}

	suffix := ""
	if wordTruncated || len([]rune(full)) > embeddingTextMaxRunes {
		suffix = "..."
	}
	if suffix == "" {
		return full
	}

	return base + " " + truncateRunes(body, remaining-len([]rune(suffix))) + suffix
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

func truncateWords(s string, limit int) (string, bool) {
	if limit <= 0 {
		return "", len(strings.Fields(s)) > 0
	}
	words := strings.Fields(s)
	if len(words) <= limit {
		return s, false
	}
	return strings.Join(words[:limit], " "), true
}
