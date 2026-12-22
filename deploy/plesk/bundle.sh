#!/bin/sh
# Builds the upload for Plesk shared hosting (Go program as CGI). See server/README.md.
#   deploy/plesk/bundle.sh [out-dir]      STAGING=1 adds a noindex header
# out/docroot -> contents of the document root (httpdocs, or the subdomain folder)
# out/site    -> <home>/nomad/<document root folder name>/site
set -eu
cd "$(dirname "$0")/../.."
out=$(mkdir -p "${1:-deploy/plesk/out}" && cd "${1:-deploy/plesk/out}" && pwd)
rm -rf "$out/docroot" "$out/site"
mkdir -p "$out/docroot/cgi-bin" "$out/site/assets"
(cd server && CGO_ENABLED=0 GOOS="${GOOS:-linux}" GOARCH="${GOARCH:-amd64}" \
	go build -trimpath -ldflags="-s -w" -o "$out/docroot/cgi-bin/nomad" .)
install -m 755 deploy/plesk/nomad.cgi "$out/docroot/cgi-bin/nomad.cgi"
cp -R assets upload favicon.ico "$out/docroot/"
rm "$out/docroot/assets/data.js" # served by the program; a file here would hide admin edits
cp deploy/plesk/htaccess "$out/docroot/.htaccess"
if [ "${STAGING:-}" = 1 ]; then
	printf '\n# staging copy: keep it out of search engines\nHeader always set X-Robots-Tag "noindex, nofollow"\n' >>"$out/docroot/.htaccess"
fi
cp index.html about.html team.html projects.html gallery.html contacts.html "$out/site/"
cp assets/i18n.js assets/data.js "$out/site/assets/"
# nginx on Plesk caches .css/.js for years: give each a ?v=<content hash> so changes reach visitors
for f in assets/fonts/fonts.css assets/style.css assets/i18n.js assets/app.js; do
	v=$(shasum "$f" | cut -c1-10)
	perl -pi -e "s#\"\Q$f\E(\?v=[^\"]*)?\"#\"$f?v=$v\"#g" "$out"/site/*.html
done
echo "$out"
