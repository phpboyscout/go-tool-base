package props

import (
	"strings"

	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"
)

const (
	startRefusalID   FeatureID     = "gtb.start_refusal"
	startRefusalSlot features.Slot = "error"
)

// ErrStartRefused reports a mistake in a tool's start-up code. Every mistake
// recorded is in the error's chain beside it (spec 0237).
var ErrStartRefused = errors.NewSentinel("gtb.props.start_refused",
	"this tool was built with a mistake in its start-up code")

// startRefusal is contributed by pointer, so one record reached through two
// snapshots is reported once.
type startRefusal struct{ err error }

type startRefusals struct{ records []*startRefusal }

func (e *startRefusals) Error() string {
	messages := make([]string, 0, len(e.records))
	for _, r := range e.records {
		messages = append(messages, r.err.Error())
	}

	return ErrStartRefused.Error() + ": " + strings.Join(messages, "; ")
}

func (e *startRefusals) Unwrap() []error {
	out := make([]error, 0, len(e.records)+1)
	out = append(out, ErrStartRefused)

	for _, r := range e.records {
		out = append(out, r.err)
	}

	return out
}

// RefuseStart records a mistake in the tool's start-up code on the default
// registry, for code that runs from init and has no caller to return an error
// to. The tool then refuses to start and reports it. A nil err records nothing.
func RefuseStart(err error) { RefuseStartOn(features.Default(), err) }

// RefuseStartOn is RefuseStart against a caller's registry.
func RefuseStartOn(r features.Registry, err error) {
	if err == nil {
		return
	}

	r.Contribute(startRefusalID, startRefusalSlot, &startRefusal{err: err})
}

// StartRefusal returns every mistake recorded on the default registry as one
// error, or nil. It wraps [ErrStartRefused] and each mistake.
func StartRefusal() error { return StartRefusalIn(features.Default().Snapshot()) }

// StartRefusalIn is StartRefusal for a snapshot of any registry.
func StartRefusalIn(s features.Snapshot) error { return startRefusalAcross(s) }

func startRefusalAcross(snapshots ...features.Snapshot) error {
	var records []*startRefusal

	seen := map[*startRefusal]bool{}

	for _, s := range snapshots {
		if s == nil {
			continue
		}

		for _, v := range s.Contributions(startRefusalID, startRefusalSlot) {
			if r, ok := v.(*startRefusal); ok && !seen[r] {
				seen[r] = true

				records = append(records, r)
			}
		}
	}

	if len(records) == 0 {
		return nil
	}

	return errorhandling.WithExitCode(&startRefusals{records: records}, errorhandling.ExitCodeUsage)
}
