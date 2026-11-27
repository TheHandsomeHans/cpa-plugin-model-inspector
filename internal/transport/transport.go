// Package transport retrieves explicitly configured provider catalogues without
// redirecting credentials to another origin.
package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponse = 8 << 20

// Config must be constructed from trusted provider configuration, never a request
// or a provider response. Endpoint is the exact documented catalogue URL.
type Config struct {
	Endpoint string
	ProxyURL string
	Headers  http.Header
	Timeout  time.Duration
}

type StatusError struct{ Status int }

func (e *StatusError) Error() string { return fmt.Sprintf("provider returned HTTP %d", e.Status) }

func validURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("invalid configured URL")
	}
	return u, nil
}

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

// FetchJSON is read-only and does not expose credentials, URLs, or response bodies
// in returned errors. The caller owns credential lifecycle and endpoint validation.
func FetchJSON(ctx context.Context, cfg Config) (json.RawMessage, error) {
	endpoint, err := validURL(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	// Do not inherit ambient proxy variables; only configured proxies are trusted.
	tr.Proxy = nil
	if cfg.ProxyURL != "" {
		proxy, err := url.Parse(cfg.ProxyURL)
		if err != nil || proxy == nil || proxy.Hostname() == "" || proxy.Fragment != "" || proxy.RawQuery != "" || (proxy.Scheme != "http" && proxy.Scheme != "https" && proxy.Scheme != "socks5" && proxy.Scheme != "socks5h") {
			return nil, errors.New("invalid configured proxy")
		}
		tr.Proxy = http.ProxyURL(proxy)
	}
	timeout := cfg.Timeout
	if timeout <= 0 || timeout > time.Minute {
		timeout = 15 * time.Second
	}
	client := &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.User != nil || origin(req.URL) != origin(endpoint) {
			return errors.New("redirect rejected")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("invalid configured request")
	}
	req.Header = cfg.Headers.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "CPA-Model-Inspector/1.0")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("provider request failed or redirect rejected")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{Status: resp.StatusCode}
	}
	kind, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !(kind == "application/json" || strings.HasSuffix(kind, "+json")) {
		return nil, errors.New("provider response is not JSON")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, errors.New("provider response read failed")
	}
	if len(body) > maxResponse {
		return nil, errors.New("provider response too large")
	}
	if !json.Valid(body) {
		return nil, errors.New("invalid provider JSON")
	}
	return json.RawMessage(body), nil
}
