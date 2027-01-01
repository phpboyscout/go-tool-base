// Command noddy is the e2e binary's test plugin: one command per behaviour
// the plugin scenarios drive (spec 0223 D60).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/hostrevocation"
	"google.golang.org/protobuf/encoding/protojson"
)

// pluginName is the name the plugin is installed under, set by the linker for
// any other than noddy. An emulated runner can replace argv[0], where the host
// passes the same name.
var pluginName = "noddy"

// listedKey is the one config key the plugin may ask its host to resolve. A
// secret must sit in the installed name's section (spec 0223 D42).
var listedKey = "plugins." + pluginName + ".token"

// errEmptyKettle is the failure the fail command reports, with failExitCode,
// which is neither the host's usage code nor its plugin-ended code.
var errEmptyKettle = errors.New("the kettle is empty")

const (
	failExitCode = 4
	filePerm     = 0o600
)

// revocationAuthority is the public key that signs the host's revocation
// lists. Only the build of noddy that checks its host has one, set by the
// linker.
var revocationAuthority string

// hostCheck is the check a plugin author builds in (spec 0223 D84).
func hostCheck() func(plugin.HostInfo) error {
	if revocationAuthority == "" {
		return nil
	}

	return hostrevocation.Check{Plugin: pluginName, Tool: "gtb", AuthorityKey: revocationAuthority}.CheckHost
}

func main() {
	plugin.Main(&plugin.Plugin{
		CheckHost: hostCheck(),
		Name:      pluginName,
		Host:      "gtb",
		Version:   "1.0.0",
		Secrets:   []string{listedKey},
		Config:    newConfig(),
		// Host config noddy reads field by field: a section, and each entry
		// of a list (spec 0233).
		ConfigKeys: []plugin.ConfigKey{
			{Key: "kettles.main", Field: "main"},
			{Key: "kettles.spares", Field: "spares"},
		},
		Commands: []*plugin.Command{
			{
				Name:  "echo",
				Short: "Print the arguments",
				Args:  plugin.Args{Unbounded: true},
				Flags: []plugin.Flag{{Name: "shout", Type: plugin.Bool}},
				Run:   echo,
			},
			{Name: "secret", Short: "Print the token the host resolves", Run: secret},
			{Name: "fail", Short: "Fail with exit code 4", Run: fail},
			{Name: "serve", Short: "Run until cancelled", Run: serve},
			{Name: "read", Short: "Print a file", Args: plugin.Args{Min: 1, Max: 1}, Run: read},
			{
				Name:  "write",
				Short: "Write a file",
				Flags: []plugin.Flag{{Name: "out", Type: plugin.String}},
				Run:   write,
			},
			{Name: "scratch", Short: "Leave a file in the scratch space and print its path", Run: scratch},
			{Name: "config", Short: "Print the config the host sent", Run: printConfig},
		},
	})
}

func printConfig(_ context.Context, inv *plugin.Invocation) error {
	cfg := newConfig()
	if err := inv.Config(cfg); err != nil {
		return err
	}

	data, err := protojson.Marshal(cfg)
	if err != nil {
		return err
	}

	// protojson varies its spacing on purpose, and a scenario step cannot hold
	// a quote, so both go.
	var out bytes.Buffer
	if err := json.Compact(&out, data); err != nil {
		return err
	}

	_, err = fmt.Fprintln(inv.Stdout(), strings.ReplaceAll(out.String(), `"`, ""))

	return err
}

func echo(_ context.Context, inv *plugin.Invocation) error {
	out := strings.Join(inv.Args, " ")

	if shout, _ := inv.Bool("shout"); shout {
		out = strings.ToUpper(out)
	}

	_, err := fmt.Fprintln(inv.Stdout(), out)

	return err
}

func secret(ctx context.Context, inv *plugin.Invocation) error {
	v, err := inv.Secret(ctx, listedKey)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(inv.Stdout(), "token=%s\n", v)

	return err
}

func read(_ context.Context, inv *plugin.Invocation) error {
	data, err := os.ReadFile(inv.Args[0])
	if err != nil {
		return err
	}

	_, err = inv.Stdout().Write(data)

	return err
}

func write(_ context.Context, inv *plugin.Invocation) error {
	out, _ := inv.String("out")

	return os.WriteFile(out, []byte("written by noddy\n"), filePerm)
}

func scratch(_ context.Context, inv *plugin.Invocation) error {
	path := filepath.Join(os.TempDir(), "left-behind")
	if err := os.WriteFile(path, nil, filePerm); err != nil {
		return err
	}

	_, err := fmt.Fprintln(inv.Stdout(), path)

	return err
}

func fail(context.Context, *plugin.Invocation) error {
	return plugin.Exit(failExitCode, errEmptyKettle, "fill it and run again")
}

func serve(ctx context.Context, inv *plugin.Invocation) error {
	_, _ = fmt.Fprintln(inv.Stdout(), "serving")

	<-ctx.Done()

	_, _ = fmt.Fprintln(inv.Stdout(), "stopped cleanly")

	return ctx.Err()
}
