package claude

import (
	"net/http"
	"net/http/httptest"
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
