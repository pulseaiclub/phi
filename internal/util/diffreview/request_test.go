package diffreview

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDiffArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want *DiffRequest
		err  string
	}{
		{name: "picker", want: nil},
		{name: "local", args: []string{"local"}, want: &DiffRequest{Mode: DiffLocal}},
		{name: "staged", args: []string{"staged"}, want: &DiffRequest{Mode: DiffStaged}},
		{name: "last", args: []string{"last"}, want: &DiffRequest{Mode: DiffLast}},
		{name: "last revision 1", args: []string{"last@1"}, want: &DiffRequest{
			Mode: DiffLast, LastRevision: 1,
		}},
		{name: "last revision 2", args: []string{"last@2", "@a.go"}, want: &DiffRequest{
			Mode: DiffLast, LastRevision: 2, Paths: []string{"a.go"},
		}},
		{name: "last revision 3", args: []string{"last@3"}, want: &DiffRequest{
			Mode: DiffLast, LastRevision: 3,
		}},
		{name: "local paths", args: []string{"local", "@a.go", "@b.go"}, want: &DiffRequest{
			Mode: DiffLocal, Paths: []string{"a.go", "b.go"},
		}},
		{name: "default paths", args: []string{"@a.go"}, want: &DiffRequest{
			Mode: DiffLocal, Paths: []string{"a.go"},
		}},
		{name: "legacy head", args: []string{"HEAD"}, err: `unknown diff mode "HEAD"; use local, staged, or last`},
		{
			name: "legacy staged",
			args: []string{"--staged"},
			err:  `unknown diff mode "--staged"; use local, staged, or last`,
		},
		{
			name: "legacy cached",
			args: []string{"--cached"},
			err:  `unknown diff mode "--cached"; use local, staged, or last`,
		},
		{
			name: "passthrough",
			args: []string{"--", "git", "show", "HEAD~1"},
			err:  `unknown diff mode "--"; use local, staged, or last`,
		},
		{name: "revision", args: []string{"HEAD~1"}, err: `unknown diff mode "HEAD~1"; use local, staged, or last`},
		{
			name: "bare path",
			args: []string{"local", "a.go"},
			err:  "diff paths must use @path, for example: /diff local @internal/app.go",
		},
		{
			name: "empty path",
			args: []string{"@"},
			err:  "diff paths must use @path, for example: /diff local @internal/app.go",
		},
		{
			name: "last revision zero",
			args: []string{"last@0"},
			err:  "diff last revision must be a positive integer, for example: last@2",
		},
		{
			name: "last revision negative",
			args: []string{"last@-1"},
			err:  "diff last revision must be a positive integer, for example: last@2",
		},
		{
			name: "last revision missing",
			args: []string{"last@"},
			err:  "diff last revision must be a positive integer, for example: last@2",
		},
		{
			name: "last revision non-numeric",
			args: []string{"last@abc"},
			err:  "diff last revision must be a positive integer, for example: last@2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDiffArgs(tc.args)
			if tc.err != "" {
				require.Error(t, err)
				assert.Equal(t, tc.err, err.Error())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestLabelForRequest(t *testing.T) {
	assert.Equal(t, "Local changes", LabelForRequest(DiffRequest{Mode: DiffLocal}))
	assert.Equal(t, "Staged changes - a.go", LabelForRequest(DiffRequest{
		Mode: DiffStaged, Paths: []string{"a.go"},
	}))
	assert.Equal(t, "Last commit", LabelForRequest(DiffRequest{Mode: DiffLast}))
	assert.Equal(t, "Commit 2 - a.go", LabelForRequest(DiffRequest{
		Mode: DiffLast, LastRevision: 2, Paths: []string{"a.go"},
	}))
}
