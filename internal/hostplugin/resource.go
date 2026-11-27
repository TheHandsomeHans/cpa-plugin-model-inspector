package hostplugin

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"net/http"
	"strings"
)

// The public resource is assembled exclusively from static, embedded files.
//
//go:embed resource.html resource.css resource.js
var resourceFiles embed.FS

func resourceContent() (string, string) {
	read := func(name string) string {
		b, err := resourceFiles.ReadFile(name)
		if err != nil {
			panic(err) // Missing embedded assets are a build-time programming error.
		}
		return string(b)
	}
	html, css, script := read("resource.html"), read("resource.css"), read("resource.js")
	// HTML parsers normalize line endings before checking inline CSP hashes.
	normalize := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	css, script = normalize(css), normalize(script)
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	html = strings.Replace(html, "/* EMBEDDED_STYLE */", css, 1)
	html = strings.Replace(html, "/* EMBEDDED_SCRIPT */", script, 1)
	csp := "default-src 'none'; script-src " + hash(script) + "; style-src " + hash(css) + "; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	return html, csp
}

func resourceResponse() managementResponse {
	html, csp := resourceContent()
	r := response(http.StatusOK, "text/html; charset=utf-8", []byte(html))
	r.Headers.Set("Content-Security-Policy", csp)
	r.Headers.Set("Referrer-Policy", "no-referrer")
	return r
}
