package frontpage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/workspace"
)

// Map collections are the person's pins, areas, lines and routes: one GeoJSON
// FeatureCollection per file under workspace/maps/, where assistants and other
// tools can read and write them too. The atlas writes a collection only when
// the save names the version it started from; anything else changed it in
// between, and the save is refused so the person's edit can go elsewhere.

const collectionSuffix = ".geojson"

var collectionName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.,()'-]{0,62}$`)

func validCollectionName(name string) bool {
	return collectionName.MatchString(name) && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ")
}

type collectionSummary struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Features int    `json:"features"`
	Modified int64  `json:"modified"`
	// Problem says why the file cannot be opened here; it is never
	// overwritten while it has one.
	Problem string `json:"problem,omitempty"`
}

type collectionFile struct {
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	Collection json.RawMessage `json:"collection"`
}

// openCollections opens workspace/maps/, creating it: only saving does.
// Reading a drive that has no collections yet must write nothing.
func (d *dashboard) openCollections() (*workspace.Workspace, error) {
	return workspace.OpenWith(filepath.Join(d.root, workspace.DirName, "maps"), workspace.Options{Place: "map collections folder", Example: "trip.geojson"})
}

func versionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

// checkCollection accepts a GeoJSON FeatureCollection whose features each have
// a geometry the Maps view draws. Other members are kept as they are.
func checkCollection(data []byte) (int, error) {
	var collection struct {
		Type     string `json:"type"`
		Features []struct {
			Type     string `json:"type"`
			Geometry *struct {
				Type string `json:"type"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(data, &collection); err != nil {
		return 0, errors.New("it is not valid JSON")
	}
	if collection.Type != "FeatureCollection" {
		return 0, errors.New("it is not a GeoJSON FeatureCollection")
	}
	for i, feature := range collection.Features {
		if feature.Type != "Feature" || feature.Geometry == nil {
			return 0, errors.New("feature " + strconv.Itoa(i+1) + " has no geometry")
		}
		switch feature.Geometry.Type {
		case "Point", "MultiPoint", "LineString", "MultiLineString", "Polygon", "MultiPolygon":
		default:
			return 0, errors.New("feature " + strconv.Itoa(i+1) + " has an unsupported geometry")
		}
	}
	return len(collection.Features), nil
}

func (d *dashboard) listCollections(w http.ResponseWriter, _ *http.Request) {
	list := []collectionSummary{}
	if !d.hasCollections() {
		writeJSON(w, list)
		return
	}
	folder, err := d.openCollections()
	if err != nil {
		writeJSON(w, list)
		return
	}
	defer folder.Close()
	entries, _ := folder.ReadDir(".")
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), collectionSuffix)
		if !ok || !entry.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		summary := collectionSummary{Name: name}
		if info, err := entry.Info(); err == nil {
			summary.Modified = info.ModTime().UnixMilli()
		}
		data, err := folder.ReadFile(entry.Name(), workspace.MaxWriteBytes)
		if err != nil {
			summary.Problem = "It cannot be read: it may be larger than 2 MB."
		} else if count, err := checkCollection(data); err != nil {
			summary.Problem = "It cannot be opened here: " + err.Error() + "."
			summary.Version = versionOf(data)
		} else {
			summary.Features, summary.Version = count, versionOf(data)
		}
		if !validCollectionName(name) && summary.Problem == "" {
			summary.Problem = "Its file name cannot be saved from here; open it in another tool or rename it."
		}
		list = append(list, summary)
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	writeJSON(w, list)
}

func (d *dashboard) readCollection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validCollectionName(name) {
		http.NotFound(w, r)
		return
	}
	if !d.hasCollections() {
		http.NotFound(w, r)
		return
	}
	folder, err := d.openCollections()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer folder.Close()
	data, err := folder.ReadFile(name+collectionSuffix, workspace.MaxWriteBytes)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "The collection cannot be read.", http.StatusUnprocessableEntity)
		return
	}
	if _, err := checkCollection(data); err != nil {
		http.Error(w, "The collection cannot be opened here: "+err.Error()+".", http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, collectionFile{Name: name, Version: versionOf(data), Collection: data})
}

// saveCollection writes a collection: new when version is empty, otherwise
// only if the file still has that version. delete removes it on the same
// condition, and rename moves it to a free name.
func (d *dashboard) saveCollection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validCollectionName(name) {
		http.Error(w, "Name a collection with letters, numbers, spaces and - _ . , ( ) ' only, up to 63 characters.", http.StatusBadRequest)
		return
	}
	// A collection is larger than the requests readJSON is for: up to the
	// workspace's file limit.
	var input struct {
		Version    string          `json:"version"`
		Collection json.RawMessage `json:"collection"`
		Delete     bool            `json:"delete"`
		RenameTo   string          `json:"renameTo"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, workspace.MaxWriteBytes+4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		http.Error(w, "The collection is too large or not valid JSON: a collection holds up to 2 MB.", http.StatusBadRequest)
		return
	}
	d.collectionsMu.Lock()
	defer d.collectionsMu.Unlock()
	folder, err := d.openCollections()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer folder.Close()
	file := name + collectionSuffix
	current, err := folder.ReadFile(file, workspace.MaxWriteBytes)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "The collection on the drive cannot be read, so it is left as it is. Save your changes as a new collection.", http.StatusConflict)
		return
	}
	if exists {
		if _, err := checkCollection(current); err != nil {
			http.Error(w, "The collection on the drive cannot be opened here, so it is left as it is. Save your changes as a new collection.", http.StatusConflict)
			return
		}
	}
	if (exists && input.Version != versionOf(current)) || (!exists && input.Version != "") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		version := ""
		if exists {
			version = versionOf(current)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "This collection changed elsewhere since you opened it.", "version": version})
		return
	}
	switch {
	case input.Delete:
		// A deleted collection is set aside, never erased: its file moves to
		// .deleted/ beside the others, out of the list.
		if exists {
			aside := ".deleted/" + name + "-" + time.Now().UTC().Format("20060102T150405") + collectionSuffix
			if err := folder.Rename(file, aside); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		writeJSON(w, map[string]string{})
	case input.RenameTo != "":
		if !validCollectionName(input.RenameTo) {
			http.Error(w, "Name a collection with letters, numbers, spaces and - _ . , ( ) ' only, up to 63 characters.", http.StatusBadRequest)
			return
		}
		if !exists {
			http.NotFound(w, r)
			return
		}
		if err := folder.Rename(file, input.RenameTo+collectionSuffix); err != nil {
			http.Error(w, "A collection named "+input.RenameTo+" already exists.", http.StatusConflict)
			return
		}
		writeJSON(w, collectionFile{Name: input.RenameTo, Version: versionOf(current)})
	default:
		if _, err := checkCollection(input.Collection); err != nil {
			http.Error(w, "The collection is not saved: "+err.Error()+".", http.StatusBadRequest)
			return
		}
		// Indented for people reading the file; compact when indenting would
		// take it over the size limit, as a long route's points would.
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, input.Collection, "", "  "); err != nil {
			http.Error(w, "The collection is not valid JSON.", http.StatusBadRequest)
			return
		}
		if pretty.Len() > 512<<10 {
			pretty.Reset()
			_ = json.Compact(&pretty, input.Collection)
		}
		pretty.WriteByte('\n')
		if err := folder.WriteFile(file, pretty.Bytes()); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, collectionFile{Name: name, Version: versionOf(pretty.Bytes())})
	}
}

// hasCollections reports whether workspace/maps/ exists as a folder.
func (d *dashboard) hasCollections() bool {
	info, err := os.Stat(filepath.Join(d.root, workspace.DirName, "maps"))
	return err == nil && info.IsDir()
}
