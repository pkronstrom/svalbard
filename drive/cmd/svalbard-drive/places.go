package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/places"
)

func runPlaces(out io.Writer, driveRoot string, args []string) error {
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" || query == "--help" || query == "-h" {
		fmt.Fprintln(out, "Usage: ./run places <name>   find a place on the drive's maps by name")
		return nil
	}
	indexes := places.Listed(driveRoot)
	if len(indexes) == 0 {
		return fmt.Errorf("no place names on this drive; add place search with the Svalbard host: svalbard add mml-places-fi")
	}
	searcher := places.NewSearcher(driveRoot)
	defer searcher.Close()
	found, err := searcher.Search(context.Background(), indexes, query, nil, 20)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		fmt.Fprintf(out, "No place named %q.\n", query)
		return nil
	}
	for _, place := range found {
		about := []string{}
		for _, part := range []string{place.Kind, place.Area} {
			if part != "" {
				about = append(about, part)
			}
		}
		fmt.Fprintf(out, "%s — %s  %.5f, %.5f\n", place.Name, strings.Join(about, ", "), place.Lat, place.Lon)
	}
	return nil
}
