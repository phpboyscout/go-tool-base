package props_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func TestInitDeclarations_RecordEveryRefusal(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		props.DeclareLinks("link-", "a", "a", "b", "b")
		props.RegisterFeature(props.FeatureDescriptor{ID: "link-a", Kind: props.KindLink, Default: true})
		props.RegisterFeature(props.FeatureDescriptor{ID: "unfinished", Kind: props.KindForge})

		tool := props.Tool{Name: "x", Features: props.SetFeatures(props.Enable("unfinished"))}
		// The default registry's own snapshot, so each mistake is seen twice.
		_, err := props.New(tool, logger.NewNoop(), afero.NewMemMapFs(), props.WithFeatures(features.Default().Snapshot()))

		fmt.Println(err)
		fmt.Println("duplicate:", errors.Is(err, props.ErrDuplicateFeature), "incomplete:", errors.Is(err, props.ErrInvalidDescriptor))
	})

	assert.Zero(t, code, out)
	assert.Contains(t, out, `start-up code: "link-a": features: feature is already declared; `+
		`"link-b": features: feature is already declared; "link-a": features: feature is already declared; id="unfinished"`)
	assert.Contains(t, out, "duplicate: true incomplete: true")
	assert.Equal(t, 1, strings.Count(out, `id="unfinished"`), "a mistake seen through two snapshots is reported once")
	assert.NotContains(t, out, "panic")
}

func TestNew_RefusesAMistakeWithoutWithFeatures(t *testing.T) {
	t.Parallel()

	out, code := testutil.InChild(t, func() {
		props.RefuseStart(errors.New("recorded on the default registry"))

		_, err := props.New(props.Tool{Name: "x"}, logger.NewNoop(), afero.NewMemMapFs())
		fmt.Println(err)
	})

	assert.Zero(t, code, out)
	assert.Contains(t, out, "start-up code: recorded on the default registry")
}
