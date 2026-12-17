package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"log"
	"net/http/cgi"
	"os"
	"path/filepath"
	"strings"
)

// CGI mode is for shared hosting without long-running processes (Plesk with CGI enabled).
// The binary sits at <docroot>/cgi-bin/nomad.cgi and Apache starts it for every request that
// is not a static file (see deploy/plesk). Paths are derived from the document root:
//
//	<docroot>/assets, upload, favicon.ico  static files, served by the web server
//	<docroot>/media                        admin uploads, served by the web server
//	<home>/nomad/<site>/site               pages (*.html), assets/i18n.js, assets/data.js (first-run seed)
//	<home>/nomad/<site>/data               content.json, history/, config.env, login-fails.json
//
// <home> is the parent of the document root and <site> its folder name, so the main domain
// (httpdocs) and a subdomain each get their own data. The pages and data.js must not be in the
// document root: nginx would serve those files directly and the admin edits would not show.
// SITE_DIR, DATA_DIR, MEDIA_DIR, SITE_URL, ADMIN_USER, ADMIN_PASSWORD and SESSION_SECRET from
// the environment still take precedence.
func serveCGI() {
	cfg, err := cgiConfig()
	if err != nil {
		log.Fatal(err)
	}
	app, err := NewApp(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err := cgi.Serve(app.Routes()); err != nil {
		log.Fatal(err)
	}
}

func cgiConfig() (Config, error) {
	root := os.Getenv("DOCUMENT_ROOT")
	if root == "" {
		exe, err := os.Executable()
		if err != nil {
			return Config{}, err
		}
		root = filepath.Dir(filepath.Dir(exe))
	}
	base := filepath.Join(filepath.Dir(root), "nomad", filepath.Base(root))
	cfg := Config{
		SiteDir:  env("SITE_DIR", filepath.Join(base, "site")),
		DataDir:  env("DATA_DIR", filepath.Join(base, "data")),
		MediaDir: env("MEDIA_DIR", filepath.Join(root, "media")),
		CGI:      true,
	}
	file, err := cgiSettings(cfg.DataDir)
	if err != nil {
		return Config{}, err
	}
	cfg.SiteURL = strings.TrimRight(env("SITE_URL", file["SITE_URL"]), "/")
	cfg.AdminUser = env("ADMIN_USER", file["ADMIN_USER"])
	if cfg.AdminUser == "" {
		cfg.AdminUser = "admin"
	}
	cfg.AdminPass = env("ADMIN_PASSWORD", file["ADMIN_PASSWORD"])
	secret := env("SESSION_SECRET", file["SESSION_SECRET"])
	if len(cfg.AdminPass) < 10 || secret == "" {
		return Config{}, errors.New(filepath.Join(cfg.DataDir, "config.env") + ": ADMIN_PASSWORD (10+ characters) and SESSION_SECRET are required")
	}
	sum := sha256.Sum256([]byte(secret))
	cfg.Secret = sum[:]
	return cfg, nil
}

// cgiSettings reads DATA_DIR/config.env (KEY=VALUE lines). On the first run it creates the
// file with a random admin password and session secret: the site owner reads the password
// there (the file is outside the document root, mode 0600), and every request process shares
// the same secret, so a login survives from one request to the next. SITE_URL is taken from
// the first request's host, without "www.".
func cgiSettings(dataDir string) (map[string]string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "config.env")
	unlock, err := lockFile(filepath.Join(dataDir, ".lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		site := ""
		if host := os.Getenv("HTTP_HOST"); host != "" {
			site = "https://" + strings.TrimPrefix(strings.ToLower(host), "www.")
		}
		raw = []byte("# Nomad Stunts admin settings, created on the first run. Edit and save to change them.\n" +
			"ADMIN_USER=admin\n" +
			"ADMIN_PASSWORD=" + randHex(10) + "\n" +
			"SESSION_SECRET=" + randHex(32) + "\n" +
			"SITE_URL=" + site + "\n")
		if err := writeFileAtomic(path, raw); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out, sc.Err()
}
