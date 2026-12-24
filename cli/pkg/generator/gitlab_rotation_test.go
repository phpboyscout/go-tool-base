package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	trust "gitlab.com/phpboyscout/go/signing-trust"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func signedGitLabConfig(channel string) SkeletonConfig {
	cfg := gitlabReleaseConfig(channel)
	cfg.Signing = releaseSigning

	return cfg
}

type gitlabRotationRender struct {
	hooks         []string
	uploadGlobs   []string
	releaseGlobs  []string
	optionalAsset []string
}

func readGitLabRotationRender(t *testing.T, fs afero.Fs) gitlabRotationRender {
	t.Helper()

	type extraFile struct {
		Glob         string `yaml:"glob"`
		NameTemplate string `yaml:"name_template"`
	}

	var gr struct {
		Before struct {
			Hooks []string `yaml:"hooks"`
		} `yaml:"before"`
		Uploads []struct {
			Name       string      `yaml:"name"`
			ExtraFiles []extraFile `yaml:"extra_files"`
		} `yaml:"uploads"`
		Release struct {
			ExtraFiles []extraFile `yaml:"extra_files"`
		} `yaml:"release"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(readGenerated(t, fs, "/work/.goreleaser.yaml")), &gr))

	var col struct {
		OptionalAssets []string `yaml:"optional_assets"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(readGenerated(t, fs, "/work/.colophon.yaml")), &col))

	r := gitlabRotationRender{hooks: gr.Before.Hooks, optionalAsset: col.OptionalAssets}

	for _, u := range gr.Uploads {
		for _, f := range u.ExtraFiles {
			require.Equal(t, "gitlab-generic", u.Name)
			require.Empty(t, f.NameTemplate, "colophon expects the file under its own name")
			r.uploadGlobs = append(r.uploadGlobs, f.Glob)
		}
	}

	for _, f := range gr.Release.ExtraFiles {
		r.releaseGlobs = append(r.releaseGlobs, f.Glob)
	}

	return r
}

// A signed GitLab project on the forge channel uploads a committed rotation
// manifest and colophon links it, so a revoke reaches its users (spec 0230
// D1 to D3).
func TestGenerateSkeleton_GitLabForgeReleaseCarriesTheRotationManifest(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	holdRotationKey(t, fs)
	g := newSkeletonGeneratorForTest(t, fs)
	require.NoError(t, g.GenerateSkeleton(context.Background(), signedGitLabConfig(ReleaseChannelForge)))

	r := readGitLabRotationRender(t, fs)
	assert.Contains(t, r.hooks, releaseRotationVerifyHook)
	assert.Equal(t, []string{releaseRotationGlob}, r.uploadGlobs)
	assert.Empty(t, r.releaseGlobs, "colophon creates the release, so goreleaser attaches nothing")
	assert.Equal(t, []string{releaseRotationGlob}, r.optionalAsset)

	gr := readGenerated(t, fs, "/work/.goreleaser.yaml")
	assert.Contains(t, gr, gitlabRotationGlobBlock, "the splice inserts the skeleton's own text")
	assert.Contains(t, readGenerated(t, fs, "/work/.colophon.yaml"), colophonRotationBlock)
	assert.Contains(t, readGenerated(t, fs, "/work/go.mod"), releaseManifestTool)
}

func TestGenerateSkeleton_GitLabReleaseWithoutTheRotationManifest(t *testing.T) {
	t.Parallel()

	for name, cfg := range map[string]SkeletonConfig{
		"unsigned, no authority to verify against":          gitlabReleaseConfig(ReleaseChannelForge),
		"static channel, releasemanifest stages it already": signedGitLabConfig(ReleaseChannelStatic),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			g := newSkeletonGeneratorForTest(t, fs)
			require.NoError(t, g.GenerateSkeleton(context.Background(), cfg))

			r := readGitLabRotationRender(t, fs)
			assert.NotContains(t, r.hooks, releaseRotationVerifyHook)
			assert.Empty(t, r.uploadGlobs)
			assert.Empty(t, r.optionalAsset)
			assert.NotContains(t, readGenerated(t, fs, "/work/.colophon.yaml"), "optional_assets")
		})
	}
}

func TestAttachesRotationToRelease(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		backend  props.FeatureID
		provider string
		want     bool
	}{
		{"", "github", true},
		{"", "gitea", true},
		{"", "codeberg", true},
		{"", "gitlab", true},
		{"gitlab", "gitlab", true},
		{"gitlab", "github", true},
		{"github", "github", true},
		{"", "bitbucket", false},
		{"gitlab", "static", false},
		{"", "static", false},
		{"", "", false},
	} {
		name := string(c.backend) + "/" + c.provider
		assert.Equal(t, c.want, attachesRotationToRelease(c.backend, c.provider, releaseSigning), name)
		assert.False(t, attachesRotationToRelease(c.backend, c.provider, ManifestSigning{}), name+" unsigned")
	}

	assert.True(t, usesReleaseManifestTool("", "static", ManifestSigning{}, false), "the static channel always builds its manifest")
	assert.True(t, usesReleaseManifestTool("", "gitea", releaseSigning, true), "the before hook runs it")
	assert.True(t, usesReleaseManifestTool("gitlab", "gitlab", releaseSigning, true))
	assert.False(t, usesReleaseManifestTool("gitlab", "gitlab", releaseSigning, false), "no rotation key, so nothing to check")
	assert.False(t, usesReleaseManifestTool("gitlab", "gitlab", ManifestSigning{}, true))
}

func TestRotationLinkedByColophon(t *testing.T) {
	t.Parallel()

	assert.True(t, rotationLinkedByColophon("gitlab", "gitlab"))
	assert.True(t, rotationLinkedByColophon("", "gitlab"), "a manifest that predates the backend field")
	assert.True(t, rotationLinkedByColophon("gitlab", "github"), "a GitHub provider built on GitLab CI renders the gitlab-generic upload")
	assert.False(t, rotationLinkedByColophon("gitlab", "static"))
	assert.False(t, rotationLinkedByColophon("github", "github"))
	assert.False(t, rotationLinkedByColophon("", "gitea"))
}

// goreleaser's upload and colophon's link must name the same files, which are
// the ones the updater looks for (spec 0230 D3).
func TestReleaseRotationGlobNamesTheUpdatersFiles(t *testing.T) {
	t.Parallel()

	want := "release/rotation/" + trust.RotationManifestFile + "{," + strings.TrimPrefix(trust.RotationSignatureFile, trust.RotationManifestFile) + "}"
	assert.Equal(t, want, releaseRotationGlob)
	assert.Equal(t, trust.RotationManifestFile+".minisig", trust.RotationSignatureFile)
}

// The skeleton's colophon is the one the render writes optional_assets for, so
// its pin must be one whose colophon reads the key (spec 0230 D6). Renovate
// moves the pin; this fails while it is below the floor.
func TestCICDComponentVersionReadsOptionalAssets(t *testing.T) {
	t.Parallel()

	assert.True(t, cicdPinReadsOptionalAssets(CICDComponentVersion),
		"cicd %s is below %s, whose colophon is the first to read optional_assets", CICDComponentVersion, colophonOptionalAssetsCICDFloor)
}

// pinCICD moves the generated CI file's cicd includes to version, as an
// author moving the pin does.
func pinCICD(t *testing.T, fs afero.Fs, version string) {
	t.Helper()

	ci := readGenerated(t, fs, "/work/.gitlab-ci.yml")
	moved := strings.ReplaceAll(ci, "@"+CICDComponentVersion, "@"+version)
	require.NoError(t, afero.WriteFile(fs, "/work/.gitlab-ci.yml", []byte(moved), 0o644))
}

// Enabling signing on a GitLab project wires both halves, and disabling
// takes both out, leaving .colophon.yaml as it was (spec 0230 D4, D5).
func TestEnableSigning_GitLabProjectGainsBothHalves(t *testing.T) {
	t.Parallel()

	g, fs, _ := newUnsignedProject(t, gitlabReleaseConfig(ReleaseChannelForge))
	pinCICD(t, fs, colophonOptionalAssetsCICDFloor)
	colophon := readGenerated(t, fs, "/work/.colophon.yaml")

	require.NoError(t, g.EnableSigning(context.Background(), releaseSigning))

	r := readGitLabRotationRender(t, fs)
	assert.Contains(t, r.hooks, releaseRotationVerifyHook)
	assert.Equal(t, []string{releaseRotationGlob}, r.uploadGlobs)
	assert.Equal(t, []string{releaseRotationGlob}, r.optionalAsset)
	assert.Equal(t, colophon+"\n"+colophonRotationBlock, readGenerated(t, fs, "/work/.colophon.yaml"))
	assert.Contains(t, readGenerated(t, fs, "/work/go.mod"), releaseManifestTool)

	m, err := g.loadManifest()
	require.NoError(t, err)
	assert.Equal(t, calculateHash([]byte(readGenerated(t, fs, "/work/.colophon.yaml"))), m.Hashes[colophonFile],
		"an unedited file stays gtb's to regenerate")

	require.NoError(t, g.DisableSigning(context.Background()))

	r = readGitLabRotationRender(t, fs)
	assert.NotContains(t, r.hooks, releaseRotationVerifyHook)
	assert.Empty(t, r.uploadGlobs)
	assert.Equal(t, colophon, readGenerated(t, fs, "/work/.colophon.yaml"))
	assert.NotContains(t, readGenerated(t, fs, "/work/go.mod"), releaseManifestTool)
}

// Below the floor colophon refuses the whole of .colophon.yaml on the key, so
// enable writes neither half and says why (spec 0230 D6).
func TestEnableSigning_GitLabBelowTheColophonFloorWritesNeither(t *testing.T) {
	t.Parallel()

	g, fs, buf := newUnsignedProject(t, gitlabReleaseConfig(ReleaseChannelForge))
	pinCICD(t, fs, "v0.68.2")
	colophon := readGenerated(t, fs, "/work/.colophon.yaml")

	require.NoError(t, g.EnableSigning(context.Background(), releaseSigning))

	r := readGitLabRotationRender(t, fs)
	assert.NotContains(t, r.hooks, releaseRotationVerifyHook)
	assert.Empty(t, r.uploadGlobs)
	assert.Equal(t, colophon, readGenerated(t, fs, "/work/.colophon.yaml"))
	assert.Contains(t, attrValue(t, buf, "add the rotation manifest's lines to both", "reason"), colophonOptionalAssetsCICDFloor)
}

// Disabling is not gated: removing the halves never writes a key colophon
// refuses (spec 0230 D6).
func TestDisableSigning_GitLabBelowTheFloorStillRemovesBoth(t *testing.T) {
	t.Parallel()

	g, fs, _ := newUnsignedProject(t, signedGitLabConfig(ReleaseChannelForge))
	pinCICD(t, fs, "v0.60.0")

	require.NoError(t, g.DisableSigning(context.Background()))

	r := readGitLabRotationRender(t, fs)
	assert.NotContains(t, r.hooks, releaseRotationVerifyHook)
	assert.Empty(t, r.uploadGlobs)
	assert.Empty(t, r.optionalAsset)
}

// One half alone breaks a release, so a colophon file gtb cannot place the
// key in leaves the release config alone too (spec 0230 D4).
func TestEnableSigning_GitLabUnplaceableHalfWritesNeither(t *testing.T) {
	t.Parallel()

	for name, edit := range map[string]func(afero.Fs){
		"flow-style optional_assets": func(fs afero.Fs) {
			require.NoError(t, afero.WriteFile(fs, "/work/.colophon.yaml", []byte("optional_assets: [NOTICE]\n"), 0o644))
		},
		"ignored .colophon.yaml": func(fs afero.Fs) {
			require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(".colophon.yaml\n"), 0o644))
		},
		"no gitlab-generic upload": func(fs afero.Fs) {
			gr := readGenerated(t, fs, "/work/.goreleaser.yaml")
			require.NoError(t, afero.WriteFile(fs, "/work/.goreleaser.yaml", []byte(strings.Replace(gr, "name: gitlab-generic", "name: mine", 1)), 0o644))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, buf := newUnsignedProject(t, gitlabReleaseConfig(ReleaseChannelForge))
			pinCICD(t, fs, colophonOptionalAssetsCICDFloor)
			edit(fs)
			g.rules = nil

			colophon := readGenerated(t, fs, "/work/.colophon.yaml")

			require.NoError(t, g.EnableSigning(context.Background(), releaseSigning))

			assert.NotContains(t, readGenerated(t, fs, "/work/.goreleaser.yaml"), releaseRotationGlob)
			assert.NotContains(t, readGenerated(t, fs, "/work/.goreleaser.yaml"), releaseRotationVerifyHook)
			assert.Equal(t, colophon, readGenerated(t, fs, "/work/.colophon.yaml"))
			assert.Equal(t, releaseRotationGlob, attrValue(t, buf, "add the rotation manifest's lines to both", colophonFile+" optional_assets"))
		})
	}
}

func TestEnableSigning_IgnoredGitLabConfigNamesBothHalves(t *testing.T) {
	t.Parallel()

	g, fs, buf := newUnsignedProject(t, gitlabReleaseConfig(ReleaseChannelForge))
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(".goreleaser.yaml\n"), 0o644))
	g.rules = nil

	require.NoError(t, g.EnableSigning(context.Background(), releaseSigning))

	assert.Equal(t, releaseRotationGlob, attrValue(t, buf, "add the rotation manifest's lines to both", colophonFile+" optional_assets"))
	assert.NotContains(t, readGenerated(t, fs, "/work/.colophon.yaml"), "optional_assets")
}

func TestCIColophonReadsOptionalAssets(t *testing.T) {
	t.Parallel()

	const src = "gitlab.com/phpboyscout/cicd"

	include := func(component, inputs string) []byte {
		return []byte("include:\n  - component: " + src + "/go-lint@v0.1.0\n  - component: " + component + "\n    inputs:\n      assets: true\n" + inputs)
	}

	for name, c := range map[string]struct {
		ci     []byte
		source string
		want   bool
	}{
		"pin at the floor":                    {include(src+"/colophon@"+colophonOptionalAssetsCICDFloor, ""), src, true},
		"pin above the floor":                 {include(src+"/colophon@v0.70.0", ""), src, true},
		"pin below the floor":                 {include(src+"/colophon@v0.68.2", ""), src, false},
		"pin on main":                         {include(src+"/colophon@main", ""), src, false},
		"pin on a SHA":                        {include(src+"/colophon@5e3a8de0", ""), src, false},
		"a pre-release":                       {include(src+"/colophon@v0.69.0-rc.1", ""), src, false},
		"a mirror the manifest names":         {include("gitlab.example.org/mirror/cicd/colophon@v0.68.3", ""), "gitlab.example.org/mirror/cicd", true},
		"a source the manifest does not name": {include("gitlab.example.org/mirror/cicd/colophon@v0.70.0", ""), src, false},
		"image at the floor":                  {include(src+"/colophon@v0.60.0", "      image: "+releaseToolsImage+":v0.2.6\n"), src, true},
		"image below the floor":               {include(src+"/colophon@v0.70.0", "      image: "+releaseToolsImage+":v0.2.5\n"), src, false},
		"image from another registry":         {include(src+"/colophon@v0.70.0", "      image: ghcr.io/acme/release-tools:v0.3.0\n"), src, false},
		"no colophon include":                 {[]byte("include:\n  - component: " + src + "/go-lint@v0.70.0\n"), src, false},
		"an unparseable file":                 {[]byte("include: [\n"), src, false},
		"a single include entry":              {[]byte("include:\n  component: " + src + "/colophon@v0.70.0\n"), src, true},
	} {
		assert.Equal(t, c.want, ciColophonReadsOptionalAssets(c.ci, c.source), name)
	}
}

func TestColophonRotation(t *testing.T) {
	t.Parallel()

	const comments = "# colophon reads this\n# hold: true\n"

	t.Run("a comment-only file gains the key", func(t *testing.T) {
		t.Parallel()

		got, ok := colophonRotation([]byte(comments), true, true)
		require.True(t, ok)
		assert.Equal(t, comments+"\n"+colophonRotationBlock, string(got))

		back, ok := colophonRotation(got, true, false)
		require.True(t, ok)
		assert.Equal(t, comments, string(back))
	})

	t.Run("an absent file is created holding only the key", func(t *testing.T) {
		t.Parallel()

		got, ok := colophonRotation(nil, false, true)
		require.True(t, ok)
		assert.Equal(t, colophonRotationBlock, string(got))

		got, ok = colophonRotation(nil, false, false)
		require.True(t, ok)
		assert.Nil(t, got)
	})

	t.Run("an author's list keeps its entries", func(t *testing.T) {
		t.Parallel()

		own := "hold: false\noptional_assets:\n  - NOTICE\n# trailing note\nreason: x\n"
		got, ok := colophonRotation([]byte(own), true, true)
		require.True(t, ok)
		assert.Equal(t, "hold: false\noptional_assets:\n  - NOTICE\n  - "+releaseRotationGlob+"\n# trailing note\nreason: x\n", string(got))

		back, ok := colophonRotation(got, true, false)
		require.True(t, ok)
		assert.Equal(t, own, string(back), "the key stays while the author's entry is in it")
	})

	t.Run("an unindented list keeps its indent", func(t *testing.T) {
		t.Parallel()

		got, ok := colophonRotation([]byte("optional_assets:\n- NOTICE\n"), true, true)
		require.True(t, ok)
		assert.Equal(t, "optional_assets:\n- NOTICE\n- "+releaseRotationGlob+"\n", string(got))
	})

	t.Run("the key goes with gtb's last entry", func(t *testing.T) {
		t.Parallel()

		got, ok := colophonRotation([]byte("hold: false\noptional_assets:\n  - "+releaseRotationGlob+"\nreason: x\n"), true, false)
		require.True(t, ok)
		assert.Equal(t, "hold: false\nreason: x\n", string(got))
	})

	for name, src := range map[string]string{
		"flow style":       "optional_assets: [NOTICE]\n",
		"an anchor":        "optional_assets: &files\n  - NOTICE\n",
		"an alias":         "files: &f\n  - NOTICE\noptional_assets: *f\n",
		"not a list":       "optional_assets: NOTICE\n",
		"CRLF":             "optional_assets:\r\n  - NOTICE\r\n",
		"no final newline": "optional_assets:\n  - NOTICE",
		"two documents":    "hold: false\n---\nreason: x\n",
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()

			_, ok := colophonRotation([]byte(src), true, true)
			assert.False(t, ok)
		})
	}
}

const gitlabUploads = "uploads:\n  - name: gitlab-generic\n    target: https://x\n    method: PUT\n"

func TestGitLabGoreleaserRotation(t *testing.T) {
	t.Parallel()

	t.Run("an upload without extra_files gains the key", func(t *testing.T) {
		t.Parallel()

		src := "project_name: x\nbefore:\n  hooks:\n    - go mod tidy\n\n" + gitlabUploads
		got, ok := gitlabGoreleaserRotation([]byte(src), true)
		require.True(t, ok)
		assert.Equal(t, "project_name: x\nbefore:\n  hooks:\n    - go mod tidy\n"+rotationHookBlock+"\n"+gitlabUploads+gitlabRotationGlobBlock, string(got))

		back, ok := gitlabGoreleaserRotation(got, false)
		require.True(t, ok)
		assert.Equal(t, src, string(back))
	})

	t.Run("an upload's own extra_files keep their entries", func(t *testing.T) {
		t.Parallel()

		src := "before:\n  hooks:\n    - go mod tidy\nuploads:\n  - name: other\n    target: y\n  - method: PUT\n    name: gitlab-generic\n    extra_files:\n      - glob: ./NOTICE\n    target: https://x\nchecksum: {}\n"
		got, ok := gitlabGoreleaserRotation([]byte(src), true)
		require.True(t, ok)
		assert.Contains(t, string(got), "      - glob: ./NOTICE\n"+gitlabRotationGlobLines+"    target: https://x\n")

		back, ok := gitlabGoreleaserRotation(got, false)
		require.True(t, ok)
		assert.Equal(t, src, string(back))
	})

	t.Run("a hook-only file gains the glob", func(t *testing.T) {
		t.Parallel()

		src := "before:\n  hooks:\n" + rotationHookBlock + gitlabUploads
		got, ok := gitlabGoreleaserRotation([]byte(src), true)
		require.True(t, ok)
		assert.Equal(t, src+gitlabRotationGlobBlock, string(got))
	})

	for name, src := range map[string]string{
		"no gitlab-generic upload": "uploads:\n  - name: mine\n    target: x\n",
		"no uploads":               "project_name: x\n",
		"flow-style extra_files":   "uploads:\n  - name: gitlab-generic\n    extra_files: [{glob: x}]\n",
		"flow-style uploads":       "uploads: [{name: gitlab-generic}]\n",
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()

			_, ok := gitlabGoreleaserRotation([]byte(src), true)
			assert.False(t, ok)
		})
	}
}

func TestReportRotationPair(t *testing.T) {
	t.Parallel()

	const (
		disagree = "the rotation manifest's release halves disagree"
		refused  = "is a key the colophon in"
	)

	withGlob := gitlabUploads + gitlabRotationGlobBlock
	ciAt := func(version string) string {
		return "include:\n  - component: gitlab.com/phpboyscout/cicd/colophon@" + version + "\n"
	}

	cases := map[string]struct {
		goreleaser, colophon, ci string
		kept                     []string
		warns                    string
	}{
		"kept a goreleaser without the upload": {
			goreleaser: gitlabUploads, colophon: colophonRotationBlock, ci: ciAt(colophonOptionalAssetsCICDFloor),
			kept: []string{goreleaserFile}, warns: disagree,
		},
		"kept a colophon file without the link": {
			goreleaser: withGlob, colophon: "# nothing\n", ci: ciAt(colophonOptionalAssetsCICDFloor),
			kept: []string{colophonFile}, warns: disagree,
		},
		"kept both on the old shape": {
			goreleaser: gitlabUploads, colophon: "# nothing\n", ci: ciAt("v0.68.2"),
			kept: []string{goreleaserFile, colophonFile},
		},
		"kept the CI file below the floor": {
			goreleaser: withGlob, colophon: colophonRotationBlock, ci: ciAt("v0.68.2"),
			kept: []string{gitlabCIFile}, warns: refused,
		},
		"kept the CI file at the floor": {
			goreleaser: withGlob, colophon: colophonRotationBlock, ci: ciAt(colophonOptionalAssetsCICDFloor),
			kept: []string{gitlabCIFile},
		},
		"the halves disagree, but this run held back neither": {
			goreleaser: gitlabUploads, colophon: colophonRotationBlock, ci: ciAt(colophonOptionalAssetsCICDFloor),
			kept: []string{"pkg/cmd/alpha/cmd.go"},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs, buf := newPerimeterTestProject(t, "properties:\n  name: mytool\n")
			writeIfSet(t, fs, "/work/"+goreleaserFile, tc.goreleaser)
			writeIfSet(t, fs, "/work/"+colophonFile, tc.colophon)
			writeIfSet(t, fs, "/work/"+gitlabCIFile, tc.ci)

			for _, rel := range tc.kept {
				g.conflicts.recordKeep(rel, "test")
			}

			g.reportConflicts()

			for _, msg := range []string{disagree, refused} {
				assert.Equal(t, msg == tc.warns, buf.ContainsLevel(logger.WarnLevel, msg), msg)
			}
		})
	}
}
