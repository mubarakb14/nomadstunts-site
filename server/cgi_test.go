package main

import (
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In CGI mode each request is a new process; these tests use two instances on one data dir.

func TestStoreKeepsSavesFromOtherProcesses(t *testing.T) {
	dir := t.TempDir()
	a, err := OpenStore(dir, "../assets/data.js")
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenStore(dir, "../assets/data.js") // loaded before a saves
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Update(func(c *Content) error { c.Contacts.Email = "a@example.com"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := b.Update(func(c *Content) error { c.Contacts.Phones = []string{"+7 700 000 00 00"}; return nil }); err != nil {
		t.Fatal(err)
	}
	c, err := OpenStore(dir, "../assets/data.js")
	if err != nil {
		t.Fatal(err)
	}
	got := c.Get().Contacts
	if got.Email != "a@example.com" || len(got.Phones) != 1 {
		t.Fatalf("a save was lost: %+v", got)
	}
}

func TestLoginFailuresSharedAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login-fails.json")
	first, second := NewAuth("admin", testPass, []byte("s"), false), NewAuth("admin", testPass, []byte("s"), false)
	first.failsPath, second.failsPath = path, path
	r := httptest.NewRequest("POST", "/admin/login", nil)
	for range loginMaxFails {
		if !second.allowLogin(r) {
			t.Fatal("blocked too early")
		}
		first.recordFail(r)
	}
	if second.allowLogin(r) {
		t.Fatal("failures recorded by one process are not seen by the next")
	}
	other := httptest.NewRequest("POST", "/admin/login", nil)
	other.RemoteAddr = "203.0.113.9:1234"
	if !second.allowLogin(other) {
		t.Fatal("another IP is blocked too")
	}
}

// On shared hosting nginx serves MEDIA_DIR directly, as another user.
func TestUploadsAreReadableByWebServer(t *testing.T) {
	m, err := NewMedia(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	url, err := m.write(".jpg", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(m.dir, filepath.Base(url)))
	if err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("upload mode %v, err %v", st.Mode(), err)
	}
}

func TestCGIConfigCreatesSettingsOnce(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "new.example.com")
	t.Setenv("DOCUMENT_ROOT", root)
	t.Setenv("HTTP_HOST", "www.New.example.com")
	cfg, err := cgiConfig()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(home, "nomad", "new.example.com")
	if cfg.SiteDir != filepath.Join(base, "site") || cfg.DataDir != filepath.Join(base, "data") || cfg.MediaDir != filepath.Join(root, "media") || !cfg.CGI {
		t.Fatalf("paths: %+v", cfg)
	}
	if cfg.AdminUser != "admin" || len(cfg.AdminPass) < 10 || cfg.SiteURL != "https://new.example.com" {
		t.Fatalf("settings: user=%q pass=%d url=%q", cfg.AdminUser, len(cfg.AdminPass), cfg.SiteURL)
	}
	st, err := os.Stat(filepath.Join(cfg.DataDir, "config.env"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config.env: %v %v", st.Mode(), err)
	}
	again, err := cgiConfig()
	if err != nil {
		t.Fatal(err)
	}
	if again.AdminPass != cfg.AdminPass || string(again.Secret) != string(cfg.Secret) {
		t.Fatal("password or session secret changed between requests")
	}
}

func TestOldSiteURLsRedirect(t *testing.T) {
	_, srv := newTestApp(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for from, to := range map[string]string{
		"/en/":                       "/?lang=en",
		"/ru":                        "/?lang=ru",
		"/en/films/?year=2010":       "/projects?lang=en",
		"/ru/films/baikonur":         "/projects?lang=ru",
		"/en/gallery/":               "/gallery?lang=en",
		"/ru/team/kaskadery/":        "/team?lang=ru",
		"/en/team/stunt-performers/": "/team?lang=en",
		"/en/page/about-us":          "/about?lang=en",
		"/ru/page/o-nas":             "/about?lang=ru",
		"/en/page/contacts":          "/contacts?lang=en",
		"/ru/page/kontakty":          "/contacts?lang=ru",
		"/kz/":                       "/?lang=kk",
	} {
		res, err := client.Get(srv.URL + from)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != to {
			t.Errorf("%s: %d %q, want 301 %q", from, res.StatusCode, res.Header.Get("Location"), to)
		}
	}
	if code, _ := get(t, srv.URL+"/english"); code != http.StatusNotFound {
		t.Errorf("/english: %d, want 404", code)
	}
}

// app.js swaps the first <header> on the page for the real site header; the crawler copy must not have one.
func TestPagesHaveOneHeader(t *testing.T) {
	_, srv := newTestApp(t)
	for _, p := range []string{"/", "/about", "/team", "/projects", "/gallery", "/contacts"} {
		_, body := get(t, srv.URL+p)
		if n := strings.Count(body, "<header"); n != 1 {
			t.Errorf("%s: %d <header> elements, want 1", p, n)
		}
		if i, j := strings.Index(body, `class="ssr"`), strings.Index(body, "<header"); i >= 0 && j > i && j < i+strings.Index(body[i:], "</main>") {
			t.Errorf("%s: <header> is inside the crawler copy", p)
		}
	}
}

// Grid cards are cropped with object-fit: cover, so the small copy must cover the whole box,
// also for landscape photos (a width-only resize left them blurry in a 3:4 card).
func TestCardCopiesCoverTheBox(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{
		{1280, 853, 961, 640}, // landscape team photo: height decides
		{1000, 1250, 512, 640},
		{2000, 3000, 480, 720}, // tall: width decides
		{300, 400, 300, 400},   // small photos are never enlarged
	} {
		got := fill(image.NewRGBA(image.Rect(0, 0, c.w, c.h)), cardPersonW, cardPersonH).Bounds()
		if got.Dx() != c.wantW || got.Dy() != c.wantH {
			t.Errorf("fill %dx%d = %dx%d, want %dx%d", c.w, c.h, got.Dx(), got.Dy(), c.wantW, c.wantH)
		}
	}
}
