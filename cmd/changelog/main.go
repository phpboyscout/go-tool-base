package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes the command line and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	root := &cobra.Command{
		Use:           "changelog",
		Short:         "Generate changelogs from git history",
		SilenceErrors: true,
		Long:          "A pure-Go changelog generator that reads conventional commits from git history and produces CHANGELOG.md.",
	}

	root.AddCommand(newGenerateCmd())
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.Execute()
	if err == nil {
		return 0
	}

	_, _ = fmt.Fprintln(stderr, "Error:", err)

	for _, hint := range errors.Hints(err) {
		_, _ = fmt.Fprintln(stderr, hint)
	}

	return 1
}
