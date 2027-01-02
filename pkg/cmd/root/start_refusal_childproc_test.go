package root

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func literalProps() *p.Props {
	return &p.Props{
		Tool: p.Tool{Name: "byhand"}, Logger: logger.NewCharm(os.Stderr), FS: afero.NewMemMapFs(),
		Assets: p.NewAssets(),
	}
}

// Two subcommands bind the root to one flag twice, which pflag panics on, so
// the real tree must not be built.
func TestHandBuiltTool_RefusesWhateverItIsAsked(t *testing.T) {
	t.Parallel()

	for _, args := range []string{"", "anything", "--help", "--version", "help", "completion bash", "__complete x", "added", "added --config x"} {
		t.Run("args "+args, func(t *testing.T) {
			t.Parallel()

			out, code := testutil.InChild(t, func() {
				p.DeclareLinks("link-", "a", "a")
				setup.RegisterRootCommands(p.DoctorCmd, func(*p.Props) *setup.Command { panic("the real tree was built") })

				props := literalProps()
				root := NewCmdRoot(props)
				root.AddCommand(&cobra.Command{
					Use:               "added",
					PersistentPreRunE: func(*cobra.Command, []string) error { fmt.Println("ADDED RAN"); return nil },
					RunE:              func(*cobra.Command, []string) error { fmt.Println("ADDED RAN"); return nil },
				})
				root.SetArgs(strings.Fields(args))

				// Not Execute, which would refuse before the root is asked.
				root.SilenceUsage = true
				if err := root.Execute(); err != nil {
					os.Exit(7)
				}
			})

			assert.Equal(t, 7, code, out)
			assert.Contains(t, out, `"link-a": features: feature is already declared`)
			assert.NotContains(t, out, "ADDED RAN")
			assert.NotContains(t, out, "panic")
		})
	}
}

func TestExecute_RefusesAMistakeRecordedAfterTheRootWasBuilt(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		props := literalProps()
		root := NewCmdRoot(props)
		root.SetArgs([]string{"--help"})
		p.RefuseStart(errors.New("recorded late"))
		Execute(root, props)
	})

	assert.Equal(t, 2, code, out)
	assert.Contains(t, out, "recorded late")
	assert.NotContains(t, out, "Usage:")
}

func TestHandBuiltTool_RefusesAMistakeOnItsOwnRegistry(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	p.RefuseStartOn(r, errors.New("on its own registry"))

	root := NewCmdRootWithOptions(literalProps(), WithRegistry(r))
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"doctor"})

	err := root.Execute()
	require.ErrorIs(t, err, p.ErrStartRefused)
	assert.Empty(t, root.Commands())
}
