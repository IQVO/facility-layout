package architecture_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An error's text can quote database values, payloads and query strings, so no
// log call takes one raw: it goes through errdesc.Safe (or a helper built on it).
func TestLogsNeverTakeRawErrors(t *testing.T) {
	raw := regexp.MustCompile(`"(error|err|cause)",\s*(err|runErr|consumerErr|cause|sendErr)\b\s*[,)]|` +
		`(sanitize\w*|logReplacer\.Replace)\(\w*(err|Err|cause)\.Error\(\)\)|log\.(Fatal|Print)\w*\(err\)`)
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				if raw.MatchString(line) {
					t.Errorf("%s:%d logs a raw error: %s", path, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
