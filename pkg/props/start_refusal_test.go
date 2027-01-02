package props_test

import (
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errorhandling"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestStartRefusal_NamesEveryMistake(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	require.NoError(t, props.StartRefusalIn(r.Snapshot()))

	props.RefuseStartOn(r, nil)
	require.NoError(t, props.StartRefusalIn(r.Snapshot()), "nil records nothing")

	first, second := errors.New("the first"), errors.New("the second")
	props.RefuseStartOn(r, first)
	props.RefuseStartOn(r, second)

	err := props.StartRefusalIn(r.Snapshot())
	require.ErrorIs(t, err, props.ErrStartRefused)
	require.ErrorIs(t, err, first)
	require.ErrorIs(t, err, second)
	assert.Equal(t, "this tool was built with a mistake in its start-up code: the first; the second", err.Error())
	assert.Equal(t, errorhandling.ExitCodeUsage, errorhandling.ExitCode(err))
}

func TestRegisterFeatureOn_ReturnsTheRefusal(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	d := props.FeatureDescriptor{ID: "x", Kind: props.KindLink, Default: true}

	require.NoError(t, props.RegisterFeatureOn(r, d))
	require.ErrorIs(t, props.RegisterFeatureOn(r, d), props.ErrDuplicateFeature)
	require.NoError(t, props.StartRefusalIn(r.Snapshot()), "the caller has the error, so nothing is recorded")
}

func TestNew_RefusesAMistakeOnTheCallersRegistry(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	props.RefuseStartOn(r, errors.New("the mistake"))

	// Enabling the undeclared feature would otherwise be the error reported.
	tool := props.Tool{Name: "x", Features: props.SetFeatures(props.Enable("never-declared"))}

	_, err := props.New(tool, logger.NewNoop(), afero.NewMemMapFs(), props.WithFeatures(r.Snapshot()))
	require.ErrorIs(t, err, props.ErrStartRefused)
	assert.Contains(t, err.Error(), "the mistake")
}
