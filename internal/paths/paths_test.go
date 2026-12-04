package paths

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScan(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"src/app.go", "deep/down/only.py", "a/same.txt", "b/same.txt", "docs/my file.txt", "README.md"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		line, cwd string
		want      []string // as written -> path
	}{
		{"see src/app.go:12 and README.md.", "", []string{"src/app.go:12", "src/app.go", "README.md", "README.md"}},
		{"(src/app.go)", "src", []string{"src/app.go", "src/app.go"}},
		{"only.py is found, same.txt is not", "", []string{"only.py", "deep/down/only.py"}},
		{"docs/my file.txt is one", "", []string{"docs/my file.txt", "docs/my file.txt"}},
		{"https://x.io/src/app.go nor and/or src", "", nil},
		{"żółć src/app.go#L3-L9 ok", "", []string{"src/app.go#L3-L9", "src/app.go"}},
	} {
		var got []string
		for _, l := range Scan(c.line, filepath.Join(dir, c.cwd)) {
			rel, _ := filepath.Rel(dir, l.Path)
			got = append(got, c.line[l.Start:l.End], rel)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.line, got, c.want)
		}
	}
	if Line("a.go:12:5") != 12 || Line("a.go#L7-L9") != 7 || Line("a.go") != 0 {
		t.Error("line numbers")
	}
}
