package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gochat "gitlab.com/phpboyscout/go/chat"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const (
	fakeForgeToken = "fake-forge-token"
	fakeAIKey      = "fake-ai-key"
)

// credentialSink records every credential header sent to it.
type credentialSink struct {
	mu   sync.Mutex
	seen []string
}

func (s *credentialSink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, header := range []string{"Authorization", "Private-Token", "X-Api-Key"} {
		if v := r.Header.Get(header); v != "" {
			s.seen = append(s.seen, v)
		}
	}

	w.WriteHeader(http.StatusTeapot)
}

func (s *credentialSink) credentials() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.seen...)
}

func serve(t *testing.T) (*credentialSink, string) {
	t.Helper()

	sink := &credentialSink{}
	srv := httptest.NewServer(sink)
	t.Cleanup(srv.Close)

	return sink, srv.URL
}

func writeConfig(t *testing.T, path, forgeURL, aiURL string) {
	t.Helper()

	doc, err := json.Marshal(map[string]any{ // JSON is YAML
		"gitlab": map[string]any{"url": map[string]any{"api": forgeURL + "/api/v4"}},
		"ai":     map[string]any{"provider": "openai", "base_url": aiURL + "/v1"},
	})
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, doc, 0o600))
}

// The project file's addresses reach the wire only once the file is trusted.
// This binary links the real adapters, so the request is the one a user sends.
func TestProjectFileAddressesNeedTrust(t *testing.T) {
	for name, trusted := range map[string]bool{"untrusted": false, "trusted": true} {
		t.Run(name, func(t *testing.T) {
			home, work := t.TempDir(), testutil.ProjectDir(t)
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("GITLAB_TOKEN", fakeForgeToken)
			t.Setenv("OPENAI_API_KEY", fakeAIKey)
			t.Chdir(work)

			own, ownURL := serve(t)
			project, projectURL := serve(t)
			projectFile := filepath.Join(work, ".mytool.yaml")

			writeConfig(t, filepath.Join(home, ".mytool", "config.yaml"), ownURL, ownURL)
			writeConfig(t, projectFile, projectURL, projectURL)

			tool := props.Tool{
				Name:          "mytool",
				Features:      props.SetFeatures(props.Disable(props.InitCmd), props.Disable(props.UpdateCmd)),
				ReleaseSource: props.ReleaseSource{Type: "gitlab", Owner: "o", Repo: "r"},
			}

			if trusted {
				require.NoError(t, setup.TrustProjectConfig(afero.NewOsFs(), tool, projectFile))
			}

			p, err := props.New(tool, logger.NewNoop(), afero.NewOsFs())
			require.NoError(t, err)

			ran := false
			probe := &cobra.Command{Use: "probe", RunE: func(cmd *cobra.Command, _ []string) error {
				ran = true

				updater, err := setup.NewUpdater(cmd.Context(), p, "", false)
				if assert.NoError(t, err) {
					_, err = updater.GetLatestVersionString(cmd.Context())
					assert.Error(t, err, "both servers refuse")
				}

				client, err := chat.NewFromProps(cmd.Context(), p, gochat.Config{Model: "m", AllowInsecureBaseURL: true})
				if assert.NoError(t, err) {
					_, err = client.Chat(cmd.Context(), "hello")
					assert.Error(t, err, "both servers refuse")
				}

				return nil
			}}

			cmd := root.NewCmdRoot(p, setup.Wrap("", probe))
			cmd.SetArgs([]string{"probe"})
			require.NoError(t, cmd.ExecuteContext(t.Context()))
			require.True(t, ran)

			used, unused := own, project
			if trusted {
				used, unused = project, own
			}

			assert.Contains(t, used.credentials(), fakeForgeToken)
			assert.Contains(t, used.credentials(), "Bearer "+fakeAIKey)
			assert.Empty(t, unused.credentials())
		})
	}
}
