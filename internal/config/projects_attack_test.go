package config

import (
	"strings"
	"testing"
)

// [github] projects as the file may hold them: the bound (10, with the case and the zeros
// of the doubles), and what is not a list of strings.
func TestAttackGitHubProjectsFile(t *testing.T) {
	for _, tc := range []struct{ body, errPart string }{
		{"[github]\nprojects = []\n", ""},
		{"[github]\nprojects = [\"o/1\", \"O/01\"]\n", ""}, // the same project twice: the provider makes one of them
		{"[github]\nprojects = [\"o/1\\n\"]\n", "github.projects"},
		{"[github]\nprojects = [\"o/+1\"]\n", "github.projects"},
		{"[github]\nprojects = [\" o/1\"]\n", "github.projects"},
		{"[github]\nprojects = \"o/1\"\n", ""},
		{"[github]\nprojects = [1]\n", ""},
		{"[github]\nprojects = [\"o/1\", \"o/2\", \"o/3\", \"o/4\", \"o/5\", \"o/6\", \"o/7\", \"o/8\", \"o/9\", \"o/10\", \"o/11\"]\n", "github.projects"},
		{"[github]\nprojects = [\"o/１\"]\n", "github.projects"},
	} {
		body := tc.body
		_, err := loadWith(t, &body)
		switch {
		case tc.errPart == "" && err != nil && !strings.Contains(tc.body, "projects = \"o/1\"") && !strings.Contains(tc.body, "projects = [1]"):
			t.Errorf("%q: unexpected error %v", tc.body, err)
		case tc.errPart != "" && (err == nil || !strings.Contains(err.Error(), tc.errPart)):
			t.Errorf("%q: err = %v, want one mentioning %q", tc.body, err, tc.errPart)
		case strings.Contains(tc.body, "projects = \"o/1\"") || strings.Contains(tc.body, "projects = [1]"):
			if err == nil {
				t.Errorf("%q: a projects that is not a list of strings was accepted", tc.body)
			}
		}
	}
}
