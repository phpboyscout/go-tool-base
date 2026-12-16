package pluginhost

import (
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
)

func TestSplitHostFlags(t *testing.T) {
	t.Parallel()

	hostFlags := pflag.NewFlagSet("root", pflag.ContinueOnError)
	hostFlags.String("config", "", "")
	hostFlags.Bool("ci", false, "")
	hostFlags.BoolP("debug", "d", false, "")

	for name, tc := range map[string]struct {
		args, host, plugin []string
	}{
		"anywhere": {
			args:   []string{"echo", "--ci", "hello", "--config", "/c.yaml", "--shout"},
			host:   []string{"--ci", "--config", "/c.yaml"},
			plugin: []string{"echo", "hello", "--shout"},
		},
		"inline value and shorthand": {
			args:   []string{"--config=/c.yaml", "-d", "echo", "-p", "x"},
			host:   []string{"--config=/c.yaml", "-d"},
			plugin: []string{"echo", "-p", "x"},
		},
		"after the terminator": {
			args:   []string{"echo", "--", "--ci"},
			plugin: []string{"echo", "--", "--ci"},
		},
		"a value flag at the end": {
			args:   []string{"echo", "--config"},
			host:   []string{"--config"},
			plugin: []string{"echo"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			host, plugin := splitHostFlags(hostFlags, tc.args)
			assert.Equal(t, tc.host, host)
			assert.Equal(t, tc.plugin, plugin)
		})
	}
}
