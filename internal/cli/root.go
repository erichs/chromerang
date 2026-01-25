package cli

import (
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "chromerang",
	Short: "Local Chrome history search with hybrid ranking",
	Long: `Chromerang is a high-performance daemon that indexes Google Chrome history
and page content to provide just-in-time local search using a hybrid ranking
model combining FTS5, vector similarity, and frecency.`,
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.AddCommand(searchCmd)
	rootCmd.AddCommand(pruneCmd)
	rootCmd.AddCommand(daemonCmd)
	rootCmd.AddCommand(statsCmd)
}
