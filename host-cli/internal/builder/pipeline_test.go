package builder

import "testing"

func TestToolsImageRoutesNodeTools(t *testing.T) {
	cases := map[string]string{
		"npm":        NodeToolsImage,
		"npx":        NodeToolsImage,
		"node":       NodeToolsImage,
		"zimit":      BrowserToolsImage,
		"tippecanoe": BaseToolsImage,
	}
	for tool, want := range cases {
		if got, err := toolsImage(tool, ""); err != nil || got != want {
			t.Errorf("toolsImage(%q) = %q, %v; want %q", tool, got, err, want)
		}
	}
	if got, err := toolsImage("npm", NodeToolsImage); err != nil || got != NodeToolsImage {
		t.Errorf("requested node image = %q, %v; want %q", got, err, NodeToolsImage)
	}
}

func TestNodeToolsNeverRunFromHostPath(t *testing.T) {
	for _, tool := range []string{"npm", "npx", "node", "zimit", "warc2zim", "browsertrix-crawler"} {
		if hostToolAllowed(tool) {
			t.Errorf("hostToolAllowed(%q) = true, want false", tool)
		}
	}
	if !hostToolAllowed("tippecanoe") {
		t.Error("hostToolAllowed(\"tippecanoe\") = false, want true")
	}
}
