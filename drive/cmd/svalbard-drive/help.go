package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

const helpCommands = `Usage: ./run [command]

With no command, ./run opens the drive menu.

Commands:
  launch [--no-open | --at maps | status | stop]
                                      start the dashboard and open it in the browser
  maps                                open the dashboard at Maps
  places <name>                       find a place on the drive's maps by name
  route [--foot|--bike|--car] <from> <to>
                                      a route between places or lat,lon points
  web [--no-open]                     run the dashboard in this terminal
  settings                            read and change the choices saved on this drive
  skills find <words...>              find the AI skills and libraries on the drive
  html pack <page.html>               pack a page and its libraries into one offline file
  web-search <query>                  ask the web search provider, when Settings allows it
  mcp --drive <path> [--sse | --http] serve the drive to AI clients over MCP
  <name>                              open a menu entry directly, by its name below
  help [group]                        show this help, or every entry of one group
`

// A group longer than this is summarized; ./run help <group> lists it.
const helpGroupLimit = 20

// printHelp lists the commands, then this drive's menu entries by the name
// that opens each one: its first alias, else its id.
func printHelp(w io.Writer, driveRoot string, args []string) error {
	cfg, err := config.Load(filepath.Join(driveRoot, ".svalbard", "actions.json"))
	if len(args) == 0 {
		fmt.Fprint(w, helpCommands)
	}
	if err != nil {
		if len(args) > 0 {
			return fmt.Errorf("this drive has no menu: %w", err)
		}
		return nil
	}
	want := strings.ToLower(strings.Join(args, " "))
	found := false
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, group := range cfg.Groups {
		if want != "" && strings.ToLower(group.ID) != want && strings.ToLower(group.Label) != want {
			continue
		}
		var rows []string
		for _, item := range group.Items {
			name := item.ID
			if len(item.Aliases) > 0 {
				name = item.Aliases[0]
			}
			// A label's remainder after a dash is a description.
			label, _, _ := strings.Cut(item.Label, " — ")
			if name != "" {
				rows = append(rows, "  "+name+"\t"+label)
			}
		}
		if len(rows) == 0 {
			continue
		}
		found = true
		fmt.Fprintf(table, "\n%s:\n", group.Label)
		if want == "" && len(rows) > helpGroupLimit {
			fmt.Fprintf(table, "  %d entries; ./run help %s lists them\n", len(rows), group.ID)
			continue
		}
		for _, row := range rows {
			fmt.Fprintln(table, row)
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if want != "" && !found {
		return fmt.Errorf("no menu group named %q", strings.Join(args, " "))
	}
	return nil
}
