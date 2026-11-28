package cli

import (
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/pkronstrom/svalbard/host-cli/internal/configurator"
)

// newLaunchCommand opens the configurator page, starting its server unless
// one is already running for this user.
func newLaunchCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "launch [status|stop]",
		Short: "Open the vault configurator in your browser",
		Long: "Open a local web page that creates vaults and manages their contents.\n" +
			"The page's server keeps running after the terminal closes, so downloads continue;\n" +
			"\"svalbard launch stop\" ends it and cancels any running download.\n" +
			"With --foreground the server runs in this terminal instead, without the tray icon,\n" +
			"until Ctrl-C.",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: []string{"status", "stop"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if serve, _ := cmd.Flags().GetBool("serve"); serve {
				ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
				defer stop()
				return configurator.Serve(ctx)
			}
			if fg, _ := cmd.Flags().GetBool("foreground"); fg {
				ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
				defer stop()
				open := configurator.OpenBrowser
				if noOpen, _ := cmd.Flags().GetBool("no-open"); noOpen {
					open = nil
				}
				return configurator.ServeForeground(ctx, cmd.OutOrStdout(), open)
			}
			if noOpen, _ := cmd.Flags().GetBool("no-open"); noOpen {
				args = append(args, "--no-open")
			}
			return configurator.Launch(args, cmd.OutOrStdout(), configurator.OpenBrowser)
		},
	}
	cmd.Flags().Bool("no-open", false, "start or reuse the server and print its address without opening a browser")
	cmd.Flags().Bool("foreground", false, "run the server in this terminal without the tray icon; Ctrl-C stops it")
	cmd.Flags().Bool("serve", false, "run the server in this process (used by launch itself)")
	_ = cmd.Flags().MarkHidden("serve")
	return cmd
}
