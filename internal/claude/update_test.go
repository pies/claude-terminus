package claude

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLatestVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			w.Write([]byte("2.1.355\n"))
		case "/stable":
			w.Write([]byte("<html>oops</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := releasesURL
	releasesURL = srv.URL + "/"
	defer func() { releasesURL = old }()
	if v, err := LatestVersion("latest"); v != "2.1.355" || err != nil {
		t.Error(v, err)
	}
	if v, err := LatestVersion("stable"); v != "" || err == nil {
		t.Error("not a version:", v)
	}
	if _, err := LatestVersion("gone"); err == nil {
		t.Error("404 taken")
	}
}

func TestProgramNow(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "claude")
	for _, v := range []string{"1", "2"} {
		os.WriteFile(filepath.Join(dir, v), []byte("same"), 0o755)
	}
	os.Symlink("1", link)
	one := ProgramNow(link)
	if one == "" || ProgramNow(link) != one {
		t.Error(one)
	}
	os.Remove(link)
	if ProgramNow(link) != "" || ProgramNow("") != "" {
		t.Error("there is none")
	}
	os.Symlink("2", link)
	if two := ProgramNow(link); two == "" || two == one {
		t.Error("the update isn't seen", two)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.10.0", "1.9.2", true}, {"1.9.2", "1.10.0", false}, {"1.1.1", "1.1.1", false}, {"1.2", "1.1.9", true}, {"", "1.0.0", false}} {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%s, %s) != %v", c.a, c.b, c.want)
		}
	}
}
