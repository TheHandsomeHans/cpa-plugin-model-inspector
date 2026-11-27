package hostplugin

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"cpa-model-inspector/internal/reference"
)

// CatalogTTL is how long a downloaded catalog counts as fresh.
const CatalogTTL = 24 * time.Hour

// Only one job runs at a time. Download is cancellable; the bounded parser is
// synchronous and must finish before shutdown can join the worker. The token is
// a capability for polling/cancelling that job, not a provider credential.
// The parsed catalog is cached in memory for the plugin lifetime; a failed
// refresh keeps the last valid document and marks it stale.
type referenceState struct {
	mu            sync.Mutex
	closed        bool
	job           *referenceJob
	doc           *reference.Document
	fetchedAt     time.Time
	refreshFailed bool
	fetchDoc      func(context.Context) (*reference.Document, error) // test seam; never request-controlled
	now           func() time.Time                                   // test seam
}
type referenceJob struct {
	token  string
	cancel context.CancelFunc
	done   chan struct{}
	state  string
	result *referenceResult
}

func (s *referenceState) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// freshLocked returns the cached document if it is younger than CatalogTTL.
// Callers must hold s.mu.
func (s *referenceState) freshLocked() *reference.Document {
	if s.doc != nil && s.clock().Sub(s.fetchedAt) < CatalogTTL {
		return s.doc
	}
	return nil
}

type catalogInfo struct {
	State      string            `json:"state"` // missing, fresh or stale
	Refreshing bool              `json:"refreshing"`
	Source     *reference.Source `json:"source,omitempty"`
}

// catalog returns the cached document (possibly stale) and its state.
func (s *referenceState) catalog() (*reference.Document, catalogInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := catalogInfo{State: "missing", Refreshing: s.job != nil && s.job.state == "running"}
	if s.doc == nil {
		return nil, info
	}
	src := s.doc.Source()
	info.Source = &src
	info.State = "stale"
	if s.freshLocked() != nil && !s.refreshFailed {
		info.State = "fresh"
	}
	return s.doc, info
}

type referenceResult struct {
	Source           reference.Source                                `json:"source"`
	Caveat           string                                          `json:"caveat"`
	ProviderID       string                                          `json:"provider_id"`
	ModelID          string                                          `json:"model_id"`
	Name             reference.Optional[string]                      `json:"name"`
	ContextLimit     reference.Optional[int64]                       `json:"context_limit"`
	InputLimit       reference.Optional[int64]                       `json:"input_limit"`
	OutputLimit      reference.Optional[int64]                       `json:"output_limit"`
	Attachment       reference.Optional[bool]                        `json:"attachment"`
	Reasoning        reference.Optional[bool]                        `json:"reasoning"`
	ToolCall         reference.Optional[bool]                        `json:"tool_call"`
	StructuredOutput reference.Optional[bool]                        `json:"structured_output"`
	Temperature      reference.Optional[bool]                        `json:"temperature"`
	InputModalities  reference.Optional[[]string]                    `json:"input_modalities"`
	OutputModalities reference.Optional[[]string]                    `json:"output_modalities"`
	ReasoningOptions reference.Optional[[]reference.ReasoningOption] `json:"reasoning_options"`
}

// CancelReference closes admission and cancels network work independently of
// the host-callback mutex. It is safe before waiting on the ABI wrapper lock.
func (p *Plugin) CancelReference() {
	s := &p.references
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.job != nil && s.job.state == "running" {
		s.job.cancel()
	}
}

func (s *referenceState) wait() {
	s.mu.Lock()
	var done <-chan struct{}
	if s.job != nil {
		done = s.job.done
	}
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

type referenceCommand struct {
	Action     string `json:"action"`
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Token      string `json:"token"`
	Force      bool   `json:"force"`
}

func validReferenceID(s string) bool {
	if s == "" || len(s) > 256 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (p *Plugin) referenceRequest(req managementRequest) managementResponse {
	media, _, err := mime.ParseMediaType(req.Headers.Get("Content-Type"))
	if err != nil || media != "application/json" || len(req.Body) == 0 || len(req.Body) > 4096 {
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": "invalid request"})
	}
	var cmd referenceCommand
	dec := json.NewDecoder(strings.NewReader(string(req.Body)))
	dec.DisallowUnknownFields()
	if dec.Decode(&cmd) != nil || dec.Decode(new(any)) != io.EOF {
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": "invalid request"})
	}
	s := &p.references
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return jsonResponse(http.StatusServiceUnavailable, map[string]string{"error": "plugin stopping"})
	}
	switch cmd.Action {
	case "start":
		if cmd.Token != "" || cmd.Force || !validReferenceID(cmd.ProviderID) || !validReferenceID(cmd.ModelID) {
			return jsonResponse(http.StatusBadRequest, map[string]string{"error": "provider and model IDs required"})
		}
		return s.startJobLocked(&[2]string{cmd.ProviderID, cmd.ModelID}, false)
	case "refresh_catalog":
		if cmd.Token != "" || cmd.ProviderID != "" || cmd.ModelID != "" {
			return jsonResponse(http.StatusBadRequest, map[string]string{"error": "invalid request"})
		}
		if !cmd.Force && s.freshLocked() != nil && !s.refreshFailed {
			return jsonResponse(http.StatusOK, map[string]string{"state": "fresh"})
		}
		return s.startJobLocked(nil, true)
	case "status", "cancel":
		if cmd.ProviderID != "" || cmd.ModelID != "" || cmd.Force || cmd.Token == "" || s.job == nil || cmd.Token != s.job.token {
			return jsonResponse(http.StatusNotFound, map[string]string{"error": "reference job not found"})
		}
		if cmd.Action == "cancel" && s.job.state == "running" {
			s.job.cancel()
		}
		return jsonResponse(http.StatusOK, map[string]any{"state": s.job.state, "result": s.job.result})
	default:
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": "invalid action"})
	}
}

// startJobLocked starts the single worker. With lookup set it resolves that
// exact pair, using a fresh cached catalog when available; with refresh set it
// always downloads. Callers must hold s.mu and have checked s.closed.
func (s *referenceState) startJobLocked(lookup *[2]string, refresh bool) managementResponse {
	if s.job != nil {
		select {
		case <-s.job.done:
		default:
			return jsonResponse(http.StatusConflict, map[string]string{"error": "reference request already running"})
		}
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return jsonResponse(http.StatusServiceUnavailable, map[string]string{"error": "reference unavailable"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	job := &referenceJob{token: hex.EncodeToString(token[:]), cancel: cancel, done: make(chan struct{}), state: "running"}
	s.job = job
	fetch := s.fetchDoc
	if fetch == nil {
		fetch = fetchDocument
	}
	var doc *reference.Document
	if !refresh {
		doc = s.freshLocked()
	}
	go func() {
		defer close(job.done)
		defer cancel()
		var err error
		if doc == nil {
			doc, err = fetch(ctx)
		}
		var result referenceResult
		if err == nil && ctx.Err() == nil && lookup != nil {
			result, err = lookupReference(doc, lookup[0], lookup[1])
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if doc != nil && doc != s.doc && ctx.Err() == nil {
			s.doc, s.fetchedAt, s.refreshFailed = doc, s.clock(), false
		} else if doc == nil && s.doc != nil {
			s.refreshFailed = true
		}
		switch {
		case ctx.Err() != nil:
			job.state = "cancelled"
		case errors.Is(err, reference.ErrNotFound):
			job.state = "not_found"
		case err != nil:
			job.state = "error"
		default:
			job.state = "complete"
			if lookup != nil {
				job.result = &result
			}
		}
	}()
	return jsonResponse(http.StatusAccepted, map[string]string{"token": job.token, "state": job.state})
}

// fetchReference downloads the catalog and resolves one exact pair.
func fetchReference(ctx context.Context, providerID, modelID string) (referenceResult, error) {
	doc, err := fetchDocument(ctx)
	if err != nil {
		return referenceResult{}, err
	}
	return lookupReference(doc, providerID, modelID)
}

// No environmental proxy, cookies, host callbacks, browser headers, user IDs or
// credentials are used. Redirects cannot leave the fixed HTTPS origin or add
// URL credentials, queries or fragments. Errors and bodies are never logged.
func fetchDocument(ctx context.Context) (*reference.Document, error) {
	dialCtx, cancel := context.WithCancel(ctx)
	tlsDialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{ServerName: "models.dev", MinVersion: tls.VersionTLS12}}
	dialer := &referenceDialer{ctx: dialCtx, dial: tlsDialer.DialContext}
	transport := &http.Transport{
		Proxy:                 nil,
		DialTLSContext:        dialer.DialTLSContext,
		ResponseHeaderTimeout: 10 * time.Second,
		DisableKeepAlives:     true,
		DisableCompression:    true,
	}
	defer func() {
		cancel()
		transport.CloseIdleConnections()
		dialer.closeAndWait()
	}()
	return fetchDocumentWithClient(ctx, referenceClient(transport))
}

// net/http may detach a dial from its request context for connection reuse.
// Bind the entire TLS dial to the job instead, and join any dial already in
// progress before the worker exits. Late transport calls cannot start a dial.
type referenceDialer struct {
	ctx    context.Context
	dial   func(context.Context, string, string) (net.Conn, error)
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
}

func (d *referenceDialer) DialTLSContext(_ context.Context, network, address string) (net.Conn, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, errors.New("reference dialer stopped")
	}
	d.active.Add(1)
	d.mu.Unlock()
	defer d.active.Done()
	host, port, err := net.SplitHostPort(address)
	if err != nil || network != "tcp" || !strings.EqualFold(host, "models.dev") || port != "443" {
		return nil, errors.New("reference dial target rejected")
	}
	ctx, cancel := context.WithTimeout(d.ctx, 5*time.Second)
	defer cancel()
	conn, err := d.dial(ctx, network, address)
	if err == nil && ctx.Err() != nil {
		if conn != nil {
			_ = conn.Close()
		}
		return nil, ctx.Err()
	}
	return conn, err
}
func (d *referenceDialer) closeAndWait() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.active.Wait()
}

func referenceClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Hostname(), "models.dev") || (req.URL.Port() != "" && req.URL.Port() != "443") || req.URL.User != nil || req.URL.RawQuery != "" || req.URL.ForceQuery || req.URL.Fragment != "" {
			return errors.New("redirect rejected")
		}
		return nil
	}}
}

func fetchReferenceWithClient(ctx context.Context, providerID, modelID string, client *http.Client) (referenceResult, error) {
	doc, err := fetchDocumentWithClient(ctx, client)
	if err != nil {
		return referenceResult{}, err
	}
	return lookupReference(doc, providerID, modelID)
}

func fetchDocumentWithClient(ctx context.Context, client *http.Client) (*reference.Document, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reference.DefaultOrigin, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (resp.ContentLength > reference.DefaultMaxBytes) {
		return nil, errors.New("reference unavailable")
	}
	retrieved := time.Now().UTC()
	doc, err := reference.Parse(resp.Body, reference.ParseOptions{Origin: reference.DefaultOrigin, RetrievedAt: retrieved})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return doc, nil
}

// lookupReference resolves one exact provider-bound pair in a parsed catalog.
func lookupReference(doc *reference.Document, providerID, modelID string) (referenceResult, error) {
	model, err := doc.Model(providerID, modelID)
	if err != nil {
		return referenceResult{}, err
	}
	if !safeReferenceModel(model) {
		return referenceResult{}, errors.New("reference fields exceed display limits")
	}
	return referenceResult{Source: doc.Source(), Caveat: reference.ReferenceCaveat, ProviderID: model.ProviderID, ModelID: model.ID,
		Name:         model.Name,
		ContextLimit: model.ContextLimit, InputLimit: model.InputLimit, OutputLimit: model.OutputLimit,
		Attachment: model.Attachment, Reasoning: model.Reasoning, ToolCall: model.ToolCall,
		StructuredOutput: model.StructuredOutput, Temperature: model.Temperature,
		InputModalities: model.InputModalities, OutputModalities: model.OutputModalities, ReasoningOptions: model.ReasoningOptions}, nil
}

// Reject oversized display values instead of silently truncating evidence.
func safeReferenceModel(m reference.Model) bool {
	safeList := func(o reference.Optional[[]string]) bool {
		if !o.Present {
			return true
		}
		if len(o.Value) > 64 {
			return false
		}
		for _, value := range o.Value {
			if len(value) > 256 {
				return false
			}
		}
		return true
	}
	if !safeList(m.InputModalities) || !safeList(m.OutputModalities) || (m.Name.Present && len(m.Name.Value) > 256) {
		return false
	}
	if m.ReasoningOptions.Present {
		if len(m.ReasoningOptions.Value) > 32 {
			return false
		}
		for _, option := range m.ReasoningOptions.Value {
			if len(option.Kind) > 256 || !safeList(option.Values) {
				return false
			}
		}
	}
	return true
}
