package generator

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
)

const (
	githubReleaseWorkflow = ".github/workflows/goreleaser.yaml"
	gitlabPipeline        = ".gitlab-ci.yml"
	signerRoleVariable    = "SIGNER_ROLE_ARN"
)

var kmsSigning = ManifestSigning{
	Enabled:   true,
	KeyID:     "alias/acme-release-signing-v1",
	Backend:   "aws-kms",
	KMSRegion: "us-east-1",
	PublicKey: "internal/trustkeys/keys/signing-key-v1.asc",
}

var localSigning = ManifestSigning{
	Enabled:   true,
	KeyID:     "./release.pem",
	Backend:   "local",
	PublicKey: "internal/trustkeys/keys/signing-key-v1.asc",
}

const sigillumInstall = "go install gitlab.com/phpboyscout/sigillum/cmd/sigillum@" + SigillumVersion

func signingCIConfig(backend props.FeatureID, path string, signing ManifestSigning) SkeletonConfig {
	return SkeletonConfig{
		Name: "acme", Repo: "acme/acme-cli", Host: string(backend) + ".com", ForgeBackend: backend,
		Description: "signing scaffold", Path: path,
		Features:       []ManifestFeature{{Name: string(backend), Enabled: true}},
		ReleaseChannel: ReleaseChannelForge,
		Signing:        signing,
	}
}

func generateSigningCI(t *testing.T, backend props.FeatureID, signing ManifestSigning) (*Generator, afero.Fs) {
	t.Helper()

	fs := afero.NewMemMapFs()
	g := newSkeletonGeneratorForTest(t, fs)
	require.NoError(t, g.GenerateSkeleton(context.Background(), signingCIConfig(backend, "/work", signing)))

	g.config.Path = "/work"

	return g, fs
}

func decodeYAMLMap(t *testing.T, content string) map[string]any {
	t.Helper()

	var doc map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(content), &doc), "generated CI must stay valid YAML:\n%s", content)

	return doc
}

type workflowStep struct {
	Name string            `yaml:"name"`
	If   string            `yaml:"if"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
	With map[string]any    `yaml:"with"`
}

type workflowJob struct {
	If          string            `yaml:"if"`
	Needs       string            `yaml:"needs"`
	Permissions map[string]string `yaml:"permissions"`
	Steps       []workflowStep    `yaml:"steps"`
}

type workflow struct {
	Permissions map[string]string      `yaml:"permissions"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

func (j workflowJob) step(t *testing.T, name string) (int, workflowStep) {
	t.Helper()

	i := slices.IndexFunc(j.Steps, func(s workflowStep) bool { return s.Name == name })
	require.GreaterOrEqual(t, i, 0, "no step named %q", name)

	return i, j.Steps[i]
}

func readReleaseWorkflow(t *testing.T, fs afero.Fs) (raw string, wf workflow) {
	t.Helper()

	raw = readGenerated(t, fs, "/work/"+githubReleaseWorkflow)
	require.NoError(t, yaml.Unmarshal([]byte(raw), &wf), "%s", raw)

	return raw, wf
}

// A pull request build has no OIDC token, so a snapshot must not reach the
// signs block (#153).
func TestGitHubWorkflow_SnapshotSkipsSigningOnlyWhenSigned(t *testing.T) {
	t.Parallel()

	args := func(signing ManifestSigning) any {
		_, fs := generateSigningCI(t, forge.GithubFeature, signing)
		_, wf := readReleaseWorkflow(t, fs)
		_, run := wf.Jobs["snapshot"].step(t, "Run GoReleaser (snapshot)")

		return run.With["args"]
	}

	assert.Equal(t, "release --clean --snapshot --skip=sign", args(kmsSigning))
	assert.Equal(t, "release --clean --snapshot", args(ManifestSigning{}))
}

// Only the tag job may write to the repository, take an OIDC token or be given
// a secret, whatever the project turns on.
func TestGitHubWorkflow_OnlyTheTagJobGetsWritesAndSecrets(t *testing.T) {
	t.Parallel()

	cfg := homebrewConfig(forge.GithubFeature, "github.com", "acme/homebrew-tap")
	cfg.Signing = kmsSigning

	fs := afero.NewMemMapFs()
	require.NoError(t, newSkeletonGeneratorForTest(t, fs).GenerateSkeleton(context.Background(), cfg))

	raw, wf := readReleaseWorkflow(t, fs)
	require.Len(t, wf.Jobs, 2)
	assert.Equal(t, map[string]string{"contents": "read"}, wf.Permissions)

	snapshot, release := wf.Jobs["snapshot"], wf.Jobs["release"]

	assert.Equal(t, "${{ !startsWith(github.ref, 'refs/tags/v') }}", snapshot.If)
	assert.Empty(t, snapshot.Permissions, "the snapshot job keeps the workflow's read-only token")

	// Everything but the release job, so no key the structs above leave out hides one.
	var whole map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(raw), &whole))

	jobs, ok := whole["jobs"].(map[string]any)
	require.True(t, ok)
	delete(jobs, "release")
	require.Contains(t, jobs, "snapshot")

	rendered, err := yaml.Marshal(whole)
	require.NoError(t, err)
	assert.NotContains(t, string(rendered), "secrets")
	assert.NotContains(t, string(rendered), "vars.")

	_, checkout := snapshot.step(t, "Checkout")
	assert.Equal(t, false, checkout.With["persist-credentials"])

	assert.Equal(t, "${{ startsWith(github.ref, 'refs/tags/v') }}", release.If)
	assert.Equal(t, "write", release.Permissions["contents"])
	assert.Equal(t, "write", release.Permissions["id-token"])

	_, run := release.step(t, "Run GoReleaser (release)")
	assert.Equal(t, "release --clean", run.With["args"])
	assert.Contains(t, run.Env, "GITHUB_TOKEN")
	assert.Contains(t, run.Env, "HOMEBREW_TAP_TOKEN")
	assert.Contains(t, run.Env, "APPLE_DEV_CERT")
}

var (
	usesLine    = regexp.MustCompile(`(?m)uses: (\S+)(.*)$`)
	pinnedUse   = regexp.MustCompile(`^[\w./-]+@[0-9a-f]{40}$`)
	pinComment  = regexp.MustCompile(`^ # v\d+\.\d+\.\d+$`)
	pipInstall  = regexp.MustCompile(`(?m)pip install (.*)$`)
	pinnedWheel = regexp.MustCompile(`^[a-z0-9-]+==[\d.]+$`)
)

// Renovate reads the version comment to move a commit pin, so it has to be there.
func TestGitHubWorkflows_PinWhatTheyRun(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, kmsSigning)

	files, err := afero.Glob(fs, "/work/.github/workflows/*.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, file := range files {
		content := readGenerated(t, fs, file)

		for _, m := range usesLine.FindAllStringSubmatch(content, -1) {
			assert.Regexp(t, pinnedUse, m[1], file)
			assert.Regexp(t, pinComment, m[2], file)
		}

		for _, m := range pipInstall.FindAllStringSubmatch(content, -1) {
			assert.Regexp(t, pinnedWheel, m[1], file)
		}
	}
}

// zensical only builds a site, so Pages gets it from GitHub's own actions (#367).
func TestGitHubDocsWorkflow_BuildsThenPublishes(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, kmsSigning)

	var wf workflow
	require.NoError(t, yaml.Unmarshal([]byte(readGenerated(t, fs, "/work/.github/workflows/docs.yaml")), &wf))
	assert.Equal(t, map[string]string{"contents": "read"}, wf.Permissions)
	require.Len(t, wf.Jobs, 2)

	build, publish := wf.Jobs["build"], wf.Jobs["publish"]

	assert.Empty(t, build.Permissions)
	assert.True(t, slices.ContainsFunc(build.Steps, func(s workflowStep) bool { return s.Run == "zensical build" }))
	upload := build.Steps[len(build.Steps)-1]
	assert.Contains(t, upload.Uses, "actions/upload-pages-artifact@")
	assert.Equal(t, "site", upload.With["path"])

	assert.Equal(t, "build", publish.Needs)
	assert.Equal(t, map[string]string{"pages": "write", "id-token": "write"}, publish.Permissions)
	require.Len(t, publish.Steps, 1)
	assert.Contains(t, publish.Steps[0].Uses, "actions/deploy-pages@")
}

// Without these managers the pins above would never move.
func TestGitHubRenovateConfig_KeepsThePinsCurrent(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, kmsSigning)

	// Once its comments are gone, the file is YAML too, bar the doubled backslashes.
	raw := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(readGenerated(t, fs, "/work/.github/renovate.json5"), "")

	var cfg struct {
		EnabledManagers []string `yaml:"enabledManagers"`
		CustomManagers  []struct {
			CustomType          string   `yaml:"customType"`
			ManagerFilePatterns []string `yaml:"managerFilePatterns"`
			MatchStrings        []string `yaml:"matchStrings"`
			DatasourceTemplate  string   `yaml:"datasourceTemplate"`
		} `yaml:"customManagers"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(strings.ReplaceAll(raw, `\\`, `\`)), &cfg))

	assert.Contains(t, cfg.EnabledManagers, "github-actions")
	assert.Contains(t, cfg.EnabledManagers, "custom.regex")

	require.Len(t, cfg.CustomManagers, 1)
	pip := cfg.CustomManagers[0]
	assert.Equal(t, "regex", pip.CustomType)
	assert.Equal(t, "pypi", pip.DatasourceTemplate)

	const docs = ".github/workflows/docs.yaml"

	require.Len(t, pip.ManagerFilePatterns, 1)
	assert.Regexp(t, strings.Trim(pip.ManagerFilePatterns[0], "/"), docs)

	require.Len(t, pip.MatchStrings, 1)
	match := regexp.MustCompile(pip.MatchStrings[0]).FindStringSubmatch(readGenerated(t, fs, "/work/"+docs))
	require.Len(t, match, 3)
	assert.Equal(t, "zensical", match[1])
	assert.NotEmpty(t, match[2])
}

// A tag release needs the signer role and sigillum before GoReleaser runs.
func TestGitHubWorkflow_TagReleaseGetsRoleAndSigillum(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, kmsSigning)
	_, wf := readReleaseWorkflow(t, fs)
	job := wf.Jobs["release"]

	roleAt, role := job.step(t, "Assume the signer role")
	assert.Contains(t, role.Uses, "aws-actions/configure-aws-credentials@")
	assert.Equal(t, "${{ vars.SIGNER_ROLE_ARN }}", role.With["role-to-assume"])
	assert.Equal(t, "us-east-1", role.With["aws-region"])
	assert.Equal(t, "sts.amazonaws.com", role.With["audience"])

	installAt, install := job.step(t, "Install sigillum")
	assert.Equal(t, sigillumInstall, install.Run)

	runAt, _ := job.step(t, "Run GoReleaser (release)")
	assert.Less(t, roleAt, runAt)
	assert.Less(t, installAt, runAt)
}

// A local-key backend has no role to assume, but still calls sigillum.
func TestGitHubWorkflow_LocalBackendInstallsSigillumWithoutARole(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, localSigning)
	wf := readGenerated(t, fs, "/work/"+githubReleaseWorkflow)

	assert.Contains(t, wf, "--skip=sign")
	assert.Contains(t, wf, sigillumInstall)
	assert.NotContains(t, wf, "SIGNER_ROLE_ARN")
}

// GitLab's half of the ticket: the tag job needs the OIDC token and the role.
func TestGitLabPipeline_TagJobGetsOIDCAndGtb(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GitlabFeature, kmsSigning)
	doc := decodeYAMLMap(t, readGenerated(t, fs, "/work/"+gitlabPipeline))

	job, ok := doc["goreleaser"].(map[string]any)
	require.True(t, ok, "signing adds a goreleaser overlay")

	tokens, ok := job["id_tokens"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"aud": "sts.amazonaws.com"}, tokens["AWS_WEB_IDENTITY_TOKEN"])

	vars, ok := job["variables"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "${SIGNER_ROLE_ARN}", vars["AWS_ROLE_ARN"])
	assert.Equal(t, "us-east-1", vars["AWS_REGION"])
	assert.NotEmpty(t, vars["AWS_WEB_IDENTITY_TOKEN_FILE"])

	before, ok := job["before_script"].([]any)
	require.True(t, ok)
	require.Len(t, before, 1)
	assert.Contains(t, before[0], "AWS_WEB_IDENTITY_TOKEN_FILE")
}

func TestGitLabPipeline_UnsignedProjectHasNoOverlay(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GitlabFeature, ManifestSigning{})
	doc := decodeYAMLMap(t, readGenerated(t, fs, "/work/"+gitlabPipeline))

	assert.NotContains(t, doc, "goreleaser")
}

// A bare job key is an invalid pipeline, so with nothing to overlay there's no key.
func TestGitLabPipeline_LocalBackendNeedsNoOverlay(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GitlabFeature, localSigning)
	doc := decodeYAMLMap(t, readGenerated(t, fs, "/work/"+gitlabPipeline))

	assert.NotContains(t, doc, "goreleaser", "the goreleaser image carries sigillum")
}

// The GitLab goreleaser component hands the job the release store's keys, and
// static keys outrank the web-identity token in the AWS SDK's chain. On GitHub
// the role step supplies exactly those variables, so blanking them there would
// remove the only credentials the signer has.
func TestGoreleaserSigns_BlanksStoreKeysOnlyOnGitLabKMS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		backend props.FeatureID
		signing ManifestSigning
		blanks  bool
	}{
		{"gitlab kms", forge.GitlabFeature, kmsSigning, true},
		{"gitlab local", forge.GitlabFeature, localSigning, false},
		{"github kms", forge.GithubFeature, kmsSigning, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, fs := generateSigningCI(t, tt.backend, tt.signing)
			gr := readGenerated(t, fs, "/work/.goreleaser.yaml")
			decodeYAMLMap(t, gr)

			if tt.blanks {
				assert.Contains(t, gr, `- "AWS_ACCESS_KEY_ID="`)
				assert.Contains(t, gr, `- "AWS_SECRET_ACCESS_KEY="`)

				return
			}

			assert.NotContains(t, gr, "AWS_ACCESS_KEY_ID")
		})
	}
}

// `gtb enable signing` is how the block appears on an existing project, so the
// CI half has to arrive with it rather than waiting for a full regenerate.
func TestEnableSigning_RendersTheCIFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		backend props.FeatureID
		relPath string
	}{
		{"github", forge.GithubFeature, githubReleaseWorkflow},
		{"gitlab", forge.GitlabFeature, gitlabPipeline},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			g, fs := generateSigningCI(t, tt.backend, ManifestSigning{})
			require.NotContains(t, readGenerated(t, fs, "/work/"+tt.relPath), signerRoleVariable)

			require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

			rendered := readGenerated(t, fs, "/work/"+tt.relPath)
			assert.Contains(t, rendered, signerRoleVariable)

			m, err := g.loadManifest()
			require.NoError(t, err)
			assert.Equal(t, calculateHash([]byte(rendered)), m.Hashes[tt.relPath],
				"the new render is gtb's baseline, so a later regenerate sees no edit")

			require.NoError(t, g.DisableSigning(context.Background()))
			assert.NotContains(t, readGenerated(t, fs, "/work/"+tt.relPath), signerRoleVariable)
		})
	}
}

// Enabling signing with no key id wires verification only, so CI stays as it is.
func TestEnableSigning_WithoutKeyIDLeavesCIAlone(t *testing.T) {
	t.Parallel()

	g, fs := generateSigningCI(t, forge.GithubFeature, ManifestSigning{})
	before := readGenerated(t, fs, "/work/"+githubReleaseWorkflow)

	require.NoError(t, g.EnableSigning(context.Background(), ManifestSigning{ExternalKeyEmail: "release@acme.dev"}))

	assert.Equal(t, before, readGenerated(t, fs, "/work/"+githubReleaseWorkflow))
}

type capturedLogs interface {
	Contains(substr string) bool
	Entries() []logger.Entry
}

func loggedReason(logs capturedLogs, reason string) bool {
	return slices.ContainsFunc(logs.Entries(), func(entry logger.Entry) bool {
		return slices.Contains(entry.Keyvals, any(reason))
	})
}

// A generator with its own logger and its own ignore rules, because the one that
// scaffolded the project has already cached a rule set with no ignore file in it.
func signingCIGenerator(t *testing.T, fs afero.Fs, overwrite OverwriteMode) (*Generator, capturedLogs) {
	t.Helper()

	buf := logger.NewBuffer()
	g := New(&props.Props{FS: fs, Logger: buf, Config: emptyTestStore(t)}, &Config{Path: "/work", Overwrite: overwrite})
	g.runCommand = func(_ context.Context, _, _ string, _ ...string) ([]byte, error) {
		return nil, nil
	}

	return g, buf
}

func setTemplateSource(t *testing.T, g *Generator, suppliedPath string) {
	t.Helper()

	m, err := g.loadManifest()
	require.NoError(t, err)

	m.Properties.Templates = []TemplateSource{{
		Name: "acme", Type: "git", Location: "acme/templates", Ref: "v1",
		Hashes: map[string]string{suppliedPath: "hash"},
	}}
	require.NoError(t, g.writeManifest(m))
}

func TestEnableSigning_ProtectsACIFileGtbDoesNotOwn(t *testing.T) {
	t.Parallel()

	const edited = "# my own pipeline\n"

	tests := []struct {
		name   string
		setup  func(t *testing.T, fs afero.Fs, g *Generator)
		reason string
	}{
		{"listed in .gtb/ignore", func(t *testing.T, fs afero.Fs, _ *Generator) {
			t.Helper()
			require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte(githubReleaseWorkflow+"\n"), 0o644))
		}, "it is listed in .gtb/ignore"},
		{"edited, overwrite refused", func(*testing.T, afero.Fs, *Generator) {}, "it has edits gtb won't overwrite"},
		{"supplied by a template source", func(t *testing.T, _ afero.Fs, g *Generator) {
			t.Helper()
			setTemplateSource(t, g, githubReleaseWorkflow)
		}, "a template source supplies it"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, fs := generateSigningCI(t, forge.GithubFeature, ManifestSigning{})
			require.NoError(t, afero.WriteFile(fs, "/work/"+githubReleaseWorkflow, []byte(edited), 0o644))

			g, buf := signingCIGenerator(t, fs, "deny")
			tt.setup(t, fs, g)

			require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

			assert.Equal(t, edited, readGenerated(t, fs, "/work/"+githubReleaseWorkflow))
			assert.True(t, buf.Contains("CI file not modified"), "the author is told what to bring across")
			assert.True(t, loggedReason(buf, tt.reason), "the advisory says why")
			assert.True(t, buf.Contains("sigillum on PATH"), "the signs block calls sigillum, so that's what to install")
		})
	}
}

// A template source that doesn't supply the CI file has no claim on it.
func TestEnableSigning_RendersCIBesideAnUnrelatedTemplateSource(t *testing.T) {
	t.Parallel()

	_, fs := generateSigningCI(t, forge.GithubFeature, ManifestSigning{})
	g, _ := signingCIGenerator(t, fs, "deny")
	setTemplateSource(t, g, "docs/index.md")

	require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

	assert.Contains(t, readGenerated(t, fs, "/work/"+githubReleaseWorkflow), signerRoleVariable)
}

// A project that enabled signing when gtb signed has to move to sigillum on the
// next enable, along with the install step its CI file no longer needs.
func TestEnableSigning_MovesAnExistingBlockFromGtbToSigillum(t *testing.T) {
	t.Parallel()

	const path = "/work/.goreleaser.yaml"

	_, fs := generateSigningCI(t, forge.GitlabFeature, kmsSigning)
	g, _ := signingCIGenerator(t, fs, "deny")

	old := strings.Replace(readGenerated(t, fs, path), "cmd: sigillum", "cmd: gtb", 1)
	require.NoError(t, afero.WriteFile(fs, path, []byte(old), 0o644))

	m, err := g.loadManifest()
	require.NoError(t, err)
	m.Hashes[goreleaserAssetRelPath] = calculateHash([]byte(old))
	require.NoError(t, g.writeManifest(m))

	require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

	got := readGenerated(t, fs, path)
	assert.Contains(t, got, "cmd: sigillum")
	assert.NotContains(t, got, "cmd: gtb")
}

// A GitLab project that enabled signing before the store keys were blanked has
// gtb's block without them. Re-running enable has to bring it up to date.
func TestEnableSigning_RefreshesGtbsOwnSignsBlock(t *testing.T) {
	t.Parallel()

	const path = "/work/.goreleaser.yaml"

	withoutBlanks := func(t *testing.T, fs afero.Fs) string {
		t.Helper()

		var kept []string

		for line := range strings.Lines(readGenerated(t, fs, path)) {
			if !strings.Contains(line, "env:") && !strings.Contains(line, "AWS_") {
				kept = append(kept, line)
			}
		}

		return strings.Join(kept, "")
	}

	t.Run("unedited file is updated", func(t *testing.T) {
		t.Parallel()

		_, fs := generateSigningCI(t, forge.GitlabFeature, kmsSigning)
		g, _ := signingCIGenerator(t, fs, "deny")

		old := withoutBlanks(t, fs)
		require.NoError(t, afero.WriteFile(fs, path, []byte(old), 0o644))

		m, err := g.loadManifest()
		require.NoError(t, err)
		m.Hashes[goreleaserAssetRelPath] = calculateHash([]byte(old))
		require.NoError(t, g.writeManifest(m))

		require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

		updated := readGenerated(t, fs, path)
		decodeYAMLMap(t, updated)
		assert.Contains(t, updated, `- "AWS_ACCESS_KEY_ID="`)
		assert.Equal(t, 1, strings.Count(updated, "\nsigns:\n"))

		m, err = g.loadManifest()
		require.NoError(t, err)
		assert.Equal(t, calculateHash([]byte(updated)), m.Hashes[goreleaserAssetRelPath])
	})

	t.Run("edited file is left with an advisory", func(t *testing.T) {
		t.Parallel()

		_, fs := generateSigningCI(t, forge.GitlabFeature, kmsSigning)
		g, buf := signingCIGenerator(t, fs, "deny")

		old := withoutBlanks(t, fs)
		require.NoError(t, afero.WriteFile(fs, path, []byte(old), 0o644))

		require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

		assert.Equal(t, old, readGenerated(t, fs, path))
		assert.True(t, buf.Contains("Release config not modified"))
	})

	t.Run("a current block is left alone, without an advisory", func(t *testing.T) {
		t.Parallel()

		_, fs := generateSigningCI(t, forge.GitlabFeature, kmsSigning)
		g, buf := signingCIGenerator(t, fs, "deny")
		before := readGenerated(t, fs, path)

		require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

		assert.Equal(t, before, readGenerated(t, fs, path))
		assert.False(t, buf.Contains("Release config not modified"))
	})
}

func TestEnableSigning_LeavesADeletedCIFileDeleted(t *testing.T) {
	t.Parallel()

	g, fs := generateSigningCI(t, forge.GithubFeature, ManifestSigning{})
	require.NoError(t, fs.Remove("/work/"+githubReleaseWorkflow))

	require.NoError(t, g.EnableSigning(context.Background(), kmsSigning))

	exists, err := afero.Exists(fs, "/work/"+githubReleaseWorkflow)
	require.NoError(t, err)
	assert.False(t, exists)
}
