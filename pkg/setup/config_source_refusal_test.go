package setup

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

var errRefused = errors.New("refused")

type refusingRegistry struct{ features.Registry }

func (refusingRegistry) Declare(features.Descriptor) error { return errRefused }

func TestOverrideOrRefuse_RecordsARefusal(t *testing.T) {
	t.Parallel()

	r := refusingRegistry{features.NewRegistry()}
	overrideOrRefuse(r, "team", nil)
	require.ErrorIs(t, props.StartRefusalIn(r.Snapshot()), errRefused)
}
