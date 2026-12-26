package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/gomod"
)

// ErrFrameworkTooOld is a project whose build uses a framework this gtb's
// output is not written for.
var ErrFrameworkTooOld = errors.NewSentinel("gtb.generator.framework_too_old",
	"the project's framework is older than this gtb needs")

// ErrFrameworkUnknown is a project whose framework version cannot be told.
var ErrFrameworkUnknown = errors.NewSentinel("gtb.generator.framework_unknown",
	"can't tell which framework version the project builds with")

const (
	// minFramework is the first release where a command is on MCP only when it
	// is enabled (spec 0232), which the generated code relies on.
	minFramework = "v0.59.0"
	// minFrameworkCommit is the time of the commit that brought it, which is
	// all a pseudo-version can be judged by. One from a later commit on a
	// branch without that change passes.
	minFrameworkCommit = "20261221122553"
)

// frameworkWrite says whether the run brings the project's go.mod up to this
// gtb's version itself.
type frameworkWrite bool

const (
	leavesFramework frameworkWrite = false
	raisesFramework frameworkWrite = true
)

// checkFramework refuses a project whose build would use a framework older than
// the generated code needs once the run is over. It writes nothing.
func (g *Generator) checkFramework(write frameworkWrite) error {
	return g.checkFrameworkIn(g.config.Path, write)
}

func (g *Generator) checkFrameworkIn(path string, write frameworkWrite) error {
	if strings.Contains(os.Getenv("GOFLAGS"), "-modfile=") {
		return errors.WithHint(errors.Wrap(ErrFrameworkUnknown, "GOFLAGS sets -modfile, so builds don't use the project's go.mod"),
			"Take -modfile out of GOFLAGS, then run this again. Nothing was changed.")
	}

	ignored := g.ignoreRules().IsIgnored("go.mod")
	raises := write == raisesFramework && !ignored

	if raises && frameworkReplace() != "" {
		return nil
	}

	res, err := g.resolveFramework(path, os.Getenv("GOWORK"), raises)
	if err != nil {
		return err
	}

	// A workspace is usually only on one machine. CI and a release build
	// without it, so the project has to be new enough both ways.
	if res.Workspace != "" {
		alone, err := g.resolveFramework(path, "off", raises)
		if err != nil {
			return err
		}

		alone.Workspace = res.Workspace

		if err := g.judgeFramework(alone, ignored); err != nil {
			return err
		}
	}

	return g.judgeFramework(res, ignored)
}

func (g *Generator) judgeFramework(res gomod.Resolution, ignored bool) error {
	switch {
	case res.NoModule:
		return nil
	case res.Local != "":
		g.warnFrameworkUnchecked("the project builds against a local copy of the framework", "path", res.Local)

		return nil
	case res.Fork != "":
		return errors.WithHintf(errors.Wrapf(ErrFrameworkUnknown, "%s replaces it with %s", res.ReplacedIn, res.Fork),
			"Remove that replace directive, or point it at a local copy based on %s or later. Nothing was changed.", minFramework)
	case res.Version == "":
		return g.noFrameworkLine(res, ignored)
	default:
		return g.refuseOlder(res, ignored)
	}
}

func (g *Generator) warnFrameworkUnchecked(why string, args ...any) {
	if g.frameworkWarned {
		return
	}

	g.frameworkWarned = true
	g.props.Logger.Warn(why+", so its version wasn't checked; it needs "+minFramework+" or later", args...)
}

func (g *Generator) refuseOlder(res gomod.Resolution, ignored bool) error {
	if frameworkNewEnough(res.Version) {
		return nil
	}

	return errors.WithHint(errors.Wrapf(ErrFrameworkTooOld, "%s %s is below %s", frameworkModule, res.Version, minFramework),
		g.frameworkHint(res, ignored))
}

func (g *Generator) resolveFramework(path, goWork string, raises bool) (gomod.Resolution, error) {
	resolver := gomod.Resolver{
		ReadFile: func(name string) ([]byte, error) { return afero.ReadFile(g.props.FS, name) },
		GoWork:   goWork,
	}

	if raises {
		resolver.Writes, resolver.Raise = true, g.frameworkTarget()
	}

	dir, err := filepath.Abs(path)
	if err != nil {
		return gomod.Resolution{}, errors.Wrapf(err, "resolve %s", path)
	}

	res, err := resolver.Resolve(dir, frameworkModule)
	if err != nil {
		return gomod.Resolution{}, errors.WithHint(errors.Wrap(ErrFrameworkUnknown, err.Error()),
			"Fix the file, then run this again. Nothing was changed.")
	}

	return res, nil
}

// noFrameworkLine lets a development gtb through: it leaves the line to go mod
// tidy, so a project it has just written can lack one.
func (g *Generator) noFrameworkLine(res gomod.Resolution, ignored bool) error {
	if g.frameworkTarget() == "" {
		g.warnFrameworkUnchecked("go.mod has no line for the framework")

		return nil
	}

	return errors.WithHint(errors.Wrapf(ErrFrameworkUnknown, "go.mod has no line for %s", frameworkModule), g.frameworkHint(res, ignored))
}

func frameworkNewEnough(version string) bool {
	if module.IsPseudoVersion(version) {
		at, err := module.PseudoVersionTime(version)

		return err == nil && at.UTC().Format(module.PseudoVersionTimestampFormat) >= minFrameworkCommit
	}

	// "-0" sorts below every pre-release of the version.
	return semver.Compare(version, minFramework+"-0") >= 0
}

// frameworkTarget is the version this gtb writes to go.mod, or empty for a
// build that has none.
func (g *Generator) frameworkTarget() string {
	version, _, _ := strings.Cut(g.currentVersion(), "+")
	if !semver.IsValid(version) {
		return ""
	}

	return version
}

func (g *Generator) frameworkHint(res gomod.Resolution, ignored bool) string {
	target := g.frameworkTarget()
	if target == "" || !frameworkNewEnough(target) {
		target = minFramework
	}

	var hint strings.Builder

	if res.ReplacedIn != "" {
		fmt.Fprintf(&hint, "Change the replace directive for %s in %s to %s", frameworkModule, res.ReplacedIn, target)
	} else {
		if ignored {
			hint.WriteString(".gtb/ignore covers go.mod, so gtb doesn't update it for you. ")
		}

		off := ""
		if res.Workspace != "" {
			off = "GOWORK=off "

			fmt.Fprintf(&hint, "A build without %s, such as one in CI, uses go.mod alone, so go.mod needs the version too. ", res.Workspace)
		}

		fmt.Fprintf(&hint, "In the project's folder, run:\n\n  %sgo get %s@%s && %sgo mod tidy\n\n", off, frameworkModule, target, off)
		hint.WriteString("Then")
	}

	if res.ReplacedIn != "" {
		hint.WriteString(", then")
	}

	hint.WriteString(" run this again. Nothing was changed.\n" +
		"From " + minFramework + ", a command is offered to AI agents over MCP only when you enable it, and the generated code relies on that. " +
		"With an older framework, commands you haven't enabled might be offered too.")

	return hint.String()
}
