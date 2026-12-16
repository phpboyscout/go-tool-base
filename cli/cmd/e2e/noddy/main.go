// Command noddy is the e2e binary's test plugin: one command per behaviour
// the plugin scenarios drive (spec 0223 D60).
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gitlab.com/phpboyscout/go/plugin"
)

// listedKey is the one config key noddy may ask its host to resolve.
const listedKey = "plugins.noddy.token"

// errEmptyKettle is the failure the fail command reports, with failExitCode,
// which is neither the host's usage code nor its plugin-ended code.
var errEmptyKettle = errors.New("the kettle is empty")

const failExitCode = 4

func main() {
	plugin.Main(&plugin.Plugin{
		Name:    "noddy",
		Host:    "gtb",
		Version: "1.0.0",
		Secrets: []string{listedKey},
		Commands: []*plugin.Command{
			{
				Name:  "echo",
				Short: "Print the arguments",
				Flags: []plugin.Flag{{Name: "shout", Type: plugin.Bool}},
				Run:   echo,
			},
			{Name: "secret", Short: "Print the token the host resolves", Run: secret},
			{Name: "fail", Short: "Fail with exit code 4", Run: fail},
			{Name: "serve", Short: "Run until cancelled", Run: serve},
		},
	})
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

func fail(context.Context, *plugin.Invocation) error {
	return plugin.Exit(failExitCode, errEmptyKettle, "fill it and run again")
}

func serve(ctx context.Context, inv *plugin.Invocation) error {
	_, _ = fmt.Fprintln(inv.Stdout(), "serving")

	<-ctx.Done()

	_, _ = fmt.Fprintln(inv.Stdout(), "stopped cleanly")

	return ctx.Err()
}
