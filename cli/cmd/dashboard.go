package cmd

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/dell/storage-performance-tool/cli/internal/dashboard/server"
	"github.com/spf13/cobra"
)

var runDashboard = server.Run

func newDashboardCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dashboard",
		Short: "Open the web dashboard",
		Long: `Start the web dashboard on localhost and open it in your browser.
Keep the terminal open. Press Ctrl+C to stop the dashboard and any active run.
For SSH access, forward the dashboard port to your local machine.

The port defaults to DASHBOARD_PORT or 8000. Use --port to override it.
Use --no-browser on servers without a desktop. Use --config to load
deployment branding and workload limits (default DASHBOARD_CONFIG).

--terminal (or DASHBOARD_TERMINAL=1) adds a browser panel that shows the
dashboard run's spt TUI when a run is in progress, or a standalone spt
TUI otherwise. It is off by default. The panel can type into that TUI, so
leave it off unless you trust everyone who can open the dashboard. It
stays on 127.0.0.1. Hiding the panel leaves a dashboard run running.`,
		Example: `  spt dashboard
  spt dashboard --port 9000
  spt dashboard --no-browser
  spt dashboard --config dashboard.json
  spt dashboard --no-browser --terminal`,
		Args:              cobra.NoArgs,
		PersistentPreRunE: rootCmd.PersistentPreRunE,
		RunE:              startDashboard,
	}
	cmd.Flags().Int("port", 8000, "Local port (overrides DASHBOARD_PORT; 0 selects a free port)")
	cmd.Flags().Bool("no-browser", false, "Do not open a browser")
	cmd.Flags().String("config", "", "Path to dashboard settings JSON (overrides DASHBOARD_CONFIG)")
	cmd.Flags().Bool("terminal", false, "Attach the real spt TUI inside the dashboard (off unless set or DASHBOARD_TERMINAL=1)")
	return cmd
}

func init() {
	rootCmd.AddCommand(newDashboardCommand())
}

func startDashboard(cmd *cobra.Command, _ []string) error {
	port := ""
	if cmd.Flags().Changed("port") {
		value, err := cmd.Flags().GetInt("port")
		if err != nil {
			return err
		}
		port = strconv.Itoa(value)
	}
	noBrowser, err := cmd.Flags().GetBool("no-browser")
	if err != nil {
		return err
	}
	configFile, err := cmd.Flags().GetString("config")
	if err != nil {
		return err
	}
	terminalFlag, err := cmd.Flags().GetBool("terminal")
	if err != nil {
		return err
	}
	terminal := server.TerminalOptIn(cmd.Flags().Changed("terminal"), terminalFlag, os.Getenv("DASHBOARD_TERMINAL"))
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	return runDashboard(cmd.Context(), server.Options{
		SPTBinary: executable, WorkDir: workDir,
		StateDir: filepath.Join(configDir, "spt", "dashboard"),
		Port:     port, ConfigFile: configFile,
		Output: cmd.OutOrStdout(), OpenBrowser: !noBrowser,
		Terminal: terminal,
	})
}
