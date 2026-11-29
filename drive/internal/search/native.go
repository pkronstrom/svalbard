package search

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/search/engine"
)

var escapedKiwixHighlights = strings.NewReplacer("&lt;b&gt;", "<b>", "&lt;/b&gt;", "</b>")

// MergeZIMKeywords adds native full-text hits to the SQLite result list.
// covered indicates that this scope has native sources, even if Kiwix fails.
// The caller can still use the returned SQLite hits with a coverage warning.
// meaning says local was ranked by hybrid search, so its hits that share
// no words with the query still keep a share of the list.
func MergeZIMKeywords(ctx context.Context, eng *engine.Engine, start func(context.Context) (int, error), query, scope string, limit int, local []Result, meaning bool, excluded ...string) (results []Result, covered bool, err error) {
	words := engine.QueryWords(query)
	if limit <= 0 || len(words) == 0 {
		return local, false, nil
	}
	groups, err := eng.NativeZIMGroups(ctx, scope, excluded...)
	if err != nil || len(groups) == 0 {
		return local, false, err
	}
	port, err := start(ctx)
	if err != nil {
		return local, true, err
	}

	// libkiwix searches archives of the same language together. Issue one
	// request per group and keep list order independent of response timing.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	type request struct {
		books []string
		query string
	}
	requests := make([]request, 0, len(groups)+1)
	var alternative []string
	if scope == "" {
		alternative = GrowingQuery(words)
	}
	var englishBooks []string
	pattern := strings.Join(words, " ")
	for _, group := range groups {
		requests = append(requests, request{group.Books, pattern})
		if group.Language == "eng" || group.Language == "en" {
			englishBooks = group.Books
		}
	}
	alternativeList := -1
	if len(alternative) > 0 && len(englishBooks) > 0 {
		requests = append(requests, request{englishBooks, strings.Join(alternative, " ")})
		alternativeList = len(requests)
	}
	lists := make([][]Result, len(requests)+1)
	lists[0] = local
	failures := make([]error, len(requests))
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, req := range requests {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				if i+1 != alternativeList {
					failures[i] = ctx.Err()
				}
				return
			}
			hits, err := KiwixKeyword(ctx, port, req.books, req.query, min(limit*4, 200))
			lists[i+1] = hits
			if i+1 != alternativeList {
				failures[i] = err
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return local, true, err
	}
	if !slices.ContainsFunc(lists[1:], func(hits []Result) bool { return len(hits) > 0 }) {
		return local, true, errors.Join(failures...)
	}
	return blendKeywordResults(lists, words, alternative, alternativeList, scope, limit, meaning), true, errors.Join(failures...)
}

// KiwixKeyword searches the selected books served by a loopback Kiwix process.
// Book names are the ZIM filenames without their extension.
func KiwixKeyword(ctx context.Context, port int, books []string, query string, limit int) ([]Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	endpoint := url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port), Path: "/search"}
	endpoint.RawQuery = url.Values{
		"books.name": books,
		"pattern":    {query},
		"format":     {"xml"},
		"pageLength": {fmt.Sprint(limit)},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Kiwix search for %s returned HTTP %d", books[0], resp.StatusCode)
	}
	var rss struct {
		XMLName xml.Name `xml:"rss"`
		Items   []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description struct {
				HTML string `xml:",innerxml"`
			} `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rss); err != nil {
		return nil, fmt.Errorf("decoding Kiwix result: %w", err)
	}
	var results []Result
	for _, item := range rss.Items {
		link, err := url.Parse(item.Link)
		if err != nil {
			continue
		}
		content, ok := strings.CutPrefix(link.Path, "/content/")
		book, path, split := strings.Cut(content, "/")
		if !ok || !split || path == "" || !slices.Contains(books, book) {
			continue
		}
		r := Result{Filename: book + ".zim", Path: "/" + path, Title: strings.TrimSpace(item.Title), Native: true}
		// Decode nested highlights as well as character data. Otherwise
		// encoding/xml drops the matched words wrapped in <b> tags.
		if page, err := ExtractText(escapedKiwixHighlights.Replace(item.Description.HTML)); err == nil {
			r.Snippet = strings.Join(strings.Fields(page.Body), " ")
			if text := []rune(r.Snippet); len(text) > 320 {
				r.Snippet = string(text[:320]) + "…"
			}
		}
		results = append(results, r)
		if len(results) == limit {
			break
		}
	}
	return results, nil
}

func blendKeywordResults(lists [][]Result, words, alternative []string, alternativeList int, scope string, limit int, meaning bool) []Result {
	type candidate struct {
		hit    Result
		weight float64
		source string
		rank   int  // its place in the meaning-ranked list
		ranked bool // it came from the meaning-ranked list
	}
	var candidates []candidate
	seen := make(map[[2]string]int)
	query := strings.ToLower(strings.Join(words, " "))
	for i, list := range lists {
		terms := words
		if i == alternativeList {
			terms = alternative
		}
		for rank, hit := range list {
			key := [2]string{hit.Filename, strings.TrimLeft(hit.Path, "/")}
			// Xapian and SQLite scores use different units. Compare rank
			// within each list and give extra weight to matches in the title.
			titleWords := engine.QueryWords(hit.Title)
			score := 1 / float64(4+rank)
			titleMatches, titleNearby := PassageEvidence(hit.Title, terms)
			score += 0.1 * float64(titleMatches) / float64(len(terms))
			var snippetNearby bool
			if scope == "" && len(terms) > 1 {
				var snippetMatches int
				snippetMatches, snippetNearby = PassageEvidence(hit.Snippet, terms)
				score += 0.05 * float64(snippetMatches) / float64(len(terms))
				if titleNearby {
					score += 0.24
				}
				if snippetNearby {
					score += 0.14
				}
			}
			if i == alternativeList {
				// A supplemental hit needs evidence for both terms before it
				// competes with the original query.
				if !titleNearby && !snippetNearby {
					continue
				}
				score *= 0.85
			}
			if strings.ToLower(strings.Join(titleWords, " ")) == query {
				score++
			}
			if scope == "" && isQuestionListing(hit) {
				score *= 0.35
			}
			source, _, embedded := engine.EmbeddedArchive(hit.Filename)
			if !embedded {
				source = hit.Filename
			}
			c := candidate{hit, score, source, rank, meaning && i == 0}
			if previous, ok := seen[key]; ok {
				if score > candidates[previous].weight {
					c.ranked = c.ranked || candidates[previous].ranked
					candidates[previous] = c
				}
				continue
			}
			seen[key] = len(candidates)
			candidates = append(candidates, c)
		}
	}
	counts := make(map[string]int)
	var picked []candidate
	for len(picked) < limit && len(candidates) > 0 {
		weight := func(c candidate) float64 {
			if scope == "" && strings.HasSuffix(strings.ToLower(c.source), ".zim") {
				return c.weight / (1 + 0.6*float64(counts[c.source]))
			}
			return c.weight
		}
		best := 0
		for i := 1; i < len(candidates); i++ {
			a, b := candidates[i], candidates[best]
			switch {
			case a.hit.Partial != b.hit.Partial:
				if !a.hit.Partial {
					best = i
				}
			case a.hit.Partial && len(a.hit.Matched) != len(b.hit.Matched):
				if len(a.hit.Matched) > len(b.hit.Matched) {
					best = i
				}
			case weight(a) > weight(b):
				best = i
			}
		}
		selected := candidates[best]
		counts[selected.source]++
		picked = append(picked, selected)
		candidates = slices.Delete(candidates, best, best+1)
	}

	// Keyword evidence ranks the lists, and a meaning match often has none:
	// that is why it was found. Keep about a third of the list for the best
	// meaning matches, after the best keyword hit and alternating with the
	// rest, so neither kind of search crowds out the other.
	if meaning {
		have := 0
		for _, c := range picked {
			if c.ranked {
				have++
			}
		}
		var spare []candidate
		for _, c := range candidates {
			if c.ranked {
				spare = append(spare, c)
			}
		}
		slices.SortFunc(spare, func(a, b candidate) int { return a.rank - b.rank })
		add := min(max(0, (limit+1)/3-have), len(spare))
		// Make room by dropping the weakest keyword picks.
		for drop := len(picked) + add - limit; drop > 0; drop-- {
			for i := len(picked) - 1; i >= 0; i-- {
				if !picked[i].ranked {
					picked = slices.Delete(picked, i, i+1)
					break
				}
			}
		}
		// The added matches take every other place from the second on.
		merged := make([]candidate, 0, len(picked)+add)
		for _, c := range picked {
			if add > 0 && len(merged)%2 == 1 {
				merged = append(merged, spare[0])
				spare, add = spare[1:], add-1
			}
			merged = append(merged, c)
		}
		picked = append(merged, spare[:add]...)
		// Among themselves, meaning matches keep the order meaning gave them.
		var places []int
		var ranked []candidate
		for i, c := range picked {
			if c.ranked {
				places, ranked = append(places, i), append(ranked, c)
			}
		}
		slices.SortFunc(ranked, func(a, b candidate) int { return a.rank - b.rank })
		for i, place := range places {
			picked[place] = ranked[i]
		}
	}
	results := make([]Result, 0, len(picked))
	for _, c := range picked {
		results = append(results, c.hit)
	}
	return results
}

func isQuestionListing(hit Result) bool {
	if !strings.Contains(hit.Filename, ".stackexchange.com_") {
		return false
	}
	path := strings.TrimLeft(hit.Path, "/")
	return strings.HasPrefix(path, "questions/tagged/") || strings.HasPrefix(path, "users/")
}
