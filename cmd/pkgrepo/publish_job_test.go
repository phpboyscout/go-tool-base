package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// The group's variables for the store have R2_ names, and nothing but a job's
// own mapping gives the script the AWS_ ones it reads (v0.59.0 published none).
func TestThePublishJobHasTheStoresKeys(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../.gitlab-ci.yml")
	require.NoError(t, err)

	var jobs map[string]yaml.Node
	require.NoError(t, yaml.Unmarshal(raw, &jobs))

	job, ok := jobs["package-publish"]
	require.True(t, ok, "no package-publish job")

	var publish struct {
		Script    []string          `yaml:"script"`
		Variables map[string]string `yaml:"variables"`
	}
	require.NoError(t, job.Decode(&publish))
	require.Len(t, publish.Script, 1)

	assert.Contains(t, publish.Script[0], "scripts/publish-repos.sh")
	assert.Equal(t, "$R2_RELEASE_ACCESS_KEY_ID", publish.Variables["AWS_ACCESS_KEY_ID"])
	assert.Equal(t, "$R2_RELEASE_SECRET_ACCESS_KEY", publish.Variables["AWS_SECRET_ACCESS_KEY"])
}
