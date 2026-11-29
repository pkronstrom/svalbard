package catalog

// TypeDirs maps content types to their destination subdirectories.
var TypeDirs = map[string]string{
	"zim":            "zim",
	"pmtiles":        "maps",
	"places":         "maps",
	"routing":        "maps",
	"pdf":            "books",
	"epub":           "books",
	"gguf":           "models",
	"gguf-embed":     "models/embed",
	"gguf-mtp":       "models/draft",
	"gguf-mmproj":    "models/vision",
	"binary":         "bin",
	"app":            "apps",
	"dataset":        "data",
	"sqlite":         "data",
	"gpkg":           "data",
	"python-venv":    "runtime/python",
	"python-package": "runtime/python",
	"skills":         "skills",
	"js-lib":         "lib/js",
}
