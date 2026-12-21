package extpin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/archivetest"
)

const (
	commit63  = "6363636363636363636363636363636363636363"
	commitRC  = "4040404040404040404040404040404040404040"
	commitMDB = "2626262626262626262626262626262626262626"
)

// sources is Packagist, PECL and GitHub for the tests: a body by path.
type sources struct {
	mu    sync.Mutex
	paths map[string][]byte
	asked []string
}

func (s *sources) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.URL.Path)
	body, ok := s.paths[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(body)
}

func (s *sources) set(path string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths[path] = body
}

// serve stands in for every host the resolver reads.
func serve(t *testing.T) *sources {
	s := &sources{paths: map[string][]byte{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	for _, env := range []string{"CAIRO_PACKAGIST_URL", "CAIRO_PECL_URL", "CAIRO_GITHUB_API", "CAIRO_GITHUB_URL"} {
		t.Setenv(env, srv.URL)
	}
	return s
}

func resolver(t *testing.T, php string) *Resolver {
	r, err := New(php, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// redisSource is phpredis as GitHub's archive of a commit has it.
func redisSource(top string) map[string]string {
	return map[string]string{
		top + "/composer.json": `{"name":"phpredis/phpredis","type":"php-ext","php-ext":{"extension-name":"redis",` +
			`"configure-options":[{"name":"enable-redis-zstd"},{"name":"with-liblzf","needs-value":true}]}}`,
		top + "/config.m4": "PHP_ARG_ENABLE([redis-zstd], [zstd], [--enable-redis-zstd])\nPHP_ARG_WITH([liblzf], [lzf])\nPHP_NEW_EXTENSION(redis, redis.c, $ext_shared)\n",
		top + "/redis.c":   "/* redis */\n",
	}
}

// packagist serves a package's versions, minified as Packagist does.
func (s *sources) packagist(t *testing.T, pkg string, versions ...map[string]any) {
	min := []map[string]any{}
	prev := map[string]any{}
	for _, v := range versions {
		entry := map[string]any{}
		for k, val := range v {
			if p, ok := prev[k]; !ok || !jsonEqual(p, val) {
				entry[k] = val
			}
		}
		for k := range prev {
			if _, ok := v[k]; !ok {
				entry[k] = "__unset"
			}
		}
		min = append(min, entry)
		prev = v
	}
	body, err := json.Marshal(map[string]any{"packages": map[string]any{pkg: min}, "minified": "composer/2.0"})
	if err != nil {
		t.Fatal(err)
	}
	s.set("/p2/"+pkg+".json", body)
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func redisVersion(version, commit string) map[string]any {
	return map[string]any{
		"name": "phpredis/phpredis", "version": version, "type": "php-ext", "require": map[string]string{"php": ">= 7.4"},
		"php-ext": map[string]any{"extension-name": "redis", "configure-options": []map[string]any{{"name": "enable-redis-zstd"}, {"name": "with-liblzf", "needs-value": true}}},
		"dist":    map[string]string{"type": "zip", "url": "https://api.github.com/repos/phpredis/phpredis/zipball/" + commit, "reference": commit},
		"source":  map[string]string{"type": "git", "url": "https://github.com/phpredis/phpredis.git", "reference": commit},
	}
}

// A PIE package is pinned to the newest stable version for the app's PHP,
// by its commit and the hash of its files; a pre-release only where the
// version names one, and an option only where the extension declares it.
func TestPIE(t *testing.T) {
	s := serve(t)
	old := redisVersion("5.0.0", commit63)
	old["require"] = map[string]string{"php": "<8.0"}
	s.packagist(t, "phpredis/phpredis", redisVersion("6.4.0RC3", commitRC), redisVersion("6.3.0", commit63), old)
	s.set("/repos/phpredis/phpredis/zipball/"+commit63, archivetest.Zip(redisSource("phpredis-phpredis-6363")))
	s.set("/repos/phpredis/phpredis/zipball/"+commitRC, archivetest.Zip(redisSource("phpredis-phpredis-4040")))
	r := resolver(t, "8.4")
	ctx := context.Background()

	e, err := r.PIE(ctx, "phpredis/phpredis", "", nil)
	if err != nil || e.Name != "redis" || e.Version != "6.3.0" || e.Commit != commit63 ||
		e.URL != "https://api.github.com/repos/phpredis/phpredis/zipball/"+commit63 || !strings.HasPrefix(e.Files, "h1:") {
		t.Fatalf("%+v, %v", e, err)
	}
	// The files decide the hash, not the archive: another top folder, the same files.
	again, err := r.PIE(ctx, "phpredis/phpredis", "6.4.0RC3", []string{"--enable-redis-zstd", "--with-liblzf=/usr"})
	if err != nil || again.Version != "6.4.0RC3" || again.Files != e.Files || len(again.Options) != 2 {
		t.Fatalf("%+v, %v", again, err)
	}
	for _, c := range []struct{ constraint, option, want string }{
		{"^6.4", "", "a pre-release is taken where the version names one: --version 6.4.0RC3"},
		{"^7", "", "has no version"},
		{"", "--enable-redis-msgpack", "not one that the extension's configure declares"},
		{"", "--with-liblzf", "needs a value"},
		{"", "--enable-redis-zstd=yes", "takes no value"},
	} {
		var opts []string
		if c.option != "" {
			opts = []string{c.option}
		}
		if _, err := r.PIE(ctx, "phpredis/phpredis", c.constraint, opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q %q: %v, want %q", c.constraint, c.option, err, c.want)
		}
	}
	// 6.3.0 needs PHP 7.4 or newer: PHP 7.3 gets the newest version for it.
	if e, err := resolver(t, "7.3").PIE(ctx, "phpredis/phpredis", "", nil); err != nil || e.Version != "5.0.0" {
		t.Errorf("PHP 7.3: %+v, %v", e, err)
	}
}

// What cannot be built into the static binary is refused from Packagist's
// metadata, before anything is fetched.
func TestPIERefusals(t *testing.T) {
	s := serve(t)
	for name, change := range map[string]func(v map[string]any){
		"Zend extension": func(v map[string]any) { v["type"] = "php-ext-zend" },
		"thread-safe":    func(v map[string]any) { v["php-ext"] = map[string]any{"support-zts": false} },
		"not for Linux":  func(v map[string]any) { v["php-ext"] = map[string]any{"os-families": []string{"windows"}} },
		"ships no source to build": func(v map[string]any) {
			v["php-ext"] = map[string]any{"download-url-method": "pre-packaged-binary"}
		},
		"needs PHP": func(v map[string]any) { v["require"] = map[string]string{"php": ">=8.5"} },
	} {
		v := redisVersion("6.3.0", commit63)
		change(v)
		s.packagist(t, "phpredis/phpredis", v)
		s.asked = nil
		_, err := resolver(t, "8.4").PIE(context.Background(), "phpredis/phpredis", "", nil)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		for _, path := range s.asked {
			if strings.Contains(path, "zipball") {
				t.Errorf("%s: the source was fetched", name)
			}
		}
	}
	if _, err := resolver(t, "8.4").PIE(context.Background(), "nobody/nothing", "", nil); err == nil || !strings.Contains(err.Error(), "Packagist has no package") {
		t.Errorf("a package Packagist lacks: %v", err)
	}
}

// A package whose php-ext says pre-packaged-source is pinned to the
// archive of its release that PIE would take, by the commit of its tag.
func TestPIEPrePackagedSource(t *testing.T) {
	s := serve(t)
	s.packagist(t, "mongodb/mongodb-extension", map[string]any{
		"name": "mongodb/mongodb-extension", "version": "2.6.0", "type": "php-ext",
		"php-ext": map[string]any{"extension-name": "mongodb", "download-url-method": "pre-packaged-source"},
		"dist":    map[string]string{"url": "https://api.github.com/repos/mongodb/mongo-php-driver/zipball/" + commitMDB, "reference": commitMDB},
		"source":  map[string]string{"url": "https://github.com/mongodb/mongo-php-driver.git", "reference": commitMDB},
	})
	asset := "https://github.com/mongodb/mongo-php-driver/releases/download/2.6.0/php_mongodb-2.6.0-src.tgz"
	release, _ := json.Marshal(map[string]any{"assets": []map[string]string{
		{"name": "php_mongodb-2.6.0-windows.zip", "browser_download_url": "https://github.com/x/y/releases/download/2.6.0/other.zip"},
		{"name": "php_mongodb-2.6.0-src.tgz", "browser_download_url": asset},
	}})
	s.set("/repos/mongodb/mongo-php-driver/releases/tags/2.6.0", release)
	s.set("/mongodb/mongo-php-driver/releases/download/2.6.0/php_mongodb-2.6.0-src.tgz", archivetest.TarGz(map[string]string{
		"mongodb-2.6.0/config.m4":    "PHP_ARG_ENABLE([mongodb], [mongodb])\nPHP_NEW_EXTENSION(mongodb, php_phongo.c)\n",
		"mongodb-2.6.0/php_phongo.c": "",
	}))
	e, err := resolver(t, "8.4").PIE(context.Background(), "mongodb/mongodb-extension", "", nil)
	if err != nil || e.Name != "mongodb" || e.URL != asset || e.Commit != commitMDB {
		t.Fatalf("%+v, %v", e, err)
	}
}

func peclArchive(name, version, xml string) []byte {
	return archivetest.TarGz(map[string]string{
		"package.xml":                       xml,
		name + "-" + version + "/config.m4": "PHP_ARG_ENABLE(" + name + ")\nPHP_NEW_EXTENSION(" + name + ", x.c)\n",
	})
}

// A PECL package by its name is its newest stable release, pinned by the
// SHA-256 of its archive, with the module its package.xml provides.
func TestPECL(t *testing.T) {
	s := serve(t)
	archive := peclArchive("APCu", "5.1.28", "<package><providesextension>apcu</providesextension></package>")
	s.set("/rest/r/apcu/stable.txt", []byte("5.1.28\n"))
	s.set("/get/APCu-5.1.28.tgz", archive)
	s.set("/get/xdebug-3.5.0.tgz", peclArchive("xdebug", "3.5.0", "<package><providesextension>xdebug</providesextension><zendextsrcrelease/></package>"))
	s.set("/rest/r/broken/stable.txt", []byte("latest; rm -rf /"))
	r := resolver(t, "8.4")
	e, err := r.PECL(context.Background(), "APCu")
	if err != nil || e.Name != "apcu" || e.PECL != "APCu-5.1.28" || e.SHA256 != sum(archive) {
		t.Fatalf("%+v, %v", e, err)
	}
	for spec, want := range map[string]string{
		"xdebug-3.5.0": "Zend extension",
		"broken":       "which is no version",
		"missing":      "PECL has no package missing",
		"apcu-5.1.27":  "404",
		"apcu;id":      "is not a PECL package",
	} {
		if _, err := r.PECL(context.Background(), spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", spec, err, want)
		}
	}
}

// A folder of the app's is pinned by its path, with the module its
// config.m4 makes; it is read inside the app alone.
func TestFolder(t *testing.T) {
	app := t.TempDir()
	write := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(app, name)), 0o755)
		if err := os.WriteFile(filepath.Join(app, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ext/hello/config.m4", "PHP_ARG_ENABLE([hello], [hello])\nPHP_NEW_EXTENSION([hello], hello.c, $ext_shared)\n")
	write("ext/empty/config.m4", "dnl nothing\n")
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "config.m4"), []byte("PHP_NEW_EXTENSION(evil, e.c)\n"), 0o644)
	os.Symlink(outside, filepath.Join(app, "ext", "link"))
	r, err := New("8.4", app)
	if err != nil {
		t.Fatal(err)
	}
	e, err := r.Folder("ext/hello", []string{"--enable-hello"})
	if err != nil || e.Name != "hello" || e.Path != "ext/hello" {
		t.Fatalf("%+v, %v", e, err)
	}
	for path, want := range map[string]string{
		"ext/link":  "escapes",
		"ext/empty": "makes no extension",
		"../x":      "not a folder inside the app",
		"ext/none":  "no such file",
	} {
		if _, err := r.Folder(path, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
	if _, err := r.Folder("ext/hello", []string{"--with-openssl"}); err == nil {
		t.Error("an option the folder does not declare was taken")
	}
}

// Advisories are Packagist's for the pinned versions of PIE packages.
func TestAdvisories(t *testing.T) {
	s := serve(t)
	s.set("/api/security-advisories/", []byte(`{"advisories":{"phpredis/phpredis":[`+
		`{"advisoryId":"PKSA-1","title":"bad","affectedVersions":"<6.3.1","link":"https://example.com/1"},`+
		`{"advisoryId":"PKSA-2","title":"old","affectedVersions":"<5.0","link":"https://example.com/2"}]}}`))
	s.packagist(t, "phpredis/phpredis", redisVersion("6.3.1", "c631"), redisVersion("6.3.0", "c630"))
	pins := []phpext.Extension{{Name: "redis", PIE: "phpredis/phpredis", Version: "6.3.0", Commit: "c630"}, {Name: "soap"}}
	got, notes, err := Advisories(context.Background(), pins)
	if err != nil || len(notes) != 0 || len(got) != 1 || got[0].ID != "PKSA-1" {
		t.Fatalf("%+v, %q, %v", got, notes, err)
	}

	// A pin whose version names another commit's tag is advised by its commit's.
	pins[0].Commit = "c631"
	got, notes, err = Advisories(context.Background(), pins)
	if err != nil || len(got) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "cairo.lock names version 6.3.0, but the pinned commit c631 is 6.3.1 on Packagist") {
		t.Fatalf("another commit's version: %+v, %q, %v", got, notes, err)
	}

	// A commit that is no tagged version: every advisory may apply.
	pins[0].Commit = "beef"
	got, notes, err = Advisories(context.Background(), pins)
	if err != nil || len(got) != 2 || !got[0].Unread || !got[1].Unread || len(notes) != 1 || !strings.Contains(notes[0], "which is no tagged version on Packagist") {
		t.Fatalf("an untagged commit: %+v, %q, %v", got, notes, err)
	}
}

// Composer's minified metadata carries each key on from the version before
// it, and "__unset" takes one away.
func TestExpand(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	got := expand([]map[string]json.RawMessage{
		{"version": raw(`"2"`), "type": raw(`"php-ext"`), "require": raw(`{"php":">=8"}`)},
		{"version": raw(`"1"`), "require": raw(`"__unset"`)},
	})
	if len(got) != 2 || string(got[1]["type"]) != `"php-ext"` || got[1]["require"] != nil || string(got[0]["require"]) != `{"php":">=8"}` {
		t.Fatalf("%v", got)
	}
}
