package gomod_test

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/gomod"
)

const lib = "example.com/lib"

func filesOf(files map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		src, ok := files[name]
		if !ok {
			return nil, fs.ErrNotExist
		}

		return []byte(src), nil
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	const (
		tool   = "module example.com/tool\n\n"
		at1    = "require example.com/lib v0.1.0\n"
		inWork = "go 1.26\n\nuse ./tool\n"
	)

	tests := map[string]struct {
		files map[string]string
		r     gomod.Resolver
		want  gomod.Resolution
	}{
		"no go.mod anywhere": {want: gomod.Resolution{NoModule: true}},
		"a require line": {
			files: map[string]string{"/w/tool/go.mod": tool + at1},
			want:  gomod.Resolution{Version: "v0.1.0"},
		},
		"no line": {files: map[string]string{"/w/tool/go.mod": tool}},
		"the module of a folder above": {
			files: map[string]string{"/w/go.mod": tool + at1},
			want:  gomod.Resolution{Version: "v0.1.0"},
		},
		"a raise moves the line up": {
			files: map[string]string{"/w/tool/go.mod": tool + at1},
			r:     gomod.Resolver{Writes: true, Raise: "v0.3.0"},
			want:  gomod.Resolution{Version: "v0.3.0"},
		},
		"a raise never moves it down": {
			files: map[string]string{"/w/tool/go.mod": tool + "require example.com/lib v0.4.0\n"},
			r:     gomod.Resolver{Writes: true, Raise: "v0.3.0"},
			want:  gomod.Resolution{Version: "v0.4.0"},
		},
		"a go.mod about to be created ignores the folder above": {
			files: map[string]string{"/w/go.mod": tool + at1},
			r:     gomod.Resolver{Writes: true},
			want:  gomod.Resolution{NoModule: true},
		},
		"a replace with another version": {
			files: map[string]string{"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n\nreplace example.com/lib => example.com/lib v0.1.0\n"},
			want:  gomod.Resolution{Version: "v0.1.0", ReplacedIn: "/w/tool/go.mod"},
		},
		"a raise does not get past a replace": {
			files: map[string]string{"/w/tool/go.mod": tool + at1 + "replace example.com/lib => example.com/lib v0.1.0\n"},
			r:     gomod.Resolver{Writes: true, Raise: "v0.3.0"},
			want:  gomod.Resolution{Version: "v0.1.0", ReplacedIn: "/w/tool/go.mod"},
		},
		"a replace of a version the build does not use": {
			files: map[string]string{"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n\nreplace example.com/lib v0.2.0 => example.com/lib v0.1.0\n"},
			want:  gomod.Resolution{Version: "v0.3.0"},
		},
		"a replace of the version wins over one of any": {
			files: map[string]string{"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n\nreplace (\n\texample.com/lib v0.3.0 => example.com/lib v0.1.0\n\texample.com/lib => ../lib\n)\n"},
			want:  gomod.Resolution{Version: "v0.1.0", ReplacedIn: "/w/tool/go.mod"},
		},
		"a replace with a folder": {
			files: map[string]string{"/w/tool/go.mod": tool + at1 + "replace example.com/lib => ../lib\n"},
			want:  gomod.Resolution{Local: "../lib", ReplacedIn: "/w/tool/go.mod"},
		},
		"a replace with a fork": {
			files: map[string]string{"/w/tool/go.mod": tool + at1 + "replace example.com/lib => example.com/fork v1.0.0\n"},
			want:  gomod.Resolution{Fork: "example.com/fork", Version: "v1.0.0", ReplacedIn: "/w/tool/go.mod"},
		},
		"a workspace module needs a higher version": {
			files: map[string]string{
				"/w/go.work": "go 1.26\n\nuse (\n\t./tool\n\t./other\n)\n", "/w/tool/go.mod": tool + at1,
				"/w/other/go.mod": "module example.com/other\n\nrequire example.com/lib v0.3.0\n",
			},
			want: gomod.Resolution{Version: "v0.3.0", Workspace: "/w/go.work"},
		},
		"a workspace holds the module": {
			files: map[string]string{
				"/w/go.work": "go 1.26\n\nuse (\n\t./tool\n\t./lib\n)\n", "/w/tool/go.mod": tool + at1, "/w/lib/go.mod": "module example.com/lib\n",
			},
			want: gomod.Resolution{Local: "/w/lib", Workspace: "/w/go.work"},
		},
		"a workspace replace wins over the module's": {
			files: map[string]string{
				"/w/go.work":     inWork + "\nreplace example.com/lib => example.com/lib v0.1.0\n",
				"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n\nreplace example.com/lib => ../lib\n",
			},
			want: gomod.Resolution{Version: "v0.1.0", ReplacedIn: "/w/go.work", Workspace: "/w/go.work"},
		},
		"a workspace that does not use the project": {
			files: map[string]string{
				"/w/go.work":     "go 1.26\n\nuse ./other\n\nreplace example.com/lib => example.com/lib v0.1.0\n",
				"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n",
			},
			want: gomod.Resolution{Version: "v0.3.0"},
		},
		"GOWORK off": {
			files: map[string]string{
				"/w/go.work":     inWork + "\nreplace example.com/lib => example.com/lib v0.1.0\n",
				"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n",
			},
			r:    gomod.Resolver{GoWork: "off"},
			want: gomod.Resolution{Version: "v0.3.0"},
		},
		"GOWORK names a file": {
			files: map[string]string{
				"/else/my.work":  "go 1.26\n\nuse /w/tool\n\nreplace example.com/lib => example.com/lib v0.1.0\n",
				"/w/tool/go.mod": tool + "require example.com/lib v0.3.0\n",
			},
			r:    gomod.Resolver{GoWork: "/else/my.work"},
			want: gomod.Resolution{Version: "v0.1.0", ReplacedIn: "/else/my.work", Workspace: "/else/my.work"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tt.r.ReadFile = filesOf(tt.files)

			got, err := tt.r.Resolve("/w/tool", lib)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestResolve_Refuses(t *testing.T) {
	t.Parallel()

	const tool = "module example.com/tool\n"

	tests := map[string]struct {
		files  map[string]string
		goWork string
		parse  bool
	}{
		"a go.mod that does not parse":    {files: map[string]string{"/w/tool/go.mod": "nonsense here\n"}, parse: true},
		"a go.work that does not parse":   {files: map[string]string{"/w/tool/go.mod": tool, "/w/go.work": "nonsense here\n"}, parse: true},
		"a workspace module that doesn't": {files: map[string]string{"/w/tool/go.mod": tool, "/w/go.work": "go 1.26\n\nuse (\n\t./tool\n\t./b\n)\n", "/w/b/go.mod": "nonsense here\n"}, parse: true},
		"a GOWORK file that is not there": {files: map[string]string{"/w/tool/go.mod": tool}, goWork: "/gone.work"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := gomod.Resolver{ReadFile: filesOf(tt.files), GoWork: tt.goWork}.Resolve("/w/tool", lib)
			require.Error(t, err)

			if tt.parse {
				require.ErrorIs(t, err, gomod.ErrUnreadable)
			}
		})
	}

	denied := func(string) ([]byte, error) { return nil, fs.ErrPermission }

	_, err := gomod.Resolver{ReadFile: denied}.Resolve("/w/tool", lib)
	require.ErrorIs(t, err, fs.ErrPermission)
}
