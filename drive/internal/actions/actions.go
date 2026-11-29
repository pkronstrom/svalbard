package actions

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/pkronstrom/svalbard/drive/internal/config"
)

type Mode int

const (
	ModeExecProcess Mode = iota
	ModeCaptureOutput
)

const (
	NativeInspectSubcommand  = "__native-inspect"
	NativeVerifySubcommand   = "__native-verify"
	NativeShareSubcommand    = "__native-share"
	NativeBrowseSubcommand   = "__native-browse"
	NativeAppsSubcommand     = "__native-apps"
	NativeMapsSubcommand     = "__native-maps"
	NativeChatSubcommand     = "__native-chat"
	NativeWebSubcommand      = "__native-web"
	NativeWebUISubcommand    = "__native-open-webui"
	NativeWikiSubcommand     = "__native-wiki"
	NativeDocsSubcommand     = "__native-documents"
	NativeSpaceSubcommand    = "__native-workspace"
	NativeAgentSubcommand    = "__native-agent"
	NativeServeAllSubcommand = "__native-serve-all"
	NativeSearchSubcommand   = "__native-search"
	NativeEmbeddedSubcommand = "__native-embedded-shell"
	NativeActivateSubcommand = "__native-activate-shell"
	NativeMCPSubcommand      = "__native-mcp-serve"
)

// NativeInvocation is the stable built-in action ID and its named arguments.
// Its positional representation is private to this package.
type NativeInvocation struct {
	ActionID string
	Args     map[string]string
}

type nativeArgument struct {
	name         string
	required     bool
	defaultValue string
}

type nativeActionSpec struct {
	actionID   string
	subcommand string
	args       []nativeArgument
}

var nativeActionSpecs = []nativeActionSpec{
	{actionID: "inspect", subcommand: NativeInspectSubcommand},
	{actionID: "verify", subcommand: NativeVerifySubcommand},
	{actionID: "share", subcommand: NativeShareSubcommand},
	{actionID: "browse", subcommand: NativeBrowseSubcommand, args: []nativeArgument{{name: "zim"}}},
	{actionID: "apps", subcommand: NativeAppsSubcommand, args: []nativeArgument{{name: "app", required: true}, {name: "path"}}},
	{actionID: "maps", subcommand: NativeMapsSubcommand},
	{actionID: "chat", subcommand: NativeChatSubcommand, args: []nativeArgument{{name: "model"}}},
	{actionID: "web", subcommand: NativeWebSubcommand},
	{actionID: "open-webui", subcommand: NativeWebUISubcommand, args: []nativeArgument{{name: "model"}}},
	{actionID: "wiki", subcommand: NativeWikiSubcommand},
	{actionID: "documents", subcommand: NativeDocsSubcommand, args: []nativeArgument{{name: "path", required: true}}},
	{actionID: "workspace", subcommand: NativeSpaceSubcommand},
	{actionID: "agent", subcommand: NativeAgentSubcommand, args: []nativeArgument{{name: "client", required: true}, {name: "model"}}},
	{actionID: "serve-all", subcommand: NativeServeAllSubcommand, args: []nativeArgument{{name: "bind", defaultValue: "127.0.0.1"}}},
	{actionID: "search", subcommand: NativeSearchSubcommand, args: []nativeArgument{{name: "query"}}},
	{actionID: "embedded-shell", subcommand: NativeEmbeddedSubcommand},
	{actionID: "activate-shell", subcommand: NativeActivateSubcommand},
	{actionID: "mcp-serve", subcommand: NativeMCPSubcommand},
}

// EncodeNativeInvocation converts a stable action ID and named arguments into
// the hidden native subcommand argv.
func EncodeNativeInvocation(invocation NativeInvocation) ([]string, error) {
	spec, ok := nativeActionByID(invocation.ActionID)
	if !ok {
		return nil, fmt.Errorf("unknown action: %s", invocation.ActionID)
	}
	for key := range invocation.Args {
		if !spec.hasArgument(key) {
			return nil, fmt.Errorf("unknown argument %q for action %q", key, invocation.ActionID)
		}
	}

	argv := make([]string, 1, len(spec.args)+1)
	argv[0] = spec.subcommand
	for _, argument := range spec.args {
		value := invocation.Args[argument.name]
		if value == "" {
			if argument.required {
				return nil, fmt.Errorf("%s required", argument.name)
			}
			continue
		}
		argv = append(argv, value)
	}
	return argv, nil
}

// DecodeNativeInvocation parses hidden native subcommand argv. known is false
// when argv does not name a native subcommand, allowing normal action aliases
// to continue through their existing dispatch path.
func DecodeNativeInvocation(argv []string) (invocation NativeInvocation, known bool, err error) {
	if len(argv) == 0 {
		return NativeInvocation{}, false, nil
	}
	spec, known := nativeActionBySubcommand(argv[0])
	if !known {
		if strings.HasPrefix(argv[0], "__native-") {
			return NativeInvocation{}, true, fmt.Errorf("unknown native subcommand: %s", argv[0])
		}
		return NativeInvocation{}, false, nil
	}
	if len(argv)-1 > len(spec.args) {
		return NativeInvocation{}, true, fmt.Errorf("too many arguments for %s", spec.subcommand)
	}

	args := make(map[string]string, len(spec.args))
	for index, argument := range spec.args {
		if index < len(argv)-1 {
			value := argv[index+1]
			if value == "" && argument.required {
				return NativeInvocation{}, true, fmt.Errorf("%s required", argument.name)
			}
			if value != "" {
				args[argument.name] = value
			}
			continue
		}
		if argument.required {
			return NativeInvocation{}, true, fmt.Errorf("%s required", argument.name)
		}
		if argument.defaultValue != "" {
			args[argument.name] = argument.defaultValue
		}
	}
	return NativeInvocation{ActionID: spec.actionID, Args: args}, true, nil
}

func nativeActionByID(actionID string) (nativeActionSpec, bool) {
	for _, spec := range nativeActionSpecs {
		if spec.actionID == actionID {
			return spec, true
		}
	}
	return nativeActionSpec{}, false
}

func nativeActionBySubcommand(subcommand string) (nativeActionSpec, bool) {
	for _, spec := range nativeActionSpecs {
		if spec.subcommand == subcommand {
			return spec, true
		}
	}
	return nativeActionSpec{}, false
}

func (spec nativeActionSpec) hasArgument(name string) bool {
	for _, argument := range spec.args {
		if argument.name == name {
			return true
		}
	}
	return false
}

type ResolvedAction struct {
	Mode Mode
	Cmd  *exec.Cmd
}

type Runner struct {
	driveRoot string
	workDir   string
}

// NewRunner builds a Runner rooted at driveRoot. An optional workDir overrides
// the working directory for exec actions; empty or omitted defaults to driveRoot.
func NewRunner(driveRoot string, workDir ...string) Runner {
	wd := driveRoot
	if len(workDir) > 0 && workDir[0] != "" {
		wd = workDir[0]
	}
	return Runner{driveRoot: driveRoot, workDir: wd}
}

func (r Runner) Resolve(action config.ActionSpec) (ResolvedAction, error) {
	switch action.Type {
	case "", "builtin":
		builtin, err := action.DecodeBuiltin()
		if err != nil {
			return ResolvedAction{}, err
		}
		return r.resolveBuiltinAction(builtin.Name, builtin.Args)
	default:
		return ResolvedAction{}, fmt.Errorf("unknown action type: %s", action.Type)
	}
}

func (r Runner) resolveBuiltinAction(actionID string, args map[string]string) (ResolvedAction, error) {
	return r.resolveNativeAction(NativeInvocation{ActionID: actionID, Args: args})
}

func shouldCaptureNativeAction(actionID string) bool {
	switch actionID {
	case "inspect", "verify":
		return true
	default:
		return false
	}
}

func (r Runner) resolveNativeAction(invocation NativeInvocation) (ResolvedAction, error) {
	argv, err := EncodeNativeInvocation(invocation)
	if err != nil {
		return ResolvedAction{}, err
	}
	bin, err := os.Executable()
	if err != nil {
		return ResolvedAction{}, err
	}

	cmd := exec.Command(bin, argv...)
	cmd.Dir = r.workDir
	cmd.Env = append(os.Environ(), "DRIVE_ROOT="+r.driveRoot)
	if shouldCaptureNativeAction(invocation.ActionID) {
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		return ResolvedAction{
			Mode: ModeCaptureOutput,
			Cmd:  cmd,
		}, nil
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return ResolvedAction{
		Mode: ModeExecProcess,
		Cmd:  cmd,
	}, nil
}
