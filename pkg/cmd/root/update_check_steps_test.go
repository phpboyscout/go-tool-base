package root

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	forgetest "gitlab.com/phpboyscout/go/forge/test"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/features"

	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const stepFeature = p.FeatureID("update-step-probe")

// stepProps are update props whose feature set holds a probe feature
// contributing step, enabled unless off is true.
func stepProps(t *testing.T, running string, provider *forgetest.Source, step setup.UpdateCheckStep, off bool) *p.Props {
	t.Helper()

	reg := features.NewRegistry()
	for _, d := range p.DescriptorsIn(features.Default().Snapshot()) {
		require.NoError(t, reg.Declare(d))
	}

	require.NoError(t, reg.Declare(p.FeatureDescriptor{ID: stepFeature, ConstName: "Probe", ConstPackage: "example.test/probe", Kind: p.KindLink}))
	setup.RegisterUpdateCheckStepsOn(reg, stepFeature, step)

	state := p.Enable(stepFeature)
	if off {
		state = p.Disable(stepFeature)
	}

	set, err := features.Resolve(reg.Snapshot(), p.StatesOf(p.SetFeatures(state)))
	require.NoError(t, err)

	props := newUpdateProps(t, running, provider)
	props.IO = promptIO("")
	props.Features = set

	return props
}

func TestCheckForUpdates_RunsTheStepsBesideTheProbe(t *testing.T) {
	t.Setenv("CI", "")

	for name, provider := range map[string]*forgetest.Source{
		"the probe succeeds": forgetest.New(forgetest.WithRelease("v1.0.0")),
		"the probe fails":    forgetest.New(),
	} {
		t.Run(name, func(t *testing.T) {
			var (
				ran      atomic.Bool
				bounded  atomic.Bool
				gotProps atomic.Pointer[p.Props]
			)

			props := stepProps(t, "v1.0.0", provider, func(ctx context.Context, sp *p.Props) {
				deadline, ok := ctx.Deadline()
				bounded.Store(ok && time.Until(deadline) <= setup.VersionCheckTimeout)
				gotProps.Store(sp)
				time.Sleep(20 * time.Millisecond)
				ran.Store(true)
			}, false)

			checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

			assert.True(t, ran.Load(), "the step finished before the check returned")
			assert.True(t, bounded.Load(), "the step's context is bounded by VersionCheckTimeout")
			assert.Same(t, props, gotProps.Load())
		})
	}
}

func TestCheckForUpdates_RunsTheStepsWhenTheUpdaterCannotStart(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("GITHUB_TOKEN", "")

	for name, tt := range map[string]struct {
		tool func(*p.Tool)
		want string
	}{
		"no release key": {
			tool: func(tool *p.Tool) {
				tool.Signing.KeySource = "embedded"
				tool.Signing.ExternalKeyEmail = "release@tool.test"
			},
			want: "configuring update signature verification",
		},
		"a private release source with no token": {
			tool: func(tool *p.Tool) {
				tool.ReleaseProvider = nil
				tool.ReleaseSource.Private = true
			},
			want: "token",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var ran atomic.Bool

			props := stepProps(t, "v1.0.0", forgetest.New(forgetest.WithRelease("v1.0.0")), func(context.Context, *p.Props) {
				time.Sleep(20 * time.Millisecond)
				ran.Store(true)
			}, false)
			tt.tool(&props.Tool)

			_, err := setup.NewUpdater(context.Background(), props, "", false)
			require.ErrorContains(t, err, tt.want)

			checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

			assert.True(t, ran.Load(), "the step finished before the check returned")
		})
	}
}

func TestCheckForUpdates_RunsNoStepWhenTheProbeDoesNotRun(t *testing.T) {
	t.Setenv("CI", "")

	for name, tt := range map[string]struct {
		running string
		off     bool
		env     string
		owned   bool
		prepare func(*testing.T, *p.Props)
	}{
		"a development build":                     {running: "v0.0.0-dev"},
		"the feature disabled":                    {running: "v1.0.0", off: true},
		"a package manager's":                     {running: "v1.0.0", owned: true},
		"its environment names a package manager": {running: "v1.0.0", env: "mise"},
		"pinned": {running: "v1.0.0", prepare: func(t *testing.T, props *p.Props) {
			t.Helper()
			require.NoError(t, setup.SetPinnedVersion(props.FS, props.Tool, "v1.0.0"))
		}},
		"checked recently": {running: "v1.0.0", prepare: func(t *testing.T, props *p.Props) {
			t.Helper()
			require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v1.0.0"))
		}},
		"no terminal": {running: "v1.0.0", prepare: func(t *testing.T, props *p.Props) {
			t.Helper()

			props.IO = nonInteractiveIO()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(setup.InstallManagerEnvVariable, tt.env)

			ran := make(chan struct{})
			props := stepProps(t, tt.running, forgetest.New(forgetest.WithRelease("v1.0.0")),
				func(context.Context, *p.Props) { close(ran) }, tt.off)

			if tt.prepare != nil {
				tt.prepare(t, props)
			}

			state := newRootState()
			state.detector = &fakeDetector{owned: tt.owned}

			checkForUpdates(context.Background(), mkUpdateCmd(t), props, state)

			// A step started and not waited for would run after the return.
			select {
			case <-ran:
				t.Fatal("a step ran")
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}
