package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	rs := []Release{{Tag: "v0.19.0-rc.1", Prerelease: true}, {Tag: "v0.18.2"}, {Tag: "v0.18.1"}, {Tag: "v0.17.0"}}
	for _, tc := range []struct{ spec, want, err string }{
		{"", "v0.18.2", ""},
		{"0.18", "v0.18.2", ""},
		{"v0.17", "v0.17.0", ""},
		{"0.18.1", "v0.18.1", ""},
		{"0.19.0-rc.1", "v0.19.0-rc.1", ""},
		{"0.19", "", "no release 0.19"},
		{"0.16.0", "", "no release 0.16.0"},
		{"latest", "", "not a version"},
	} {
		got, err := Resolve(rs, tc.spec)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("Resolve(%q) = %q, %v; want an error with %q", tc.spec, got, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", tc.spec, got, err, tc.want)
		}
	}
}

func TestReleasesAreNewestFirstWithoutDrafts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("the API call has no token")
		}
		fmt.Fprint(w, `[{"tag_name":"v0.9.0"},{"tag_name":"v0.10.0"},{"tag_name":"v0.11.0","draft":true},{"tag_name":"nightly"}]`)
	}))
	defer srv.Close()
	c := &Client{API: srv.URL, Download: srv.URL, Token: "secret", HTTP: srv.Client()}
	rs, err := c.Releases(context.Background(), Runtime)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].Tag != "v0.10.0" || rs[1].Tag != "v0.9.0" {
		t.Fatalf("releases = %v, want v0.10.0 then v0.9.0", rs)
	}
}

func TestFetchKeepsOnlyTheFileItsSumNames(t *testing.T) {
	body := []byte("the runtime")
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("a download carries the token")
		}
		switch filepath.Base(r.URL.Path) {
		case Sums:
			fmt.Fprintf(w, "%s  cairo-linux-amd64\nnot a line\n", hex.EncodeToString(sum[:]))
		default:
			w.Write(body)
		}
	}))
	defer srv.Close()
	c := &Client{API: srv.URL, Download: srv.URL, Token: "secret", HTTP: srv.Client()}
	ctx := context.Background()
	sums, err := c.Sums(ctx, Runtime, "v0.18.0")
	if err != nil || len(sums) != 1 {
		t.Fatalf("Sums = %v, %v", sums, err)
	}
	dst := filepath.Join(t.TempDir(), "bin", "cairo")
	if err := c.Fetch(ctx, Runtime, "v0.18.0", "cairo-linux-amd64", strings.Repeat("0", 64), dst, 1<<20); err == nil {
		t.Fatal("a file whose SHA-256 is not the sum's was kept")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("the refused file is there: %v", err)
	}
	if err := c.Fetch(ctx, Runtime, "v0.18.0", "cairo-linux-amd64", sums["cairo-linux-amd64"], dst, 4); err == nil {
		t.Fatal("a file over the bound was kept")
	}
	if err := c.Fetch(ctx, Runtime, "v0.18.0", "cairo-linux-amd64", sums["cairo-linux-amd64"], dst, 1<<20); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != string(body) {
		t.Fatalf("fetched %q", got)
	}
}
