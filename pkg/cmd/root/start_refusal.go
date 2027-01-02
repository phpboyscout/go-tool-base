package root

import (
	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// startRefusal is the mistakes recorded on the default registry and on r, a
// root's own registry, when it has one (spec 0237 D3).
func startRefusal(r features.Registry) error {
	err := p.StartRefusal()

	if r == nil || r == features.Default() {
		return err
	}

	own := p.StartRefusalIn(r.Snapshot())
	if err == nil {
		return own
	}

	if own == nil {
		return err
	}

	return errors.Join(err, own)
}

// refusedRoot stands in for the real root when the tool was built with a
// mistake. It builds nothing else: two packages that declare one feature
// usually bind the same flags too, and pflag panics on the second.
func refusedRoot(props *p.Props, refusal error) *setup.Command {
	refuse := func(*cobra.Command, []string) error { return refusal }

	cmd := &cobra.Command{
		Use:                props.Tool.Name,
		Short:              props.Tool.Summary,
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		// Completion and a command added later never reach the run.
		PersistentPreRunE: refuse,
		RunE:              refuse,
	}

	// An added command given one of the real root's flags fails on it first.
	cmd.SetFlagErrorFunc(func(*cobra.Command, error) error { return refusal })

	return setup.Wrap("", cmd)
}
