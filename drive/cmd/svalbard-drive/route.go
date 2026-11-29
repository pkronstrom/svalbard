package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/places"
	"github.com/pkronstrom/svalbard/drive/internal/routing"
	"github.com/pkronstrom/svalbard/lib/routegraph"
)

const routeUsage = `Usage: ./run route [--foot | --bike | --car] <from> <to> [<to>...]
  Each place is "latitude,longitude" or a place name on the drive's maps.
  ./run route --bike "60.17,24.94" Porvoo`

func runRoute(out io.Writer, driveRoot string, args []string) error {
	profile := "foot"
	var stops []string
	for _, arg := range args {
		switch arg {
		case "--foot", "--bike", "--car":
			profile = strings.TrimPrefix(arg, "--")
		case "-h", "--help":
			fmt.Fprintln(out, routeUsage)
			return nil
		default:
			stops = append(stops, arg)
		}
	}
	if len(stops) < 2 {
		fmt.Fprintln(out, routeUsage)
		return fmt.Errorf("give a start and an end")
	}
	var searcher *places.Searcher
	points := make([]routegraph.Point, len(stops))
	for i, stop := range stops {
		if lat, lon, ok := strings.Cut(stop, ","); ok {
			a, errA := strconv.ParseFloat(strings.TrimSpace(lat), 64)
			b, errB := strconv.ParseFloat(strings.TrimSpace(lon), 64)
			if errA == nil && errB == nil {
				points[i] = routegraph.Point{Lat: a, Lon: b}
				continue
			}
		}
		if searcher == nil {
			searcher = places.NewSearcher(driveRoot)
			defer searcher.Close()
		}
		found, err := searcher.Search(context.Background(), places.Listed(driveRoot), stop, nil, 1)
		if err != nil || len(found) == 0 {
			return fmt.Errorf("no place named %q on this drive; give it as latitude,longitude", stop)
		}
		points[i] = routegraph.Point{Lat: found[0].Lat, Lon: found[0].Lon}
		fmt.Fprintf(out, "%s: %s, %s (%.5f, %.5f)\n", stop, found[0].Name, found[0].Area, found[0].Lat, found[0].Lon)
	}
	result, err := routing.NewService(driveRoot).Route(profile, points)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Route %s: %s, %s (%s)\n", map[string]string{"foot": "on foot", "bike": "by bike", "car": "by car"}[profile],
		distanceText(result.Length), durationText(result.Duration), result.Source)
	for i, step := range result.Steps {
		name := step.Name
		if name == "" {
			name = "the " + step.Class
		}
		fmt.Fprintf(out, "%3d. %s onto %s, %s\n", i+1, strings.ToUpper(step.Turn[:1])+step.Turn[1:], name, distanceText(step.Length))
	}
	return nil
}

func distanceText(metres float64) string {
	if metres >= 1000 {
		return strconv.FormatFloat(math.Round(metres/100)/10, 'f', -1, 64) + " km"
	}
	return strconv.Itoa(int(math.Round(metres))) + " m"
}

func durationText(seconds float64) string {
	minutes := int(math.Round(seconds / 60))
	if minutes >= 60 {
		return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min", max(1, minutes))
}
