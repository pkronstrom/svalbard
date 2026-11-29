package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/pkronstrom/svalbard/drive/internal/actions"
	"github.com/pkronstrom/svalbard/drive/internal/agent"
	"github.com/pkronstrom/svalbard/drive/internal/apps"
	"github.com/pkronstrom/svalbard/drive/internal/browse"
	"github.com/pkronstrom/svalbard/drive/internal/chat"
	"github.com/pkronstrom/svalbard/drive/internal/config"
	"github.com/pkronstrom/svalbard/drive/internal/embedded"
	"github.com/pkronstrom/svalbard/drive/internal/folder"
	"github.com/pkronstrom/svalbard/drive/internal/inspect"
	"github.com/pkronstrom/svalbard/drive/internal/mcp"
	"github.com/pkronstrom/svalbard/drive/internal/menu"
	"github.com/pkronstrom/svalbard/drive/internal/netutil"
	"github.com/pkronstrom/svalbard/drive/internal/openwebui"
	"github.com/pkronstrom/svalbard/drive/internal/search"
	"github.com/pkronstrom/svalbard/drive/internal/serveall"
	"github.com/pkronstrom/svalbard/drive/internal/settings"
	"github.com/pkronstrom/svalbard/drive/internal/share"
	"github.com/pkronstrom/svalbard/drive/internal/shell"
	"github.com/pkronstrom/svalbard/drive/internal/verify"
	"github.com/pkronstrom/svalbard/drive/internal/wiki"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "svalbard-drive: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && (os.Args[1] == "help" || os.Args[1] == "--help" || os.Args[1] == "-h") {
		driveRoot, err := resolveDriveRoot()
		if err != nil {
			return err
		}
		return printHelp(os.Stdout, driveRoot, os.Args[2:])
	}
	// MCP subcommand: intercept before config.Load() so it works without actions.json.
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		drive := ""
		sse := false
		streamable := false
		webSearch := false
		// --context is the client model's window in tokens, which the
		// drive's launchers pass; below the Balanced tier the server offers
		// less.
		var opts mcp.DriveOptions
		for i := 2; i < len(os.Args); i++ {
			switch os.Args[i] {
			case "--drive":
				if i+1 == len(os.Args) {
					return fmt.Errorf("--drive path required")
				}
				i++
				drive = os.Args[i]
			case "--context":
				if i+1 == len(os.Args) {
					return fmt.Errorf("--context needs a number of tokens")
				}
				i++
				size, err := strconv.Atoi(os.Args[i])
				if err != nil || size < 0 {
					return fmt.Errorf("--context needs a number of tokens, not %q", os.Args[i])
				}
				opts.Context = size
			case "--sse":
				sse = true
			case "--http":
				streamable = true
			case "--web-search":
				webSearch = true
			}
		}
		if drive == "" {
			drive = os.Getenv("DRIVE_ROOT")
		}
		if drive == "" {
			return fmt.Errorf("--drive path required")
		}
		if sse {
			return runMCPServe(drive, opts)
		}
		if streamable {
			return runMCPHTTP(drive, opts)
		}
		if webSearch {
			prefs := settings.OpenForAction(drive, os.Stderr)
			var err error
			opts.WebSearch, err = mcp.WebSearchForSettings(prefs)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Web search is off:", err)
			}
		}
		opts.Stdio = true
		return runMCP(drive, opts)
	}

	if len(os.Args) > 1 && os.Args[1] == "launch" {
		return runDesktop(os.Args[2:])
	}
	driveRoot, err := resolveDriveRoot()
	if err != nil {
		return err
	}
	// Settings subcommand: a fast path that needs neither actions.json nor the
	// menu, so scripts and other programs can read and change a value.
	if len(os.Args) > 1 && os.Args[1] == "settings" {
		return settings.Run(os.Stdout, os.Stderr, driveRoot, os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "web-search" {
		if len(os.Args) < 3 {
			return fmt.Errorf("usage: ./run web-search <query>")
		}
		prefs := settings.OpenForAction(driveRoot, os.Stderr)
		web, err := mcp.WebSearchForSettings(prefs)
		if err != nil {
			return err
		}
		if web == nil {
			return fmt.Errorf("web search is off. Enable Web search in Settings to send public queries to the provider")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		results, err := web.Query(ctx, strings.Join(os.Args[2:], " "), 3)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(results)
	}
	// Places subcommand: the Maps view's place search, for scripts and
	// agents. One place per line: name, kind and municipality, then latitude
	// and longitude.
	if len(os.Args) > 1 && os.Args[1] == "places" {
		return runPlaces(os.Stdout, driveRoot, os.Args[2:])
	}
	// Route subcommand: the Maps view's routes, from a terminal.
	if len(os.Args) > 1 && os.Args[1] == "route" {
		return runRoute(os.Stdout, driveRoot, os.Args[2:])
	}
	// Skills subcommand: the same fast path, for an agent that has a shell
	// and no MCP client.
	if len(os.Args) > 1 && os.Args[1] == "skills" {
		if strings.ContainsRune(os.Args[0], filepath.Separator) {
			skillsProgram = filepath.Join(driveRoot, "run")
		}
		return runSkills(os.Stdout, os.Stderr, driveRoot, os.Args[2:])
	}
	// html pack: the same fast path, for agents that build pages.
	if len(os.Args) > 1 && os.Args[1] == "html" {
		if strings.ContainsRune(os.Args[0], filepath.Separator) {
			skillsProgram = filepath.Join(driveRoot, "run")
		}
		return runHTML(context.Background(), os.Stdout, os.Stderr, driveRoot, os.Args[2:])
	}
	workDir, err := os.Getwd()
	if err != nil {
		workDir = driveRoot
	}

	cfg, err := config.Load(filepath.Join(driveRoot, ".svalbard", "actions.json"))
	if err != nil {
		return err
	}

	if len(os.Args) > 1 {
		if os.Args[1] == "web" {
			return runFrontpage(cfg, driveRoot, os.Args[2:])
		}
		// From the menu, the dashboard serves in the background and opens in
		// the browser, as the desktop app does, and the menu stays usable.
		if os.Args[1] == actions.NativeWebSubcommand {
			return runDesktop(os.Args[2:])
		}
		invocation, known, err := actions.DecodeNativeInvocation(os.Args[1:])
		if err != nil {
			return err
		}
		if known {
			return runNativeInvocation(invocation, driveRoot)
		}
		if item, ok := cfg.FindItemByAlias(os.Args[1]); ok {
			runner := actions.NewRunner(driveRoot, workDir)
			resolved, err := runner.Resolve(item.Action)
			if err != nil {
				return err
			}
			return runResolvedAction(resolved)
		}
		return fmt.Errorf("unknown command: %s", os.Args[1])
	}

	p := tea.NewProgram(menu.NewModel(cfg, driveRoot, workDir), tea.WithAltScreen())
	_, err = p.Run()
	return err
}

func runNativeInvocation(invocation actions.NativeInvocation, driveRoot string) error {
	switch invocation.ActionID {
	case "inspect":
		return inspect.Run(os.Stdout, driveRoot)
	case "verify":
		return verify.Run(os.Stdout, driveRoot)
	case "mcp-serve":
		return runMCPServe(driveRoot, mcp.DriveOptions{})
	}

	// SIGHUP is the terminal window being closed: the action stops as it
	// does on Ctrl+C, so its servers end and what they kept for the run
	// (the wiki's state folder and socket) is removed.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	switch invocation.ActionID {
	case "share":
		return share.Run(ctx, os.Stdout, driveRoot)
	case "browse":
		return browse.Run(ctx, os.Stdout, driveRoot, invocation.Args["zim"], nil)
	case "apps":
		return apps.Run(ctx, os.Stdout, driveRoot, invocation.Args["app"], invocation.Args["path"], nil)
	case "maps":
		// Maps open in the atlas, at its Maps view.
		return runDesktop([]string{"--at", "maps"})
	case "chat":
		return chat.Run(ctx, os.Stdout, driveRoot, invocation.Args["model"], nil)
	case "open-webui":
		return openwebui.Run(ctx, os.Stdout, driveRoot, invocation.Args["model"], nil)
	case "wiki":
		return wiki.Run(ctx, os.Stdout, driveRoot, nil)
	case "documents":
		return folder.Documents(ctx, os.Stdout, driveRoot, invocation.Args["path"], nil)
	case "workspace":
		return folder.Workspace(ctx, os.Stdout, driveRoot, nil)
	case "agent":
		return agent.Run(ctx, os.Stdout, driveRoot, invocation.Args["client"], invocation.Args["model"])
	case "serve-all":
		return serveall.Run(ctx, os.Stdout, driveRoot, invocation.Args["bind"])
	case "search":
		return search.Run(ctx, os.Stdin, os.Stdout, driveRoot, invocation.Args["query"], nil)
	case "embedded-shell":
		return embedded.Run(ctx, os.Stdout, driveRoot)
	case "activate-shell":
		return shell.Run(ctx, os.Stdout, driveRoot)
	default:
		return fmt.Errorf("unknown native action: %s", invocation.ActionID)
	}
}

func runResolvedAction(resolved actions.ResolvedAction) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runResolvedActionContext(ctx, resolved)
}

func runResolvedActionContext(ctx context.Context, resolved actions.ResolvedAction) error {
	err := runActionProcess(ctx, resolved.Cmd)
	switch resolved.Mode {
	case actions.ModeCaptureOutput:
		if resolved.Cmd.Stdout != nil {
			if buf, ok := resolved.Cmd.Stdout.(interface{ String() string }); ok {
				fmt.Fprint(os.Stdout, buf.String())
			}
		}
		if resolved.Cmd.Stderr != nil {
			if buf, ok := resolved.Cmd.Stderr.(interface{ String() string }); ok {
				fmt.Fprint(os.Stderr, buf.String())
			}
		}
		return err
	case actions.ModeExecProcess:
		return err
	default:
		return fmt.Errorf("unknown action mode: %d", resolved.Mode)
	}
}

// runActionProcess runs cmd in its own process group, so cancellation can reap
// everything it started. An action that reads the terminal also gets it: a
// separate group is otherwise a background job, stopped on its first read.
func runActionProcess(ctx context.Context, cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	holdsTerminal := false
	if stdin, ok := cmd.Stdin.(*os.File); ok && ownsTerminal(int(stdin.Fd())) {
		holdsTerminal = true
		cmd.SysProcAttr.Foreground = true
		cmd.SysProcAttr.Ctty = int(stdin.Fd())
		defer reclaimTerminal(int(stdin.Fd()))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		if !holdsTerminal {
			done <- cmd.Wait()
			return
		}
		err := waitHoldingTerminal(cmd.Process.Pid)
		_ = cmd.Wait() // already reaped; this only releases the command's pipes
		// Ctrl+C went to the action alone, so nothing else ends what it left behind.
		sweepGroup(cmd.Process.Pid)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		// The grace period is for the action itself; what outlives it is killed at once.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		reaped := false
		select {
		case <-done:
			reaped = true
		case <-time.After(2 * time.Second):
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
		if !reaped {
			<-done
		}
		return ctx.Err()
	}
}

// ownsTerminal reports whether fd is a terminal whose foreground group is this
// process's group. A runtime started as a background job must not take it.
func ownsTerminal(fd int) bool {
	if !term.IsTerminal(uintptr(fd)) {
		return false
	}
	foreground, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && foreground == syscall.Getpgrp()
}

// waitHoldingTerminal waits for an action that owns the terminal. Ctrl+Z would
// leave it stopped with the terminal, out of reach of Ctrl+C and of the calling
// shell, so a suspended action is continued at once.
func waitHoldingTerminal(pid int) error {
	for {
		var status syscall.WaitStatus
		_, err := syscall.Wait4(pid, &status, syscall.WUNTRACED, nil)
		switch {
		case err == syscall.EINTR:
		case err != nil:
			return err
		case status.Stopped():
			if status.StopSignal() == syscall.SIGTSTP {
				_ = syscall.Kill(-pid, syscall.SIGCONT)
			}
		case status.Exited() && status.ExitStatus() == 0:
			return nil
		case status.Exited():
			return fmt.Errorf("exit status %d", status.ExitStatus())
		default:
			return fmt.Errorf("signal: %v", status.Signal())
		}
	}
}

// sweepGroup ends whatever an exited action left running in its process group:
// SIGTERM, then SIGKILL for whatever is still there two seconds later.
func sweepGroup(pid int) {
	if syscall.Kill(-pid, syscall.SIGTERM) != nil {
		return
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(-pid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

// reclaimTerminal makes this process's group the terminal's foreground group
// again after an action held it.
func reclaimTerminal(fd int) {
	// Changing the foreground group from a background group raises SIGTTOU, and
	// an ignore cannot be undone, so it stays ignored. The runtime runs one
	// action and exits; revisit before running a second in the same process.
	signal.Ignore(syscall.SIGTTOU)
	_ = unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, syscall.Getpgrp())
}

func runMCPServe(driveRoot string, opts mcp.DriveOptions) error {
	srv := mcp.NewDriveServer(driveRoot, opts)
	defer srv.Close()

	port, err := netutil.FindAvailablePort("127.0.0.1", 8090)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	fmt.Fprintln(os.Stdout)
	fmt.Fprintf(os.Stdout, "MCP server (SSE) listening on http://%s/sse\n", addr)
	fmt.Fprintln(os.Stdout, "────────────────────────────────")
	fmt.Fprintln(os.Stdout, "Connect from any MCP client with:")
	fmt.Fprintf(os.Stdout, "  URL: http://%s/sse\n", addr)
	fmt.Fprintln(os.Stdout)
	fmt.Fprintln(os.Stdout, "Press Ctrl+C to stop.")
	fmt.Fprintln(os.Stdout)
	return srv.ServeSSE(addr)
}

func runMCPHTTP(driveRoot string, opts mcp.DriveOptions) error {
	srv := mcp.NewDriveServer(driveRoot, opts)
	defer srv.Close()

	listener, port, err := netutil.Listen("127.0.0.1", 8090)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(os.Stdout, "MCP server (Streamable HTTP) listening on http://127.0.0.1:%d%s\n", port, mcp.StreamableHTTPPath)
	return srv.ServeStreamableHTTP(ctx, listener)
}

func runMCP(driveRoot string, opts mcp.DriveOptions) error {
	srv := mcp.NewDriveServer(driveRoot, opts)
	defer srv.Close()
	return srv.ServeStdio()
}

func resolveDriveRoot() (string, error) {
	workDir, err := os.Getwd()
	exe, _ := os.Executable()
	if root := driveRootFor(os.Getenv("DRIVE_ROOT"), workDir, exe); root != "" {
		return root, nil
	}
	return workDir, err
}

// driveRootFor picks the drive a command runs on: the one the run script
// names in DRIVE_ROOT, else the working folder when that is a drive, else the
// drive the binary itself is on (<drive>/.svalbard/runtime/<platform>/), and
// failing all of these the working folder.
func driveRootFor(envRoot, workDir, exe string) string {
	isDrive := func(dir string) bool {
		info, err := os.Stat(filepath.Join(dir, ".svalbard"))
		return err == nil && info.IsDir()
	}
	if envRoot != "" {
		return envRoot
	}
	if workDir != "" && isDrive(workDir) {
		return workDir
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	runtimeDir := filepath.Dir(filepath.Dir(exe))
	if filepath.Base(runtimeDir) == "runtime" && filepath.Base(filepath.Dir(runtimeDir)) == ".svalbard" {
		if root := filepath.Dir(filepath.Dir(runtimeDir)); isDrive(root) {
			return root
		}
	}
	return workDir
}
