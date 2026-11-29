package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/pkronstrom/svalbard/host/cli/internal/buildinfo"
	"github.com/pkronstrom/svalbard/host/cli/internal/catalog"
	"github.com/pkronstrom/svalbard/host/cli/internal/commands"
	"github.com/pkronstrom/svalbard/host/cli/internal/index"
	"github.com/pkronstrom/svalbard/host/cli/internal/manifest"
	"github.com/pkronstrom/svalbard/host/cli/internal/toolkit"
	hosttui "github.com/pkronstrom/svalbard/host/tui"
	"github.com/pkronstrom/svalbard/lib/bintree"
	"github.com/pkronstrom/svalbard/lib/tui"
	"github.com/spf13/cobra"
)

// Version is the release this binary was built from, stamped by the release
// workflow with -ldflags "-X .../internal/cli.Version=<version>".
var Version = "dev"

// NewRootCommand returns the top-level svalbard CLI command with all
// hard-reset subcommands registered.
func NewRootCommand() *cobra.Command {
	buildinfo.Version = Version
	root := &cobra.Command{
		Use:     "svalbard",
		Short:   "Provision and reconcile offline knowledge vaults",
		Version: Version,
		// main prints the error once; a failed command is not a usage mistake.
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			// No subcommand → launch interactive TUI dashboard
			vaultFlag, _ := cmd.Flags().GetString("vault")
			config, err := buildWizardConfig("", cmd.ErrOrStderr())
			if err != nil {
				// Degrade gracefully — launch TUI without wizard data
				return hosttui.RunInteractive(vaultFlag, nil, nil)
			}
			deps := buildDashboardDeps(vaultFlag, &config)
			return hosttui.RunInteractive(vaultFlag, &config, deps)
		},
	}

	root.SetVersionTemplate("svalbard {{.Version}}\n")
	root.PersistentFlags().String("vault", "", "path to vault root (default: auto-detect from cwd)")

	addCmd := &cobra.Command{
		Use:   "add <item|preset...>",
		Short: "Add items (or every item of a preset/pack) to the desired state",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			ids, err := commands.ExpandItemRefs(cat, args)
			if err != nil {
				return err
			}
			var before, requested int
			m, err := commands.EditDesired(cmd.Context(), vaultRoot, func(m *manifest.Manifest) error {
				// An item this vault already holds can be selected again even after
				// the catalog dropped it; that is how a removal is taken back.
				unknown := slices.DeleteFunc(commands.UnknownItems(cat, ids), func(id string) bool {
					return slices.ContainsFunc(m.Realized.Entries, func(e manifest.RealizedEntry) bool { return e.ID == id })
				})
				if len(unknown) > 0 {
					return fmt.Errorf("not in the catalog: %s; run \"svalbard catalog\" to list ids", strings.Join(unknown, ", "))
				}
				deps, missing := commands.RequiredDependencies(cat, ids)
				if len(missing) > 0 {
					return fmt.Errorf("missing catalog recipes: %s", strings.Join(missing, ", "))
				}
				before = len(m.Desired.Items)
				if err := commands.AddItems(m, ids); err != nil {
					return err
				}
				requested = len(m.Desired.Items)
				if err := commands.AddItems(m, deps); err != nil {
					return err
				}
				if len(m.Desired.Items) == before {
					return commands.ErrNoChange
				}
				return nil
			})
			if errors.Is(err, commands.ErrNoChange) {
				fmt.Fprintln(cmd.OutOrStdout(), "Already selected; nothing added")
				return nil
			}
			if err != nil {
				return err
			}
			added := m.Desired.Items[before:]
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Added %d item(s) to desired state (%s)\n", len(added), sizeOf(cat, added, m.Desired.Options.HostPlatforms))
			if required := m.Desired.Items[requested:]; len(required) > 0 {
				fmt.Fprintf(out, "Includes required: %s\n", strings.Join(required, ", "))
			}
			printSuggestions(out, cat, m.Desired.Items, added)
			fmt.Fprintf(out, "Run %q to download\n", applyCommand(vaultFlag))
			for _, warning := range commands.DrafterWarnings(cat, m.Desired.Items) {
				fmt.Fprintln(cmd.ErrOrStderr(), warning)
			}
			return nil
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <item|preset...>",
		Short: "Remove items (or every item of a preset/pack) from the desired state",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			ids, err := commands.ExpandItemRefs(cat, args)
			if err != nil {
				return err
			}
			var withdrawn []string
			var removed int
			m, err := commands.EditDesired(cmd.Context(), vaultRoot, func(m *manifest.Manifest) error {
				withdrawn = commands.BuildStatus(cat, *m).Withdrawn
				before := len(m.Desired.Items)
				if err := commands.RemoveItems(m, ids); err != nil {
					return err
				}
				removed = before - len(m.Desired.Items)
				if removed == 0 {
					return fmt.Errorf("none of %s is selected in this vault; run \"svalbard status\"", strings.Join(args, ", "))
				}
				return nil
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Removed %d item(s) from desired state\n", removed)
			if required := commands.StillRequired(cat, m.Desired.Items, ids); len(required) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: selected items still need %s\n", strings.Join(required, ", "))
			}
			for _, id := range ids {
				if slices.Contains(withdrawn, id) {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s is no longer in the catalog; once apply deletes it, it cannot be downloaded again (\"svalbard add %s\" before applying keeps it)\n", id, id)
				}
			}
			fmt.Fprintf(out, "Run %q to update the vault\n", applyCommand(vaultFlag))
			return nil
		},
	}

	planCmd := &cobra.Command{
		Use:   "plan",
		Short: "Show reconciliation plan between desired and realized state",
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			mPath := filepath.Join(vaultRoot, "manifest.yaml")
			m, err := manifest.Load(mPath)
			if err != nil {
				return err
			}
			cat, err := commands.LoadVaultCatalog(cmd.ErrOrStderr(), vaultRoot)
			if err != nil {
				return err
			}
			detail := commands.DescribeVaultPlan(vaultRoot, cat, m)
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return writeJSON(cmd.OutOrStdout(), detail)
			}
			if err := commands.WritePlanDetail(cmd.OutOrStdout(), detail); err != nil {
				return err
			}
			_, documents := commands.BuildPlan(m, cat)
			commands.WriteDocumentPlans(cmd.OutOrStdout(), documents)
			commands.WritePlanNext(cmd.OutOrStdout(), detail)
			return nil
		},
	}
	planCmd.Flags().Bool("json", false, "print the plan as JSON")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show vault state — desired, realized, and pending items",
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			mPath := filepath.Join(vaultRoot, "manifest.yaml")
			m, err := manifest.Load(mPath)
			if err != nil {
				return err
			}
			cat, err := commands.LoadVaultCatalog(cmd.ErrOrStderr(), vaultRoot)
			if err != nil {
				return err
			}
			report := commands.BuildStatus(cat, m)
			if usage, err := commands.MeasureVault(vaultRoot); err == nil {
				report.Usage = &usage
			}
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return writeJSON(cmd.OutOrStdout(), report)
			}
			return commands.WriteStatusReport(cmd.OutOrStdout(), report, m)
		},
	}
	statusCmd.Flags().Bool("json", false, "print the status as JSON")

	applyCmd := &cobra.Command{
		Use:   "apply",
		Short: "Execute reconciliation plan and update realized state",
		RunE: func(cmd *cobra.Command, args []string) error {
			videos, err := videoOptions(cmd)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			cat, err := commands.LoadVaultCatalog(cmd.ErrOrStderr(), vaultRoot)
			if err != nil {
				return err
			}
			commands.WriteVaultDocumentNotes(cmd.ErrOrStderr(), vaultRoot, cat)
			if m, err := manifest.Load(filepath.Join(vaultRoot, "manifest.yaml")); err == nil {
				commands.WriteSkipped(cmd.ErrOrStderr(), cat, m)
			}
			if err := commands.ApplyAndIndex(ctx, vaultRoot, cat, applyLines(cmd.OutOrStdout()), commands.IndexReport{Out: cmd.OutOrStdout(), Videos: videos}); err != nil {
				return err
			}
			commands.WriteLauncherUpdateHint(cmd.OutOrStdout(), vaultRoot, cat)
			return nil
		},
	}
	addVideoOptions(applyCmd)

	indexCmd := &cobra.Command{
		Use:   "index",
		Short: "Build the search index from ZIM files and documents in the vault",
		RunE: func(cmd *cobra.Command, args []string) error {
			videos, err := videoOptions(cmd)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if plan, _ := cmd.Flags().GetBool("plan"); plan {
				cat, err := commands.LoadVaultCatalog(cmd.ErrOrStderr(), vaultRoot)
				if err != nil {
					return err
				}
				return commands.WriteIndexPlan(ctx, out, vaultRoot, cat)
			}
			selectors, _ := cmd.Flags().GetStringArray("source")
			model, _ := cmd.Flags().GetString("model")
			keywordProgress := func(p index.IndexProgress) {
				if p.Status != "skip" {
					fmt.Fprintf(out, "%s: %s\n", p.File, p.Detail)
				}
			}
			switch kind, _ := cmd.Flags().GetString("type"); kind {
			case "keyword":
				if len(selectors) > 0 || model != "" {
					return fmt.Errorf("--source and --model require --type semantic")
				}
				if videos.Enabled() {
					return index.RunConfiguredIndexWithVideos(ctx, vaultRoot, "keyword", out, keywordProgress, nil, videos)
				}
				return index.IndexVaultContext(ctx, vaultRoot, false, out, keywordProgress)
			case "semantic":
				if videos.Enabled() {
					return fmt.Errorf("--video-index requires keyword or full indexing")
				}
				progress := func(p index.SemanticProgress) {
					if p.Status == "starting" || p.Status == "done" {
						if p.File != "" {
							fmt.Fprintf(out, "%s: ", p.File)
						}
						fmt.Fprintln(out, p.Detail)
					}
				}
				return index.IndexSemanticSelected(ctx, vaultRoot, false, out, progress, selectors, model)
			case "full":
				if len(selectors) > 0 || model != "" {
					return fmt.Errorf("--source and --model require --type semantic")
				}
				return index.RunConfiguredIndexWithVideos(ctx, vaultRoot, "full", out, keywordProgress, nil, videos)
			default:
				return fmt.Errorf("unknown index type %q; use keyword, semantic or full", kind)
			}
		},
	}
	indexCmd.Flags().String("type", "keyword", "what to build: keyword, semantic (needs an embedding model on the vault) or full (both)")
	indexCmd.Flags().StringArray("source", nil, "indexed filename or directory prefix ending in / to embed (repeatable)")
	indexCmd.Flags().String("model", "", "embedding GGUF filename under models/embed/")
	indexCmd.Flags().Bool("plan", false, "say what meaning search and video speech would index, and how long it takes here; builds nothing")
	addVideoOptions(indexCmd)

	root.AddCommand(
		newInitCommand(),
		addCmd,
		removeCmd,
		planCmd,
		applyCmd,
		statusCmd,
		newImportCommand(),
		newZimCommand(),
		newPresetCommand(),
		newCatalogCommand(),
		newUpdateCommand(),
		newSkillCommand(),
		indexCmd,
		newLaunchCommand(),
	)

	return root
}

func newInitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init [path]",
		Short: "Create a vault: the guided wizard, or directly with --preset",
		Long: "Without flags, opens the guided setup wizard.\n\n" +
			"With --preset or --add, creates the vault at <path> without the wizard: the\n" +
			"preset's items, plus --add, minus --remove, plus the dependencies they need.",
		Example: "  svalbard init /Volumes/STICK --preset default-64 --apply\n" +
			"  svalbard init ./vault --preset default-32 --add ai/harnesses --remove ifixit --platform all",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			presetFlag, _ := cmd.Flags().GetString("preset")
			addFlag, _ := cmd.Flags().GetStringSlice("add")
			if presetFlag != "" || len(addFlag) > 0 {
				return initWithoutWizard(cmd, args, presetFlag, addFlag)
			}
			for _, name := range []string{"remove", "platform", "apply"} {
				if cmd.Flags().Changed(name) {
					return fmt.Errorf("--%s needs --preset or --add", name)
				}
			}

			prefill := ""
			if len(args) > 0 {
				abs, err := filepath.Abs(args[0])
				if err != nil {
					return fmt.Errorf("resolving path: %w", err)
				}
				prefill = abs
			}

			config, err := buildWizardConfig(prefill, cmd.ErrOrStderr())
			if err != nil {
				return fmt.Errorf("preparing wizard: %w", err)
			}
			deps := buildDashboardDeps("", &config)
			return hosttui.RunInitWizard(config, deps)
		},
	}

	cmd.Flags().String("preset", "", "preset to start from (see \"svalbard preset list\")")
	cmd.Flags().StringSlice("add", nil, "recipe ids, packs or presets to add")
	cmd.Flags().StringSlice("remove", nil, "recipe ids, packs or presets to leave out")
	cmd.Flags().StringSlice("platform", nil, "platforms the vault runs on, or \"all\" (default: this computer's)")
	cmd.Flags().Bool("apply", false, "download the content and build the search index right away")

	return cmd
}

// printSuggestions prints the tools and companions that go with the added
// items and that desired does not hold yet.
func printSuggestions(out io.Writer, cat *catalog.Catalog, desired, added []string) {
	for _, s := range commands.Suggestions(cat, desired, added) {
		label := "Goes with"
		if s.Kind == "opens" {
			label = "Also opens this"
		}
		fmt.Fprintf(out, "%s: %s (svalbard add %s)\n", label, s.ID, s.ID)
	}
}

// initWithoutWizard creates a vault from flags, with the same result the
// wizard produces for the same choices.
func initWithoutWizard(cmd *cobra.Command, args []string, presetName string, add []string) error {
	if len(args) == 0 {
		return fmt.Errorf("init --preset needs the vault path: svalbard init <path> --preset <name>")
	}
	path, err := filepath.Abs(args[0])
	if err != nil {
		return fmt.Errorf("resolving path: %w", err)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return fmt.Errorf("parent directory does not exist: %s", filepath.Dir(path))
	}

	platforms, _ := cmd.Flags().GetStringSlice("platform")
	supported := toolkit.SupportedPlatforms()
	switch {
	case len(platforms) == 0:
		platforms = []string{bintree.Platform()}
	case len(platforms) == 1 && platforms[0] == "all":
		platforms = supported
	default:
		for _, p := range platforms {
			if !slices.Contains(supported, p) {
				return fmt.Errorf("unknown platform %q; use %s or all", p, strings.Join(supported, ", "))
			}
		}
	}

	cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	remove, _ := cmd.Flags().GetStringSlice("remove")
	ids, region, err := commands.ResolveInitSelection(cat, presetName, add, remove)
	if err != nil {
		return err
	}
	if err := commands.InitVaultWithOptions(cmd.Context(), path, ids, presetName, region, platforms); err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Created vault at %s: %d items, %s, for %s\n", path, len(ids),
		sizeOf(cat, ids, platforms), strings.Join(platforms, ", "))
	if cluster, err := commands.ClusterSize(path); err == nil {
		commands.WriteClusterWarning(cmd.ErrOrStderr(), commands.EstimateSpace(cat, ids, platforms, cluster))
	}
	if addedIDs, err := commands.ExpandItemRefs(cat, add); err == nil {
		printSuggestions(out, cat, ids, addedIDs)
	}
	if runApply, _ := cmd.Flags().GetBool("apply"); !runApply {
		fmt.Fprintf(out, "Run \"svalbard apply --vault %s\" to download\n", path)
		return nil
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return commands.ApplyAndIndex(ctx, path, cat, applyLines(out), commands.IndexReport{Out: out})
}

// newUpdateCommand reacquires installed items from their current recipes.
func newUpdateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update [item...]",
		Short: "Update installed items whose recipe changed since they were installed",
		Long: "Without arguments, lists the installed items that have an update available.\n" +
			"With item ids, or --all for every item with an update, acquires them again.\n\n" +
			"Each installed copy is kept until its new one is in place and restored if the\n" +
			"download or build fails. Items the catalog no longer has cannot be updated and\n" +
			"stay on the vault. \"svalbard apply\" never updates installed items.\n\n" +
			"An item installed before versions were recorded reads as unknown. If you trust\n" +
			"that it matches today's recipe, --mark-current records that without downloading.",
		Example: "  svalbard update\n  svalbard update --all\n  svalbard update wikipedia-en-100 ifixit\n  svalbard update wikipedia-en-maxi --replace",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			m, err := manifest.Load(filepath.Join(vaultRoot, "manifest.yaml"))
			if err != nil {
				return err
			}
			cat, err := commands.LoadVaultCatalog(cmd.ErrOrStderr(), vaultRoot)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			all, _ := cmd.Flags().GetBool("all")
			replace, _ := cmd.Flags().GetBool("replace")
			available := commands.AvailableUpdates(cat, m)

			if mark, _ := cmd.Flags().GetBool("mark-current"); mark {
				if all || replace {
					return fmt.Errorf("--mark-current downloads nothing, so it takes neither --all nor --replace; without item ids it marks every item of unknown version")
				}
				marked, differing, err := commands.MarkCurrent(cmd.Context(), vaultRoot, cat, args)
				if err != nil {
					return err
				}
				if len(marked) > 0 {
					fmt.Fprintf(out, "Marked %d item(s) as current without downloading: %s\n", len(marked), strings.Join(marked, ", "))
				} else if len(differing) == 0 {
					fmt.Fprintln(out, "No items of unknown version")
				}
				if len(differing) > 0 {
					fmt.Fprintf(out, "Left as unknown, the installed file is not the one the recipe pins: %s. \"svalbard update %s\" downloads it.\n", strings.Join(differing, ", "), strings.Join(differing, " "))
				}
				return nil
			}

			if len(args) == 0 && !all {
				if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
					return writeJSON(out, available)
				}
				for _, item := range available {
					fmt.Fprintf(out, "  %s  %s  %s\n", item.ID, tui.FormatSize(item.SizeGB), item.Description)
				}
				if len(available) > 0 {
					fmt.Fprintf(out, "\n%d update(s) available. Run \"svalbard update --all\", or name the items to update.\n", len(available))
				} else {
					fmt.Fprintln(out, "No updates available")
				}
				report := commands.BuildStatus(cat, m)
				if len(report.Unknown) > 0 {
					fmt.Fprintf(out, "%d item(s) of unknown version; \"svalbard update --mark-current\" records them as current without downloading.\n", len(report.Unknown))
				}
				if len(report.Withdrawn) > 0 {
					fmt.Fprintf(out, "No longer in the catalog, kept on this vault: %s\n", strings.Join(report.Withdrawn, ", "))
				}
				return nil
			}
			ids := args
			if all {
				if len(args) > 0 {
					return fmt.Errorf("give item ids or --all, not both")
				}
				for _, item := range available {
					ids = append(ids, item.ID)
				}
				if len(ids) == 0 {
					fmt.Fprintln(out, "No updates available")
					return nil
				}
			}
			return commands.UpdateAndIndex(ctx, vaultRoot, cat, ids, replace, applyLines(out), commands.IndexReport{Out: out})
		},
	}
	cmd.Flags().Bool("all", false, "update every item that has an update available")
	cmd.Flags().Bool("replace", false, "delete each installed copy before downloading its update (for vaults without room for both)")
	cmd.Flags().Bool("mark-current", false, "record items of unknown version (the ids given, or all of them) as current without downloading")
	cmd.Flags().Bool("json", false, "print the available updates as JSON")
	return cmd
}

// newCatalogCommand lists the recipes a vault can hold, the CLI counterpart
// of the TUI browse screen.
func newCatalogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "catalog [words...]",
		Short: "List the items a vault can hold, optionally filtered by words",
		Long: "Lists recipe ids with type, size, the packs that include them and a description.\n" +
			"Every word given must appear in one of those fields.",
		Example: "  svalbard catalog\n  svalbard catalog wikipedia en\n  svalbard catalog --json map",
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			entries := commands.CatalogEntries(cat, vaultPlatforms(cmd), strings.Join(args, " "))
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return writeJSON(cmd.OutOrStdout(), entries)
			}
			if len(entries) == 0 {
				return fmt.Errorf("no catalog item matches %q", strings.Join(args, " "))
			}
			if err := commands.WriteCatalog(cmd.OutOrStdout(), entries); err != nil {
				return err
			}
			if len(args) == 1 {
				if _, ok := cat.RecipeByID(args[0]); ok {
					for _, line := range commands.RelationLines(cat, args[0]) {
						fmt.Fprintln(cmd.OutOrStdout(), "  "+args[0]+": "+line)
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "print the items as JSON")
	return cmd
}

func newImportCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <input>",
		Short: "Import a local file into the vault library",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			addFlag, _ := cmd.Flags().GetBool("add")
			nameFlag, _ := cmd.Flags().GetString("name")

			source, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("resolving source path: %w", err)
			}

			id, err := commands.ImportAndMaybeAdd(cmd.Context(), vaultRoot, source, nameFlag, addFlag, vaultRoot)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Imported %s\n", id)
			return nil
		},
	}

	cmd.Flags().Bool("add", false, "also add the imported item to the desired state")
	cmd.Flags().String("name", "", "override the output name (used to derive the local: id)")

	return cmd
}

func newZimCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "zim <url>",
		Short: "Crawl a website into a ZIM on the vault (runs the zimit container, needs Docker)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vaultFlag, _ := cmd.Flags().GetString("vault")
			vaultRoot, err := ResolveVaultRoot(vaultFlag)
			if err != nil {
				return err
			}
			nameFlag, _ := cmd.Flags().GetString("name")
			videosFlag, _ := cmd.Flags().GetBool("videos")
			qualityFlag, _ := cmd.Flags().GetString("quality")

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Crawling %s — this can take a while\n", args[0])
			opts := commands.ZimOptions{Name: nameFlag, Videos: videosFlag, Quality: qualityFlag}
			id, err := commands.BuildZim(cmd.Context(), vaultRoot, args[0], opts, func(step string) {
				fmt.Fprintf(out, "  %s\n", step)
			})
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Built %s.zim and added %q to the vault\n", id, id)
			return nil
		},
	}

	cmd.Flags().String("name", "", "item id / output name (default: derived from the URL host)")
	cmd.Flags().Bool("videos", false, "download embedded YouTube videos and rewrite them to play offline")
	cmd.Flags().String("quality", "480p", "max video height when --videos is set")

	return cmd
}

func newPresetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "preset",
		Short: "Manage presets",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List available presets and packs",
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return writeJSON(cmd.OutOrStdout(), commands.PresetSummaries(cat, vaultPlatforms(cmd)))
			}
			return commands.WritePresetList(cmd.OutOrStdout(), cat)
		},
	}
	listCmd.Flags().Bool("json", false, "print presets with kind, region, size and description as JSON")
	cmd.AddCommand(listCmd)

	showCmd := &cobra.Command{
		Use:   "show <name>",
		Short: "List the items a preset or pack contains",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			entries, err := commands.PresetEntries(cat, vaultPlatforms(cmd), args[0])
			if err != nil {
				return err
			}
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				return writeJSON(cmd.OutOrStdout(), entries)
			}
			return commands.WriteCatalog(cmd.OutOrStdout(), entries)
		},
	}
	showCmd.Flags().Bool("json", false, "print the items as JSON")
	cmd.AddCommand(showCmd)

	copyCmd := &cobra.Command{
		Use:   "copy <source> <target>",
		Short: "Start a user preset that extends <source>",
		Long: "Writes a preset file that extends <source>. A bare <target> name is written to\n" +
			"the user preset dir (~/.config/svalbard/presets/<target>.yaml); a path is used as is.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := commands.LoadCatalog(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			target, err := commands.PresetTargetPath(args[1])
			if err != nil {
				return err
			}
			flatten, _ := cmd.Flags().GetBool("flatten")
			if err := commands.CopyPreset(cat, args[0], target, flatten); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Copied preset %q to %s\n", args[0], target)
			return nil
		},
	}
	copyCmd.Flags().Bool("flatten", false, "write the fully resolved source list instead of an extends stub")
	cmd.AddCommand(copyCmd)

	return cmd
}
