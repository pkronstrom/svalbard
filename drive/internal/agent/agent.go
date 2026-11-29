package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/atomicfile"
	"github.com/pkronstrom/svalbard/drive/internal/binary"
	"github.com/pkronstrom/svalbard/drive/internal/contextpicker"
	"github.com/pkronstrom/svalbard/drive/internal/llamaserve"
	"github.com/pkronstrom/svalbard/drive/internal/mcp"
	"github.com/pkronstrom/svalbard/drive/internal/netutil"
	"github.com/pkronstrom/svalbard/drive/internal/platform"
	"github.com/pkronstrom/svalbard/drive/internal/settings"
)

type LaunchConfig struct {
	Args          []string
	Env           map[string]string
	WebSearchNote string
}

func ClientEnvironment(baseURL, modelName string) map[string]string {
	return map[string]string{
		"OPENAI_API_KEY":       "local",
		"OPENAI_BASE_URL":      baseURL,
		"OPENAI_API_BASE":      baseURL,
		"OPENAI_MODEL":         modelName,
		"OPENAI_DEFAULT_MODEL": modelName,
	}
}

func PrepareClientLaunchConfig(driveRoot, clientName, hostRoot, baseURL, modelName string, ctxSize int) (LaunchConfig, error) {
	cfg := LaunchConfig{Env: map[string]string{}}
	prefs, _ := settings.Open(driveRoot)
	web, webErr := mcp.WebSearchForSettings(prefs)
	if webErr != nil {
		cfg.WebSearchNote = "Web search is off: " + webErr.Error()
	} else if web != nil {
		cfg.WebSearchNote = "Web search is enabled. Public search queries go to " + web.Provider() + "."
	}
	mcpArgs := driveMCPArgs(driveRoot, ctxSize, web != nil)
	runtimeRoot := filepath.Join(driveRoot, ".svalbard", "runtime", clientName)
	configRoot := filepath.Join(runtimeRoot, "config")
	cacheRoot := filepath.Join(runtimeRoot, "cache")
	dataRoot := filepath.Join(runtimeRoot, "data")
	homeRoot := filepath.Join(runtimeRoot, "home")

	switch clientName {
	case "opencode":
		for _, dir := range []string{configRoot, cacheRoot, dataRoot, homeRoot} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return LaunchConfig{}, err
			}
		}
		mcpBinary, err := os.Executable()
		if err != nil {
			return LaunchConfig{}, fmt.Errorf("resolve mcp binary: %w", err)
		}
		configPath := filepath.Join(configRoot, "opencode.json")
		command, _ := json.Marshal(append([]string{mcpBinary}, mcpArgs...))
		content := fmt.Sprintf(`{
  "$schema": "https://opencode.ai/config.json",
  "enabled_providers": ["llama.cpp"],
  "model": "llama.cpp/%[1]s",
  "small_model": "llama.cpp/%[1]s",
  "provider": {
    "llama.cpp": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "llama-server (local)",
      "options": {
        "baseURL": "%[2]s",
        "apiKey": "local"
      },
      "models": {
        "%[1]s": {
          "name": "%[1]s",
          "limit": { "context": %[3]d, "output": 8192 }
        }
      }
    }
  },
  "mcp": {
    "svalbard": {
      "type": "local",
      "command": %[4]s,
      "enabled": true
    }
  }
}
`, modelName, baseURL, ctxSize, command)
		if err := atomicfile.Write(configPath, []byte(content), 0o644); err != nil {
			return LaunchConfig{}, err
		}
		// opencode reads a global AGENTS.md from its config folder
		// ($XDG_CONFIG_HOME/opencode); checked with 1.19.6.
		contextPath := filepath.Join(configRoot, "opencode", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(contextPath), 0o755); err != nil {
			return LaunchConfig{}, err
		}
		if err := writeGeneratedFile(contextPath, driveContextFor(driveRoot, OpencodeToolPrefix, ctxSize, web != nil)); err != nil {
			return LaunchConfig{}, err
		}
		cfg.Args = []string{"-m", "llama.cpp/" + modelName}
		cfg.Env = map[string]string{
			"HOME":            homeRoot,
			"XDG_CONFIG_HOME": configRoot,
			"XDG_CACHE_HOME":  cacheRoot,
			"XDG_DATA_HOME":   dataRoot,
			"OPENCODE_CONFIG": configPath,
		}
		maps.Copy(cfg.Env, drivePathEnv(driveRoot, mcpBinary))
	case "goose":
		for _, dir := range []string{configRoot, cacheRoot, dataRoot, homeRoot} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return LaunchConfig{}, err
			}
		}
		mcpBinary, err := os.Executable()
		if err != nil {
			return LaunchConfig{}, fmt.Errorf("resolve mcp binary: %w", err)
		}
		gooseConfigPath := filepath.Join(configRoot, "goose", "config.yaml")
		if err := ensureGooseStdioExtension(gooseConfigPath, mcpBinary, mcpArgs); err != nil {
			return LaunchConfig{}, fmt.Errorf("write goose extension config: %w", err)
		}
		// Goose reads global hints from its config folder
		// ($XDG_CONFIG_HOME/goose/.goosehints); checked with 1.61.1.
		if err := writeGeneratedFile(filepath.Join(configRoot, "goose", ".goosehints"), driveContextFor(driveRoot, GooseToolPrefix, ctxSize, web != nil)); err != nil {
			return LaunchConfig{}, err
		}
		cfg.Env = map[string]string{
			"HOME":                homeRoot,
			"XDG_CONFIG_HOME":     configRoot,
			"XDG_CACHE_HOME":      cacheRoot,
			"XDG_DATA_HOME":       dataRoot,
			"GOOSE_PROVIDER":      "openai",
			"GOOSE_MODEL":         modelName,
			"GOOSE_CONTEXT_LIMIT": fmt.Sprintf("%d", ctxSize),
			"OPENAI_API_KEY":      "local",
			"OPENAI_HOST":         hostRoot,
			// GOOSE_TELEMETRY_OFF is the environment switch; the config key
			// records the choice so Goose has no consent question to ask.
			"GOOSE_TELEMETRY_OFF":     "1",
			"GOOSE_TELEMETRY_ENABLED": "false",
		}
		maps.Copy(cfg.Env, drivePathEnv(driveRoot, mcpBinary))
	case "pi":
		for _, dir := range []string{configRoot, cacheRoot, dataRoot, homeRoot} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return LaunchConfig{}, err
			}
		}
		mcpBinary, err := os.Executable()
		if err != nil {
			return LaunchConfig{}, fmt.Errorf("resolve mcp binary: %w", err)
		}
		// Gemma's chat template requires every tool result to carry a name and
		// to be followed by an assistant turn; pi needs these per-model compat
		// flags to round-trip tool calls (mirrors a verified turbollm pi config).
		// Other families (Qwen) round-trip without them.
		isGemma := strings.Contains(strings.ToLower(modelName), "gemma")
		if err := writePiModels(filepath.Join(configRoot, "models.json"), baseURL, modelName, ctxSize, isGemma); err != nil {
			return LaunchConfig{}, err
		}
		// pi supports MCP natively (no plugin) via mcp.json — wire the svalbard
		// stdio server, at parity with OpenCode/Goose. pi's default exposure
		// hides a server's tools behind one "codemode" script tool; "direct"
		// declares them like built-ins, which small local models need.
		if err := writeJSON(filepath.Join(configRoot, "mcp.json"), svalbardMCPServers(mcpBinary, mcpArgs, map[string]any{"exposure": "direct"})); err != nil {
			return LaunchConfig{}, err
		}
		if err := writeGeneratedFile(filepath.Join(configRoot, "AGENTS.md"), driveContextFor(driveRoot, PiToolPrefix, ctxSize, web != nil)); err != nil {
			return LaunchConfig{}, err
		}
		if err := ensurePiSettings(filepath.Join(configRoot, "settings.json"), modelName, ctxSize); err != nil {
			return LaunchConfig{}, err
		}
		// No skill discovery: pi also walks the working folder's parents, so a
		// host with ~/.agents/skills adds its whole skill list to every prompt
		// (about 5,000 tokens for 80 skills, more than the Fast tier holds).
		// The same walk made pi ask on every launch whether to trust the
		// host's project files; the drive's own config is agent-level, so
		// they are declined without asking.
		cfg.Args = []string{"--model", piProvider + "/" + modelName, "--no-skills", "--no-approve"}
		cfg.Env = map[string]string{
			"HOME":                homeRoot,
			"XDG_CONFIG_HOME":     configRoot,
			"XDG_CACHE_HOME":      cacheRoot,
			"XDG_DATA_HOME":       dataRoot,
			"PI_CODING_AGENT_DIR": configRoot,
			"PI_OFFLINE":          "1",
		}
		maps.Copy(cfg.Env, drivePathEnv(driveRoot, mcpBinary))
	case "omp":
		// oh-my-pi unpacks a native addon on first run; keep it on the drive.
		nativesRoot := filepath.Join(runtimeRoot, "natives")
		for _, dir := range []string{configRoot, cacheRoot, dataRoot, homeRoot, nativesRoot} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return LaunchConfig{}, err
			}
		}
		mcpBinary, err := os.Executable()
		if err != nil {
			return LaunchConfig{}, fmt.Errorf("resolve mcp binary: %w", err)
		}
		// omp reads the same mcp.json as pi, but its own models.yml: the compat
		// schema differs, so pi's models.json does not carry over.
		if err := atomicfile.Write(filepath.Join(configRoot, "models.yml"), []byte(ompModelsYAML(baseURL, modelName, ctxSize)), 0o644); err != nil {
			return LaunchConfig{}, err
		}
		if err := writeJSON(filepath.Join(configRoot, "mcp.json"), svalbardMCPServers(mcpBinary, mcpArgs, nil)); err != nil {
			return LaunchConfig{}, err
		}
		// The user's own config.yml is left alone apart from marking setup as
		// done; the offline profile is a per-run overlay passed with --config.
		userConfig := filepath.Join(configRoot, "config.yml")
		if _, err := os.Stat(userConfig); os.IsNotExist(err) {
			if err := atomicfile.Write(userConfig, []byte("setupVersion: 2\n"), 0o644); err != nil {
				return LaunchConfig{}, err
			}
		}
		overlayPath := filepath.Join(configRoot, "svalbard.yml")
		if err := atomicfile.Write(overlayPath, []byte(ompOverlayYAML(modelName, ctxSize)), 0o644); err != nil {
			return LaunchConfig{}, err
		}
		promptPath := filepath.Join(configRoot, "lean-prompt.md")
		if err := atomicfile.Write(promptPath, []byte(ompPrompt(driveRoot, ctxSize, web != nil)), 0o644); err != nil {
			return LaunchConfig{}, err
		}
		// The lean profile: six file and shell tools plus the drive's MCP
		// tools. The default tool set and prompt cost about 7,700 tokens. omp
		// enables only the tools named here, so the MCP tools are listed too,
		// under the names omp gives them.
		tools := []string{"read", "bash", "edit", "write", "grep", "glob"}
		for _, name := range mcp.DriveToolNames(driveRoot, mcp.DriveOptions{Context: ctxSize, WebSearch: web}) {
			tools = append(tools, OmpToolPrefix+name)
		}
		cfg.Args = []string{
			"--model", piProvider + "/" + modelName,
			"--config", overlayPath,
			"--offline", "--tools=" + strings.Join(tools, ","),
			"--no-lsp", "--no-skills", "--no-rules", "--no-extensions",
			"--system-prompt", promptPath,
		}
		if strings.Contains(strings.ToLower(modelName), "qwen3.8") {
			cfg.Args = append(cfg.Args, "--thinking=medium")
		}
		cfg.Env = map[string]string{
			"HOME":                homeRoot,
			"XDG_CONFIG_HOME":     configRoot,
			"XDG_CACHE_HOME":      cacheRoot,
			"XDG_DATA_HOME":       dataRoot,
			"PI_CODING_AGENT_DIR": configRoot,
			"PI_NATIVES_DIR":      nativesRoot,
			"PI_NO_TITLE":         "1",
			"OMP_SKIP_SETUP":      "1",
		}
		maps.Copy(cfg.Env, drivePathEnv(driveRoot, mcpBinary))
	default:
		cfg.Env = map[string]string{}
	}
	return cfg, nil
}

// piProvider names the local endpoint in Pi's models.json. Pi reserves
// "llama.cpp" for its built-in router integration and rejects a custom
// provider with that ID ("Provider is not configured: llama.cpp").
const piProvider = "svalbard"

func writePiModels(path, baseURL, modelName string, ctxSize int, isGemma bool) error {
	model := map[string]any{
		"id": modelName, "contextWindow": piContextWindow(ctxSize), "maxTokens": piMaxTokens(ctxSize),
		"cost": map[string]float64{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
	}
	if sampling := llamaserve.SamplingParams(modelName); len(sampling) > 0 {
		model["samplingParams"] = sampling
	}
	if strings.Contains(strings.ToLower(modelName), "qwen3.8") {
		model["reasoning"] = true
		model["compat"] = map[string]any{
			"thinkingFormat": "chat-template", "supportsReasoningEffort": true,
			"chatTemplateKwargs": map[string]any{
				"enable_thinking":   map[string]string{"$var": "thinking.enabled"},
				"preserve_thinking": true,
				"reasoning_effort":  map[string]any{"$var": "thinking.effort", "omitWhenOff": true},
			},
		}
	} else if isGemma {
		model["compat"] = map[string]any{"thinkingFormat": "qwen-chat-template", "requiresToolResultName": true, "requiresAssistantAfterToolResult": true}
	}
	return writeJSON(path, map[string]any{"providers": map[string]any{
		piProvider: map[string]any{
			"baseUrl": baseURL, "api": "openai-completions", "apiKey": "local",
			"compat": map[string]any{"supportsDeveloperRole": false, "supportsReasoningEffort": false}, "models": []any{model},
		},
	}})
}

// svalbardMCPServers is the mcp.json both pi and oh-my-pi read; extra holds
// client-specific keys for the svalbard server entry.
func svalbardMCPServers(mcpBinary string, args []string, extra map[string]any) map[string]any {
	server := map[string]any{"command": mcpBinary, "args": args}
	for key, value := range extra {
		server[key] = value
	}
	return map[string]any{"mcpServers": map[string]any{"svalbard": server}}
}

// driveMCPArgs starts the drive's MCP server for a harness whose model has a
// context window of ctxSize tokens: below the Balanced tier the server offers
// fewer tools and reads shorter pieces.
func driveMCPArgs(driveRoot string, ctxSize int, webSearch bool) []string {
	args := []string{"mcp", "--drive", driveRoot, "--context", strconv.Itoa(ctxSize)}
	if webSearch {
		args = append(args, "--web-search")
	}
	return args
}

// writeGeneratedFile keeps a Svalbard-written file current without touching
// the user's edits: the file is replaced only while it still matches what
// Svalbard last wrote, recorded in a ".svalbard-sha256" file beside it.
func writeGeneratedFile(path, content string) error {
	markerPath := path + ".svalbard-sha256"
	existing, err := os.ReadFile(path)
	switch {
	case err == nil:
		marker, _ := os.ReadFile(markerPath)
		if string(existing) == content {
			// Written, perhaps without its marker when the drive was
			// pulled between the two: it is Svalbard's either way.
			if sha256Hex(existing) != strings.TrimSpace(string(marker)) {
				return atomicfile.Write(markerPath, []byte(sha256Hex(existing)+"\n"), 0o644)
			}
			return nil
		}
		if sha256Hex(existing) != strings.TrimSpace(string(marker)) {
			return nil
		}
	case !os.IsNotExist(err):
		return err
	}
	if err := atomicfile.Write(path, []byte(content), 0o644); err != nil {
		return err
	}
	return atomicfile.Write(markerPath, []byte(sha256Hex([]byte(content))+"\n"), 0o644)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ompMinContext is the smallest context oh-my-pi is offered at. Its lean
// prompt and tool schemas take about 2,500 tokens, which leaves too little of
// the 8K tier for the work itself.
const ompMinContext = llamaserve.CtxBalanced

func checkClientContext(clientName string, ctxSize int) error {
	if clientName == "omp" && ctxSize < ompMinContext {
		return fmt.Errorf("oh-my-pi needs a %dK context or larger (chosen: %dK): pick Balanced or Max, or use pi, which fits the Fast tier",
			ompMinContext/1024, ctxSize/1024)
	}
	return nil
}

const ompLeanPrompt = `You are a coding assistant running offline from a Svalbard drive against a local model.

Inspect the relevant files before changing them. Use the provided tools rather than guessing. Keep edits focused on what was asked. Run the smallest relevant check after a change, then state which files changed and what the check showed.

The svalbard tools search and read the reference material stored on this drive.
`

// ompPrompt is the lean prompt for the drive at driveRoot, with a line about
// the wiki when the drive's server offers the wiki tools, and the lines of
// the drive context about skills when the drive has them. omp gets no
// generated context file, so this prompt is the orientation it gets.
func ompPrompt(driveRoot string, ctxSize int, webSearch bool) string {
	prompt := ompLeanPrompt
	if webSearch {
		prompt += webSearchContext(OmpToolPrefix) + "\n"
	} else {
		prompt += "There is no network.\n"
	}
	if mcp.WikiOffered(driveRoot, ctxSize) {
		prompt += "The svalbard wiki tools read and write the user's own notes on this drive: use them when asked to save or look up a note.\n"
	}
	if mcp.SkillsInstalled(driveRoot) {
		prompt += buildingContext(ContextOptions{DriveRoot: driveRoot, ToolPrefix: OmpToolPrefix, Skills: true, NoIndex: !mcp.SkillsIndexed(driveRoot), Libraries: mcp.LibrariesInstalled(driveRoot)}) + "\n"
	} else if mcp.LibrariesInstalled(driveRoot) {
		prompt += librariesContext(ContextOptions{DriveRoot: driveRoot, ToolPrefix: OmpToolPrefix, Libraries: true, NoIndex: !mcp.SkillsIndexed(driveRoot)}) + "\n"
	}

	return prompt + stayInPlace + "\n"
}

// ompModelsYAML is oh-my-pi's provider file for the drive's llama-server. It
// has no sampling fields: llama-server already applies the per-family sampler.
func ompModelsYAML(baseURL, modelName string, ctxSize int) string {
	lower := strings.ToLower(modelName)
	isQwen38 := strings.Contains(lower, "qwen3.8")
	var b strings.Builder
	fmt.Fprintf(&b, "providers:\n  %s:\n    baseUrl: %q\n    api: openai-completions\n    auth: none\n    models:\n", piProvider, baseURL)
	fmt.Fprintf(&b, "      - id: %q\n        name: %q\n        reasoning: %t\n        input: [text]\n", modelName, modelName, isQwen38)
	b.WriteString("        cost: {input: 0, output: 0, cacheRead: 0, cacheWrite: 0}\n")
	fmt.Fprintf(&b, "        contextWindow: %d\n        maxTokens: %d\n", ctxSize, piMaxTokens(ctxSize))
	switch {
	case isQwen38:
		b.WriteString("        thinking:\n          mode: effort\n          efforts: [low, medium, xhigh]\n")
		b.WriteString("        compat:\n          supportsDeveloperRole: false\n          thinkingFormat: qwen-chat-template\n")
		b.WriteString("          qwenTemplateReasoningEffort: true\n          reasoningContentField: reasoning_content\n")
	case strings.Contains(lower, "gemma"):
		// Same tool-result flags as pi needs for Gemma's chat template.
		b.WriteString("        compat:\n          supportsDeveloperRole: false\n          requiresToolResultName: true\n          requiresAssistantAfterToolResult: true\n")
	default:
		b.WriteString("        compat:\n          supportsDeveloperRole: false\n")
	}
	return b.String()
}

// ompOverlayYAML turns off what cannot work from the drive: services that need
// the network, and background model calls that would queue behind the user's
// turn on the single llama-server slot. Compaction mirrors ensurePiSettings.
func ompOverlayYAML(modelName string, ctxSize int) string {
	return fmt.Sprintf(`# Written by Svalbard at every launch and passed with --config.
# Change your own settings in config.yml; this file is overwritten.
modelRoles:
  default: %q
startup:
  setupWizard: false
  checkUpdate: false
  changelogMode: hidden
update:
  auto: false
marketplace:
  autoUpdate: "off"
dev:
  autoqa: false
telemetry:
  otlpExportEnabled: false
web_search:
  enabled: false
fetch:
  enabled: false
browser:
  enabled: false
exa:
  enabled: false
recap:
  enabled: false
composer:
  predictions: false
providers:
  cacheWarming: "off"
memory:
  backend: "off"
compaction:
  reserveTokens: %d
  keepRecentTokens: %d
`, piProvider+"/"+modelName, piMaxTokens(ctxSize), min(ctxSize/4, 20000))
}

// piSafetyTokens is what pi 1.6.1 keeps free of every request, whatever the
// window and whatever its settings say: it sends max_completion_tokens =
// min(maxTokens, contextWindow - estimated prompt - 4096)
// (clampMaxTokensToContext in its ai package). On the 8K tier that is 4,096
// minus the prompt, and pi's own prompt with the drive's tools is 3,000 to
// 4,800 tokens: with the wiki installed it asked the model for one token.
const piSafetyTokens = 4096

// piContextWindow is the window pi is told. From the Balanced tier up it is
// llama-server's. Below, it is larger by pi's fixed margin less a sixteenth of
// the real window, so that what pi takes to be free is what really is free,
// with the sixteenth left for the error in its estimate of the prompt (it
// counts characters). pi's footer then shows this number, not the tier's.
func piContextWindow(ctxSize int) int {
	if ctxSize >= llamaserve.CtxBalanced {
		return ctxSize
	}
	return ctxSize + piSafetyTokens - ctxSize/16
}

// piReserveTokens is how much of the window pi keeps free before it compacts
// the conversation (it compacts before a request whose context is past
// contextWindow - reserveTokens). Below the Balanced tier that is pi's fixed
// margin and room for an answer: pi does not compact a context just under the
// threshold, and that context's answer gets what is left above it. Half of
// an 8K window, as the larger tiers' rule gives, is less than the prompt
// alone and would compact at every turn.
func piReserveTokens(ctxSize int) int {
	if ctxSize >= llamaserve.CtxBalanced {
		return piMaxTokens(ctxSize)
	}
	return piSafetyTokens + piAnswerTokens
}

// piAnswerTokens is the least an answer gets below the Balanced tier: a
// paragraph or two. With an eighth of the window the threshold left 512
// tokens, and a model that read one more page before answering got 783.
const piAnswerTokens = 1024

// piKeepRecentTokens is how much of the latest messages pi keeps word for
// word when it compacts. Below the Balanced tier it is an eighth of the
// window: with a quarter, the prompt, the summary and what was kept came to
// 6,018 of an 8K window, a page short of the threshold, so pi compacted again
// after the next read.
func piKeepRecentTokens(ctxSize int) int {
	if ctxSize >= llamaserve.CtxBalanced {
		return min(ctxSize/4, 20000)
	}
	return ctxSize / 8
}

func piMaxTokens(ctxSize int) int {
	if ctxSize/2 < 8192 {
		return ctxSize / 2
	}
	return 8192
}

func ensurePiSettings(path, modelName string, ctxSize int) error {
	settings := map[string]any{}
	data, err := os.ReadFile(path)
	// An empty file is what a drive pulled mid-write can leave; it is
	// written again like a missing one.
	if err == nil && len(bytes.TrimSpace(data)) == 0 {
		err = os.ErrNotExist
	}
	if err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("parse Pi settings: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	settingsMissing := os.IsNotExist(err)

	defaults := map[string]int{"reserveTokens": piReserveTokens(ctxSize), "keepRecentTokens": piKeepRecentTokens(ctxSize)}
	sidecarPath := filepath.Join(filepath.Dir(path), ".svalbard-compaction.json")
	owned, hasOwned, err := readPiCompactionOwnership(sidecarPath)
	if err != nil {
		return err
	}

	changed := settingsMissing
	writeSidecar := false
	compaction, ok := settings["compaction"].(map[string]any)
	if !ok {
		if _, exists := settings["compaction"]; !exists {
			compaction = map[string]any{}
			settings["compaction"] = compaction
			changed = true
		} else {
			compaction = nil
		}
	}
	if compaction != nil {
		var compactionChanged, ownershipChanged bool
		owned, compactionChanged, ownershipChanged = refreshPiCompaction(compaction, owned, hasOwned, defaults)
		changed = changed || compactionChanged
		writeSidecar = ownershipChanged
	}
	if strings.Contains(strings.ToLower(modelName), "qwen3.8") {
		modelLevels, ok := settings["modelThinkingLevels"].(map[string]any)
		if !ok {
			if _, exists := settings["modelThinkingLevels"]; !exists {
				modelLevels = map[string]any{}
				settings["modelThinkingLevels"] = modelLevels
				changed = true
			}
		}
		if modelLevels != nil {
			key := piProvider + "/" + modelName
			if _, ok := modelLevels[key]; !ok {
				modelLevels[key] = "medium"
				changed = true
			}
		}
	}
	if changed {
		if err := writeJSON(path, settings); err != nil {
			return err
		}
	}
	if writeSidecar {
		return writeJSON(sidecarPath, owned)
	}
	return nil
}

func readPiCompactionOwnership(path string) (map[string]int, bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var owned map[string]int
	if err := json.Unmarshal(data, &owned); err != nil {
		return nil, false, fmt.Errorf("parse Pi compaction ownership: %w", err)
	}
	return owned, true, nil
}

func refreshPiCompaction(compaction map[string]any, owned map[string]int, hasOwned bool, defaults map[string]int) (map[string]int, bool, bool) {
	if !hasOwned {
		owned = map[string]int{}
	}
	changed := false
	ownershipChanged := false
	for key, value := range defaults {
		current, exists := compaction[key]
		lastGenerated, ownedField := owned[key]
		switch {
		case !exists:
			compaction[key] = value
			owned[key] = value
			changed = true
			ownershipChanged = true
		case ownedField && piCompactionValueMatches(current, lastGenerated):
			if !piCompactionValueMatches(current, value) {
				compaction[key] = value
				changed = true
			}
			if lastGenerated != value {
				owned[key] = value
				ownershipChanged = true
			}
		case ownedField:
			delete(owned, key)
			ownershipChanged = true
		}
	}
	return owned, changed, ownershipChanged
}

func piCompactionValueMatches(value any, want int) bool {
	switch value := value.(type) {
	case float64:
		return value == float64(want)
	case int:
		return value == want
	default:
		return false
	}
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(data, '\n'), 0o644)
}

// pickContext is a package var so tests can skip the terminal picker.
var pickContext = contextpicker.Pick

// resolveLaunch decides what a launch starts before any process is: the model
// (the one named, else the drive's ai.default_model setting) and the context
// window (the ai.context setting, else the picker).
func resolveLaunch(stdout io.Writer, driveRoot, clientName, selectedModel string) (model string, ctxSize int, err error) {
	prefs := settings.OpenForAction(driveRoot, stdout)
	model, err = prefs.ResolveModel(stdout, selectedModel)
	if err != nil {
		return "", 0, err
	}
	ctxSize = llamaserve.ContextForModel(model, prefs.ContextSize(llamaserve.ContextForHost(), pickContext))
	if err := checkClientContext(clientName, ctxSize); err != nil {
		if saved := prefs.String(settings.KeyContext); saved != settings.Ask {
			// Nothing was picked at this launch, so say where the size came from.
			return "", 0, fmt.Errorf("%w (the size comes from the setting %s = %s; change it under Settings)", err, settings.KeyContext, saved)
		}
		return "", 0, err
	}
	return model, ctxSize, nil
}

func Run(ctx context.Context, stdout io.Writer, driveRoot, clientName, selectedModel string) error {
	clientBin, err := binary.Resolve(clientName, driveRoot)
	if err != nil {
		return fmt.Errorf("%s not found", clientName)
	}
	llamaBin, err := binary.Resolve("llama-server", driveRoot)
	if err != nil {
		return fmt.Errorf("llama-server not found")
	}
	model, ctxSize, err := resolveLaunch(stdout, driveRoot, clientName, selectedModel)
	if err != nil {
		return err
	}
	port, err := netutil.FindAvailablePort("127.0.0.1", 8082)
	if err != nil {
		return err
	}

	modelName := strings.TrimSuffix(filepath.Base(model), filepath.Ext(model))
	hostRoot := fmt.Sprintf("http://127.0.0.1:%d", port)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d/v1", port)
	logFile, logPath, err := openRuntimeLogFile(driveRoot, clientName, "llama-server.log")
	if err != nil {
		return err
	}
	defer logFile.Close()

	fmt.Fprintf(stdout, "Starting llama-server with %s (context %d)\n", modelName, ctxSize)
	fmt.Fprintf(stdout, "llama-server log: %s\n", logPath)
	llamaArgs := []string{"-m", model, "--jinja", "--host", "127.0.0.1", "--port", fmt.Sprintf("%d", port)}
	llamaArgs = append(llamaArgs, llamaserve.ExtraFlags(model, ctxSize)...)
	llamaCmd := exec.CommandContext(ctx, llamaBin, llamaArgs...)
	llamaCmd.Stdout = logFile
	llamaCmd.Stderr = logFile
	if err := llamaCmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	reaped := make(chan struct{})
	go func() {
		err := llamaCmd.Wait()
		exited <- fmt.Errorf("llama-server stopped (%v); see %s", err, logPath)
		close(reaped)
	}()
	defer func() {
		_ = llamaCmd.Process.Kill()
		<-reaped // waited for, so no zombie is left
	}()
	fmt.Fprintln(stdout, "Waiting for the model to load (Ctrl+C to stop)...")
	if err := netutil.WaitReady(ctx, hostRoot+"/health", exited); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Launching %s against %s\n", clientName, modelName)
	launchCfg, err := PrepareClientLaunchConfig(driveRoot, clientName, hostRoot, baseURL, modelName, ctxSize)
	if err != nil {
		return err
	}
	if launchCfg.WebSearchNote != "" {
		fmt.Fprintln(stdout, launchCfg.WebSearchNote)
	}
	clientCmd := exec.CommandContext(ctx, clientBin, launchCfg.Args...)
	clientCmd.Stdin = os.Stdin
	clientCmd.Stdout = os.Stdout
	clientCmd.Stderr = os.Stderr
	clientCmd.Env = append(os.Environ(), platform.EnvList(ClientEnvironment(baseURL, modelName))...)
	clientCmd.Env = append(clientCmd.Env, platform.EnvList(launchCfg.Env)...)
	clientCmd.Dir = driveRoot
	if workDir, err := os.Getwd(); err == nil && workDir != "" {
		clientCmd.Dir = workDir
	}
	return clientCmd.Run()
}

func ensureGooseStdioExtension(configPath, mcpBinary string, args []string) error {
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return err
	}

	content, err := os.ReadFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	updated := upsertGooseExtensionYAML(string(content), gooseExtensionBlock(mcpBinary, args))
	return atomicfile.Write(configPath, []byte(updated), 0o644)
}

func gooseExtensionBlock(mcpBinary string, args []string) string {
	var block strings.Builder
	fmt.Fprintf(&block, `  svalbard:
    enabled: true
    type: stdio
    name: svalbard
    cmd: %q
    args:
`, mcpBinary)
	for _, arg := range args {
		fmt.Fprintf(&block, "      - %q\n", arg)
	}
	block.WriteString("    timeout: 300\n")
	return block.String()
}

func upsertGooseExtensionYAML(existing, block string) string {
	block = strings.TrimRight(block, "\n")
	if strings.TrimSpace(existing) == "" {
		return "extensions:\n" + block + "\n"
	}

	lines := strings.Split(existing, "\n")
	extensionsIdx := -1
	for i, line := range lines {
		if line == "extensions:" {
			extensionsIdx = i
			break
		}
	}
	if extensionsIdx == -1 {
		existing = strings.TrimRight(existing, "\n")
		return existing + "\nextensions:\n" + block + "\n"
	}

	sectionEnd := len(lines)
	for i := extensionsIdx + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			sectionEnd = i
			break
		}
	}

	blockLines := strings.Split(block, "\n")
	svalbardIdx := -1
	for i := extensionsIdx + 1; i < sectionEnd; i++ {
		if lines[i] == "  svalbard:" {
			svalbardIdx = i
			break
		}
	}
	if svalbardIdx == -1 {
		merged := append([]string{}, lines[:sectionEnd]...)
		merged = append(merged, blockLines...)
		merged = append(merged, lines[sectionEnd:]...)
		return strings.TrimRight(strings.Join(merged, "\n"), "\n") + "\n"
	}

	svalbardEnd := sectionEnd
	for i := svalbardIdx + 1; i < sectionEnd; i++ {
		if isGooseExtensionKey(lines[i]) {
			svalbardEnd = i
			break
		}
	}

	merged := append([]string{}, lines[:svalbardIdx]...)
	merged = append(merged, blockLines...)
	merged = append(merged, lines[svalbardEnd:]...)
	return strings.TrimRight(strings.Join(merged, "\n"), "\n") + "\n"
}

func isGooseExtensionKey(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(line, "  ") &&
		!strings.HasPrefix(line, "    ") &&
		trimmed != "" &&
		!strings.HasPrefix(trimmed, "#")
}

func openRuntimeLogFile(driveRoot, clientName, filename string) (*os.File, string, error) {
	runtimeRoot := filepath.Join(driveRoot, ".svalbard", "runtime", clientName)
	if err := os.MkdirAll(runtimeRoot, 0o755); err != nil {
		return nil, "", err
	}
	path := filepath.Join(runtimeRoot, filename)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, "", err
	}
	return file, path, nil
}
