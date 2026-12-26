package installscript_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInstallScript_NamesAMissingTool(t *testing.T) {
	t.Parallel()

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}

	script, err := filepath.Abs("../../docs/install.sh")
	require.NoError(t, err)

	bin := t.TempDir()
	for _, tool := range []string{"curl", "jq", "uname", "tar", "mkdir", "mv", "sha256sum"} {
		require.NoError(t, os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"), 0o755))
	}

	cmd := exec.Command(bash, script)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + bin, "HOME=" + t.TempDir(), "GTB_NON_INTERACTIVE=true"}

	out, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "'awk' is not installed")
}
