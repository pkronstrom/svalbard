package search

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/pkronstrom/svalbard/drive/internal/search/engine"
)

func TestMergeZIMKeywordsUsesBothLanguagesAndSQLite(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE sources (filename TEXT, native_language TEXT);
		INSERT INTO sources VALUES ('north.zim', 'eng'), ('south.zim', 'eng'), ('suomi.zim', 'fin'), ('phet.zim', '');`)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		books := r.URL.Query()["books.name"]
		switch {
		case reflect.DeepEqual(books, []string{"north", "south"}):
			fmt.Fprint(w, `<rss><channel>
				<item><title>Carbon</title><link>/content/north/Carbon</link><description><b>Carbon</b> dioxide</description></item>
				<item><title>Soils</title><link>/content/south/Soils</link><description>Organic &lt;b&gt;carbon&lt;/b&gt; in soil</description></item>
				<item><title>Incorrect</title><link>/content/other/Incorrect</link></item>
			</channel></rss>`)
		case reflect.DeepEqual(books, []string{"suomi"}):
			fmt.Fprint(w, `<rss><channel><item><title>Hiili</title><link>/content/suomi/Hiili</link></item></channel></rss>`)
		default:
			http.Error(w, fmt.Sprint(books), http.StatusBadRequest)
		}
	}))
	defer server.Close()
	start := func(context.Context) (int, error) { return server.Listener.Addr().(*net.TCPAddr).Port, nil }
	local := []Result{{Filename: "books/chemistry.pdf", Title: "Chemistry", Path: "page/3"}}
	got, used, err := MergeZIMKeywords(context.Background(), engine.New(db), start, "carbon", "", 5, local, false)
	if err != nil || !used || len(got) != 4 {
		t.Fatalf("combined search = %+v, used %v, error %v", got, used, err)
	}
	if got[0].Title != "Carbon" || got[0].Snippet != "Carbon dioxide" || got[0].Path != "/Carbon" {
		t.Errorf("first result = %+v", got[0])
	}
	for _, wanted := range []string{"south.zim", "suomi.zim", "books/chemistry.pdf"} {
		if !slices.ContainsFunc(got, func(r Result) bool { return r.Filename == wanted }) {
			t.Errorf("missing %s in %+v", wanted, got)
		}
	}
	if !slices.ContainsFunc(got, func(r Result) bool { return r.Snippet == "Organic carbon in soil" }) {
		t.Errorf("escaped HTML snippet was not rendered as plain text: %+v", got)
	}
	groups, err := engine.New(db).NativeZIMGroups(context.Background(), "", "north.zim")
	if err != nil || !reflect.DeepEqual(groups, []engine.NativeZIMGroup{{Language: "eng", Books: []string{"south"}}, {Language: "fin", Books: []string{"suomi"}}}) {
		t.Errorf("native search with an excluded archive uses %v, error %v", groups, err)
	}
}

func TestBlendPromotesCloseCultivationMatches(t *testing.T) {
	for _, words := range [][]string{{"farming", "potatoes"}, {"potato", "farming"}} {
		lists := [][]Result{
			{{Filename: "magazine.zim", Title: "Vertical Farming", Snippet: "A farm powered by solar panels."}},
			{{Filename: "garden.zim", Title: "Growing potatoes in tyres", Path: "/Tyres"},
				{Filename: "guide.zim", Title: "Local food", Snippet: "A long note on animal feed."}},
		}
		got := blendKeywordResults(lists, words, GrowingQuery(words), 1, "", 10, false)
		if len(got) != 2 || got[0].Title != "Growing potatoes in tyres" {
			t.Fatalf("search %v returned %+v", words, got)
		}
	}
}

func TestBlendKeepsAShareForMeaningMatches(t *testing.T) {
	words := []string{"keeping", "meat", "refrigerator"}
	// Meaning matches share none of the words; the archives' own indexes
	// return strong keyword hits.
	meaning := []Result{
		{Filename: "post.zim/files/fish.pdf", Path: "page/35", Title: "Preservation of Fish and Meat"},
		{Filename: "post.zim/files/fm21.pdf", Path: "page/156", Title: "Food Procurement"},
		{Filename: "post.zim/files/nuke.pdf", Path: "page/124", Title: "Nuclear Survival Skills"},
	}
	var native []Result
	for i, title := range []string{"Keeping meat without a refrigerator", "Meat refrigerator tips", "Keeping meat cold", "Refrigerator meat storage", "Meat keeping guide", "Keeping a refrigerator"} {
		native = append(native, Result{Filename: fmt.Sprintf("qa%d.zim", i), Path: "/q", Title: title, Snippet: title, Native: true})
	}
	titles := func(rs []Result) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.Title)
		}
		return out
	}

	got := blendKeywordResults([][]Result{meaning, native}, words, nil, -1, "", 5, true)
	want := []string{"Keeping meat without a refrigerator", "Preservation of Fish and Meat", "Meat refrigerator tips", "Food Procurement", "Keeping meat cold"}
	if !slices.Equal(titles(got), want) {
		t.Fatalf("hybrid blend = %q, want %q", titles(got), want)
	}

	// Ranked by keywords alone, the same list has no room for them.
	got = blendKeywordResults([][]Result{meaning, native}, words, nil, -1, "", 5, false)
	if slices.ContainsFunc(got, func(r Result) bool { return r.Title == "Food Procurement" }) {
		t.Fatalf("keyword blend took a meaning-only match: %q", titles(got))
	}

	// Fewer results than places: everything is shown, keyword hit first.
	got = blendKeywordResults([][]Result{meaning[:1], native[:1]}, words, nil, -1, "", 5, true)
	if !slices.Equal(titles(got), []string{"Keeping meat without a refrigerator", "Preservation of Fish and Meat"}) {
		t.Fatalf("short blend = %q", titles(got))
	}
}
