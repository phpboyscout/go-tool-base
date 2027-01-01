package main

import (
	"fmt"
	"os"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/changelog"
	"gitlab.com/phpboyscout/go/errors"
)

const filePerm = 0o600

func newGenerateCmd() *cobra.Command {
	var (
		output     string
		sinceTag   string
		releases   int
		includeAll bool
	)

	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Generate a changelog from git history",
		Long: `Generate a CHANGELOG.md from conventional commits in the git history.

Reads the repository at the current directory, resolves version tags,
parses conventional commit messages, and outputs grouped markdown.

If --output is specified and the file already exists, only missing
releases are appended. Manually edited content is preserved.

Outside a git repository, such as in a source archive, it warns and
succeeds. Any other failure exits non-zero.`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var opts []changelog.GenerateOption

			if sinceTag != "" {
				opts = append(opts, changelog.WithSinceTag(sinceTag))
			}

			if releases > 0 {
				opts = append(opts, changelog.WithMaxReleases(releases))
			}

			if includeAll {
				opts = append(opts, changelog.WithIncludeAll())
			}

			result, err := changelog.GenerateFromRepo(".", opts...)
			if errors.Is(err, git.ErrRepositoryNotExists) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: changelog generation skipped: %v\n", err)

				return nil
			}

			if err != nil {
				return explain(err)
			}

			if output == "" {
				_, _ = fmt.Fprint(cmd.OutOrStdout(), result)

				return nil
			}

			if err := os.WriteFile(output, []byte(result), filePerm); err != nil {
				return errors.Wrap(err, "writing the changelog")
			}

			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Changelog written to %s\n", output)

			return nil
		},
	}

	cmd.Flags().StringVarP(&output, "output", "o", "", "Write changelog to file instead of stdout")
	cmd.Flags().StringVar(&sinceTag, "since", "", "Generate only for releases after this tag")
	cmd.Flags().IntVar(&releases, "releases", 0, "Limit to N most recent releases (0 = all)")
	cmd.Flags().BoolVar(&includeAll, "include-all", false, "Include non-conventional commits under Other")

	return cmd
}

// explain names the usual cause of a missing commit.
func explain(err error) error {
	err = errors.Wrap(err, "generating the changelog")

	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return errors.WithHint(err, "This may be a shallow clone. Run `git fetch --unshallow --tags`, or check out the full history in CI.")
	}

	return err
}
