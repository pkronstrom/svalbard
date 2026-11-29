package manifest

import (
	"os"
	"strings"
	"time"

	"github.com/pkronstrom/svalbard/host/cli/internal/atomicfile"
	"gopkg.in/yaml.v3"
)

// Manifest represents a v2 vault manifest.
type Manifest struct {
	Version  int           `yaml:"version"`
	Vault    VaultMeta     `yaml:"vault"`
	Desired  DesiredState  `yaml:"desired"`
	Realized RealizedState `yaml:"realized"`
}

// VaultMeta holds vault-level metadata.
type VaultMeta struct {
	Name      string `yaml:"name"`
	Label     string `yaml:"label,omitempty"` // what people call the vault; Name stays its identity
	CreatedAt string `yaml:"created_at"`
}

// DesiredState describes what the vault should contain.
type DesiredState struct {
	Presets []string       `yaml:"presets"`
	Items   []string       `yaml:"items"`
	Options DesiredOptions `yaml:"options"`
}

// DesiredOptions holds configuration knobs for the desired state.
type DesiredOptions struct {
	Region        string   `yaml:"region"`
	HostPlatforms []string `yaml:"host_platforms"`
	IndexStrategy string   `yaml:"index_strategy"`
	// Index holds the opt-in indexing a person chose. Absent on vaults that
	// predate it, whose IndexStrategy then says whether meaning search is on.
	Index *IndexSettings `yaml:"index,omitempty"`
}

// IndexSettings say which costly indexing runs after each change. Keyword
// search is always built unless IndexStrategy is "none".
type IndexSettings struct {
	Meaning bool     `yaml:"meaning" json:"meaning"`           // embed text for meaning search
	Speech  bool     `yaml:"speech" json:"speech"`             // transcribe video speech
	Model   string   `yaml:"model,omitempty" json:"model"`     // embedding recipe ID; empty means the default
	Exclude []string `yaml:"exclude,omitempty" json:"exclude"` // selectors left out of meaning search; see index.Owners
	// SpeechExclude are the selectors whose videos are not transcribed.
	SpeechExclude []string `yaml:"speech_exclude,omitempty" json:"speech_exclude"`
}

// IndexSettings returns the vault's effective indexing choice, reading the
// older index_strategy when the vault has no index block.
func (o DesiredOptions) IndexSettings() IndexSettings {
	if o.Index != nil {
		return *o.Index
	}
	switch strings.ToLower(strings.TrimSpace(o.IndexStrategy)) {
	case "semantic", "full":
		return IndexSettings{Meaning: true}
	}
	return IndexSettings{}
}

// KeywordOff reports whether the vault builds no search index at all.
func (o DesiredOptions) KeywordOff() bool {
	return strings.EqualFold(strings.TrimSpace(o.IndexStrategy), "none")
}

// RealizedState records what was actually applied to the vault.
type RealizedState struct {
	AppliedAt string          `yaml:"applied_at"`
	Entries   []RealizedEntry `yaml:"entries"`
}

// RealizedEntry describes a single file materialized in the vault.
type RealizedEntry struct {
	ID             string `yaml:"id"`
	Type           string `yaml:"type"`
	Filename       string `yaml:"filename"`
	RelativePath   string `yaml:"relative_path"`
	SizeBytes      int64  `yaml:"size_bytes"`
	ChecksumSHA256 string `yaml:"checksum_sha256"`
	SourceStrategy string `yaml:"source_strategy"`
	// AcquisitionHash is the recipe's catalog.AcquisitionHash when this entry
	// was installed. Empty for entries installed before it was recorded and
	// for local imports.
	AcquisitionHash string `yaml:"acquisition_hash,omitempty"`
}

// New creates a v2 manifest with initialized slices and CreatedAt set to now.
func New(name string) Manifest {
	return Manifest{
		Version: 2,
		Vault: VaultMeta{
			Name:      name,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		},
		Desired: DesiredState{
			Presets: []string{},
			Items:   []string{},
			Options: DesiredOptions{
				HostPlatforms: []string{},
			},
		},
		Realized: RealizedState{
			Entries: []RealizedEntry{},
		},
	}
}

// Load reads a YAML manifest from the given path.
func Load(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// Save marshals the manifest to YAML and writes it to the given path.
func Save(path string, m Manifest) error {
	data, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o644)
}
