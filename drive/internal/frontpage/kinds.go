package frontpage

// entryAction is one thing a person can do with a catalogue entry. The first in
// an entry's list is its primary action; the web page renders them in order
// and decides nothing about an entry from its icon or id.
//
//   - serve starts the entry's own service.
//   - open starts another entry's service, such as Open WebUI with this
//     model, or SQLiteViz for a database, and shows that entry.
//   - terminal runs the entry's command in the embedded terminal.
//   - download saves the entry's original file.
//   - map opens the atlas's Maps view with the entry's layer shown.
type entryAction struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Service string `json:"service,omitempty"`
	Model   string `json:"model,omitempty"`
	// ChooseModel offers the drive's chat models before serving.
	ChooseModel bool `json:"chooseModel,omitempty"`
	// LaunchPath opens the service's app at this path, as entry.LaunchPath.
	LaunchPath string `json:"launchPath,omitempty"`
}

// Page bodies the web page knows how to draw for an entry.
const (
	viewReader      = "reader"      // the served page, inline
	viewEbook       = "ebook"       // the EPUB reader
	viewDataset     = "dataset"     // tables and sample rows
	viewPreferences = "preferences" // the drive's settings form
	viewMap         = "map"         // a layer of the Maps view
)

// describeAction sets an entry's format, page view and actions from the
// builtin action its menu item runs.
func describeAction(view *entry, name string, args map[string]string) {
	serve := func(label string) {
		view.Actions = append(view.Actions, entryAction{Kind: "serve", Label: label, Service: view.Service})
	}
	switch name {
	case "browse":
		view.View = viewReader
		serve("Open")
	case "documents":
		switch view.Format {
		case "EPUB":
			view.View = viewEbook
		case "MD":
		default:
			view.View = viewReader
			serve("Open")
		}
		if view.Format == "" {
			view.Format = "DOC"
		}
		if view.Download != "" {
			view.Actions = append(view.Actions, entryAction{Kind: "download", Label: "Download original"})
		}
	case "maps":
		view.Format = "MAP"
		view.View = viewMap
		view.Actions = append(view.Actions, entryAction{Kind: "map", Label: "Open in Maps"})
	case "apps", "workspace":
		view.Format = "APP"
		view.View = viewReader
		serve("Open")
	case "wiki":
		view.Format = "APP"
		serve("Start wiki")
	case "open-webui":
		view.Format = "APP"
		serve("Start Open WebUI")
		view.Actions[len(view.Actions)-1].ChooseModel = true
	case "inspect":
		view.Format = "CLI"
		serve("Show summary")
	case "serve-all":
		view.Format = "SERVICE"
		serve("Start all services")
	case "share":
		view.Format = "SERVICE"
		serve("Share drive")
	case "mcp-serve":
		view.Format = "SERVICE"
		serve("Start MCP server")
	case "settings":
		view.Format = "CLI"
		view.View = viewPreferences
	case "chat":
		view.Format = "CLI"
		if args["model"] != "" {
			view.Format = "MODEL"
		}
	default:
		view.Format = "CLI"
	}
	if view.Terminal {
		label := "Run in terminal"
		switch {
		case view.Format == "MODEL":
			label = "Start chat"
		case view.Command == "":
			label = "Open shell"
		}
		view.Actions = append([]entryAction{{Kind: "terminal", Label: label}}, view.Actions...)
	}
}
