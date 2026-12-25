package changeset

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dills122/kyn/internal/testrepo"
)

func TestIsGitRepository(t *testing.T) {
	repo := func(t *testing.T) string { return testrepo.New(t).Dir() }
	cases := []struct {
		name    string
		cwd     func(t *testing.T) string
		want    bool
		wantErr bool
		detail  string // git's own words, which the message must carry
	}{
		{name: "repository root", cwd: repo, want: true},
		{name: "subdirectory", want: true, cwd: func(t *testing.T) string {
			r := testrepo.New(t)
			r.Write("sub/a.txt", "a")
			return filepath.Join(r.Dir(), "sub")
		}},
		{name: "plain directory", cwd: func(t *testing.T) string { return t.TempDir() }},
		{name: "broken .git file", wantErr: true, cwd: func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: nowhere"), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}},
		{name: "git rejects its environment", wantErr: true, detail: "bogus count", cwd: func(t *testing.T) string {
			dir := repo(t)
			t.Setenv("LC_ALL", "C")
			t.Setenv("GIT_CONFIG_COUNT", "not-a-number")
			return dir
		}},
		{name: "git not found", wantErr: true, cwd: func(t *testing.T) string {
			dir := repo(t)
			t.Setenv("PATH", "")
			return dir
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := IsGitRepository(tc.cwd(t))
			if got != tc.want {
				t.Errorf("IsGitRepository = %t, want %t", got, tc.want)
			}
			if !tc.wantErr {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("want *Error, got %v", err)
			}
			const prefix = "cannot inspect the git repository: "
			if ce.Exit != 3 || !strings.HasPrefix(ce.Msg, prefix) || len(ce.Msg) == len(prefix) {
				t.Errorf("want exit 3 and %q with a detail; got %+v", prefix, ce)
			}
			if !strings.Contains(ce.Msg, tc.detail) {
				t.Errorf("message = %q, want git's %q", ce.Msg, tc.detail)
			}
		})
	}
}
