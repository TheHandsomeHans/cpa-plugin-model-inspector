package reference

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"
)

var (
	// ErrTooLarge is returned when the document exceeds MaxBytes.
	ErrTooLarge = errors.New("reference: document exceeds size limit")
	// ErrInvalidJSON is returned for syntactically broken JSON or trailing data.
	// Duplicate object keys are reported as ErrAmbiguousDocument instead.
	ErrInvalidJSON = errors.New("reference: invalid JSON")
	// ErrInvalidDocument is returned for well-formed JSON whose models.dev
	// shape is violated or contradicts itself.
	ErrInvalidDocument = errors.New("reference: invalid models.dev document")
	// ErrInvalidSource is returned for an unsafe or inconsistent source record.
	ErrInvalidSource = errors.New("reference: invalid source")
	// ErrProviderRequired is returned when a lookup omits the provider ID.
	// Provider binding is mandatory because model IDs repeat across providers.
	ErrProviderRequired = errors.New("reference: provider ID required")
	// ErrNotFound is returned when the exact provider/model pair is absent.
	ErrNotFound = errors.New("reference: exact provider-bound model not found")
)

// DefaultMaxBytes bounds the accepted document size. The public document was
// about 6.8 MiB when the schema was checked; the default leaves headroom.
const DefaultMaxBytes = 32 << 20

// ParseOptions configures Parse. Zero values are safe: Origin defaults to
// DefaultOrigin, MaxBytes to DefaultMaxBytes, Now to time.Now.
type ParseOptions struct {
	Origin      string
	RetrievedAt time.Time
	MaxBytes    int64
	Now         time.Time
}

// Document is an immutable parsed snapshot. It contains no credentials; only
// the fields modeled in Model/ProviderInfo are retained.
type Document struct {
	source    Source
	providers map[string]ProviderInfo
	models    map[string]map[string]Model
	ordered   []string // provider IDs, sorted
}

// Source returns the provenance record of the parsed document.
func (d *Document) Source() Source { return d.source }

// Providers returns provider metadata sorted by exact provider ID.
func (d *Document) Providers() []ProviderInfo {
	if d == nil {
		return nil
	}
	out := make([]ProviderInfo, 0, len(d.ordered))
	for _, id := range d.ordered {
		out = append(out, d.providers[id])
	}
	return out
}

// Provider returns the metadata for an exact provider ID.
func (d *Document) Provider(providerID string) (ProviderInfo, bool) {
	if d == nil {
		return ProviderInfo{}, false
	}
	p, ok := d.providers[providerID]
	return p, ok
}

// Model returns the model for the exact provider ID and exact model ID.
// providerID is mandatory: an empty value yields ErrProviderRequired so that a
// model ID shared by many providers can never be resolved implicitly.
func (d *Document) Model(providerID, modelID string) (Model, error) {
	if providerID == "" {
		return Model{}, ErrProviderRequired
	}
	if d == nil {
		return Model{}, ErrNotFound
	}
	if _, ok := d.providers[providerID]; !ok {
		return Model{}, fmt.Errorf("%w: provider %q", ErrNotFound, providerID)
	}
	m, ok := d.models[providerID][modelID]
	if !ok {
		return Model{}, fmt.Errorf("%w: %q/%q", ErrNotFound, providerID, modelID)
	}
	return m.clone(), nil
}

// Occurrences lists the providers that contain this exact model ID. It is
// intended to display ambiguity for manual selection; it never picks a winner.
// FoldedOccurrences returns, per provider, the catalog model IDs equal to
// modelID under Unicode case folding (exact-case IDs included).
func (d *Document) FoldedOccurrences(modelID string) map[string][]string {
	out := map[string][]string{}
	if d == nil || modelID == "" {
		return out
	}
	for _, id := range d.ordered {
		for mid := range d.models[id] {
			if strings.EqualFold(mid, modelID) {
				out[id] = append(out[id], mid)
			}
		}
		sort.Strings(out[id])
	}
	return out
}

func (d *Document) Occurrences(modelID string) []ProviderInfo {
	if d == nil || modelID == "" {
		return nil
	}
	var out []ProviderInfo
	for _, id := range d.ordered {
		if _, ok := d.models[id][modelID]; ok {
			out = append(out, d.providers[id])
		}
	}
	return out
}

// Parse reads an api.json document. It never performs network access.
func Parse(r io.Reader, opts ParseOptions) (*Document, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrInvalidDocument)
	}
	max := opts.MaxBytes
	if max <= 0 {
		max = DefaultMaxBytes
	}
	// Read one extra byte so an oversized document is detectable without
	// buffering more than max+1 bytes.
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidDocument, err)
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%w: > %d bytes", ErrTooLarge, max)
	}
	return parseBytes(data, opts)
}

func parseBytes(data []byte, opts ParseOptions) (*Document, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	origin := opts.Origin
	if origin == "" {
		origin = DefaultOrigin
	}
	if err := validateOrigin(origin); err != nil {
		return nil, err
	}
	if !opts.RetrievedAt.IsZero() && opts.RetrievedAt.After(now) {
		return nil, fmt.Errorf("%w: retrieval time in the future", ErrInvalidSource)
	}

	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("%w: empty input", ErrInvalidJSON)
	}
	if err := checkDuplicateKeys(data); err != nil {
		return nil, err
	}

	var raw map[string]json.RawMessage
	if err := decodeStrictObject(data, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: no providers", ErrInvalidDocument)
	}

	doc := &Document{
		providers: make(map[string]ProviderInfo, len(raw)),
		models:    make(map[string]map[string]Model, len(raw)),
	}
	for providerID, payload := range raw {
		if providerID == "" {
			return nil, fmt.Errorf("%w: empty provider ID", ErrInvalidDocument)
		}
		info, models, err := decodeProvider(providerID, payload)
		if err != nil {
			return nil, err
		}
		doc.providers[providerID] = info
		doc.models[providerID] = models
	}
	for id := range doc.providers {
		doc.ordered = append(doc.ordered, id)
	}
	sort.Strings(doc.ordered)

	sum := sha256.Sum256(data)
	doc.source = Source{Origin: origin, RetrievedAt: opts.RetrievedAt, SHA256: hex.EncodeToString(sum[:]), Bytes: len(data)}
	return doc, nil
}

type rawProvider struct {
	ID     *string                    `json:"id"`
	Name   json.RawMessage            `json:"name"`
	Models map[string]json.RawMessage `json:"models"`
}

func decodeProvider(providerID string, payload json.RawMessage) (ProviderInfo, map[string]Model, error) {
	var prov rawProvider
	if err := decodeStrictObject(payload, &prov); err != nil {
		return ProviderInfo{}, nil, err
	}
	if prov.ID != nil && *prov.ID != providerID {
		return ProviderInfo{}, nil, fmt.Errorf("%w: provider key %q declares id %q", ErrAmbiguousDocument, providerID, *prov.ID)
	}
	if prov.Models == nil {
		return ProviderInfo{}, nil, fmt.Errorf("%w: provider %q has no models object", ErrInvalidDocument, providerID)
	}
	info := ProviderInfo{ID: providerID, ModelCount: len(prov.Models)}
	if len(prov.Name) > 0 {
		name, err := decodeString(prov.Name, "provider "+providerID+".name")
		if err != nil {
			return ProviderInfo{}, nil, err
		}
		if name != "" {
			info.Name = present(name)
		}
	}
	models := make(map[string]Model, len(prov.Models))
	for modelID, rawModel := range prov.Models {
		if modelID == "" {
			return ProviderInfo{}, nil, fmt.Errorf("%w: empty model ID in provider %q", ErrInvalidDocument, providerID)
		}
		m, err := decodeModel(providerID, modelID, rawModel)
		if err != nil {
			return ProviderInfo{}, nil, err
		}
		models[modelID] = m
	}
	return info, models, nil
}

type rawModel struct {
	ID               *string         `json:"id"`
	Name             json.RawMessage `json:"name"`
	Family           json.RawMessage `json:"family"`
	Type             json.RawMessage `json:"type"`
	Status           json.RawMessage `json:"status"`
	Attachment       json.RawMessage `json:"attachment"`
	Reasoning        json.RawMessage `json:"reasoning"`
	ReasoningOptions json.RawMessage `json:"reasoning_options"`
	ToolCall         json.RawMessage `json:"tool_call"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Temperature      json.RawMessage `json:"temperature"`
	Modalities       json.RawMessage `json:"modalities"`
	Limit            json.RawMessage `json:"limit"`
	ReleaseDate      json.RawMessage `json:"release_date"`
	LastUpdated      json.RawMessage `json:"last_updated"`
	CanonicalModelID json.RawMessage `json:"canonical_model_id"`
}

func decodeModel(providerID, modelID string, payload json.RawMessage) (Model, error) {
	var raw rawModel
	if err := decodeStrictObject(payload, &raw); err != nil {
		return Model{}, err
	}
	where := providerID + "/" + modelID
	if raw.ID == nil {
		return Model{}, fmt.Errorf("%w: %s has no id", ErrInvalidDocument, where)
	}
	if *raw.ID != modelID {
		return Model{}, fmt.Errorf("%w: model key %q declares id %q in provider %q", ErrAmbiguousDocument, modelID, *raw.ID, providerID)
	}
	m := Model{ProviderID: providerID, ID: modelID}

	stringFields := []struct {
		raw  json.RawMessage
		name string
		dst  *Optional[string]
	}{
		{raw.Name, "name", &m.Name},
		{raw.Family, "family", &m.Family},
		{raw.Type, "type", &m.Type},
		{raw.Status, "status", &m.Status},
		{raw.ReleaseDate, "release_date", &m.ReleaseDate},
		{raw.LastUpdated, "last_updated", &m.LastUpdated},
		{raw.CanonicalModelID, "canonical_model_id", &m.CanonicalModelID},
	}
	for _, f := range stringFields {
		s, err := decodeOptionalString(f.raw, where+"."+f.name)
		if err != nil {
			return Model{}, err
		}
		*f.dst = s
	}
	boolFields := []struct {
		raw  json.RawMessage
		name string
		dst  *Optional[bool]
	}{
		{raw.Attachment, "attachment", &m.Attachment},
		{raw.Reasoning, "reasoning", &m.Reasoning},
		{raw.ToolCall, "tool_call", &m.ToolCall},
		{raw.StructuredOutput, "structured_output", &m.StructuredOutput},
		{raw.Temperature, "temperature", &m.Temperature},
	}
	for _, f := range boolFields {
		b, err := decodeOptionalBool(f.raw, where+"."+f.name)
		if err != nil {
			return Model{}, err
		}
		*f.dst = b
	}
	if len(raw.ReasoningOptions) > 0 {
		opts, err := decodeReasoningOptions(raw.ReasoningOptions, where+".reasoning_options")
		if err != nil {
			return Model{}, err
		}
		m.ReasoningOptions = present(opts)
	}
	if len(raw.Modalities) > 0 && !isNull(raw.Modalities) {
		var mods struct {
			Input  json.RawMessage `json:"input"`
			Output json.RawMessage `json:"output"`
		}
		if err := decodeStrictObject(raw.Modalities, &mods); err != nil {
			return Model{}, wrapPath(err, where+".modalities")
		}
		in, err := decodeOptionalStringList(mods.Input, where+".modalities.input")
		if err != nil {
			return Model{}, err
		}
		out, err := decodeOptionalStringList(mods.Output, where+".modalities.output")
		if err != nil {
			return Model{}, err
		}
		m.InputModalities = in
		m.OutputModalities = out
	}
	if len(raw.Limit) > 0 && !isNull(raw.Limit) {
		var lim struct {
			Context json.RawMessage `json:"context"`
			Input   json.RawMessage `json:"input"`
			Output  json.RawMessage `json:"output"`
		}
		if err := decodeStrictObject(raw.Limit, &lim); err != nil {
			return Model{}, wrapPath(err, where+".limit")
		}
		ctx, err := decodeOptionalLimit(lim.Context, where+".limit.context")
		if err != nil {
			return Model{}, err
		}
		in, err := decodeOptionalLimit(lim.Input, where+".limit.input")
		if err != nil {
			return Model{}, err
		}
		out, err := decodeOptionalLimit(lim.Output, where+".limit.output")
		if err != nil {
			return Model{}, err
		}
		m.ContextLimit, m.InputLimit, m.OutputLimit = ctx, in, out
	}
	return m, nil
}

func decodeReasoningOptions(raw json.RawMessage, path string) ([]ReasoningOption, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("%w: %s must be an array", ErrInvalidDocument, path)
	}
	out := make([]ReasoningOption, 0, len(entries))
	for i, entry := range entries {
		var item struct {
			Type   json.RawMessage `json:"type"`
			Values json.RawMessage `json:"values"`
			Min    json.RawMessage `json:"min"`
			Max    json.RawMessage `json:"max"`
		}
		itemPath := fmt.Sprintf("%s[%d]", path, i)
		if err := decodeStrictObject(entry, &item); err != nil {
			return nil, wrapPath(err, itemPath)
		}
		if len(item.Type) == 0 {
			return nil, fmt.Errorf("%w: %s.type missing", ErrInvalidDocument, itemPath)
		}
		kind, err := decodeString(item.Type, itemPath+".type")
		if err != nil {
			return nil, err
		}
		if kind == "" {
			return nil, fmt.Errorf("%w: %s.type empty", ErrInvalidDocument, itemPath)
		}
		opt := ReasoningOption{Kind: kind}
		if len(item.Values) > 0 {
			vals, err := decodeOptionalStringList(item.Values, itemPath+".values")
			if err != nil {
				return nil, err
			}
			if !vals.Present {
				return nil, fmt.Errorf("%w: %s.values null", ErrInvalidDocument, itemPath)
			}
			opt.Values = vals
		}
		if len(item.Min) > 0 {
			n, err := decodeOptionalCount(item.Min, itemPath+".min")
			if err != nil {
				return nil, err
			}
			opt.Min = n
		}
		if len(item.Max) > 0 {
			n, err := decodeOptionalCount(item.Max, itemPath+".max")
			if err != nil {
				return nil, err
			}
			opt.Max = n
		}
		out = append(out, opt)
	}
	return out, nil
}

// decodeStrictObject rejects top-level JSON that is not a single object and
// rejects trailing data. Unknown members are allowed and ignored.
func decodeStrictObject(data []byte, dst any) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("%w: empty value", ErrInvalidDocument)
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("%w: expected object", ErrInvalidDocument)
	}
	// The shape was already accepted by checkDuplicateKeys, so a remaining
	// decode failure is a schema violation, not broken JSON.
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDocument, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("%w: trailing data", ErrInvalidJSON)
	}
	return nil
}

// checkDuplicateKeys walks the whole document and rejects repeated object
// keys. encoding/json silently keeps the last duplicate, which would hide an
// ambiguous entry.
func checkDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := walkValue(dec, "$"); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("%w: trailing data", ErrInvalidJSON)
	}
	return nil
}

func walkValue(dec *json.Decoder, path string) error {
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			seen := make(map[string]struct{})
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
				}
				key, ok := keyTok.(string)
				if !ok {
					return fmt.Errorf("%w: non-string object key at %s", ErrInvalidJSON, path)
				}
				if _, dup := seen[key]; dup {
					return fmt.Errorf("%w: duplicate key %q at %s", ErrAmbiguousDocument, key, path)
				}
				seen[key] = struct{}{}
				if err := walkValue(dec, path+"."+key); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
		case '[':
			for i := 0; dec.More(); i++ {
				if err := walkValue(dec, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
		default:
			return fmt.Errorf("%w: unexpected delimiter %q", ErrInvalidJSON, t)
		}
	}
	return nil
}

func decodeString(raw json.RawMessage, path string) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%w: %s must be a string", ErrInvalidDocument, path)
	}
	return s, nil
}

// decodeOptionalString treats null as absent. An empty string stays present
// only if the schema can express it; models.dev strings are meaningful text, so
// an empty string is rejected as a broken value instead of being invented.
func decodeOptionalString(raw json.RawMessage, path string) (Optional[string], error) {
	if len(raw) == 0 || isNull(raw) {
		return Optional[string]{}, nil
	}
	s, err := decodeString(raw, path)
	if err != nil {
		return Optional[string]{}, err
	}
	if s == "" {
		return Optional[string]{}, fmt.Errorf("%w: %s is empty", ErrInvalidDocument, path)
	}
	return present(s), nil
}

func decodeOptionalBool(raw json.RawMessage, path string) (Optional[bool], error) {
	if len(raw) == 0 || isNull(raw) {
		return Optional[bool]{}, nil
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return Optional[bool]{}, fmt.Errorf("%w: %s must be a boolean", ErrInvalidDocument, path)
	}
	return present(b), nil
}

func decodeOptionalLimit(raw json.RawMessage, path string) (Optional[int64], error) {
	n, err := decodeOptionalCount(raw, path)
	if err != nil {
		return Optional[int64]{}, err
	}
	if n.Present && n.Value < 0 {
		return Optional[int64]{}, fmt.Errorf("%w: %s is negative", ErrInvalidDocument, path)
	}
	return n, nil
}

func decodeOptionalCount(raw json.RawMessage, path string) (Optional[int64], error) {
	if len(raw) == 0 || isNull(raw) {
		return Optional[int64]{}, nil
	}
	trimmed := bytes.TrimSpace(raw)
	// json.Number would silently accept a quoted numeric string; a type change
	// in the schema must surface instead of being normalized away.
	if len(trimmed) == 0 || trimmed[0] == '"' {
		return Optional[int64]{}, fmt.Errorf("%w: %s must be an unquoted integer", ErrInvalidDocument, path)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var num json.Number
	if err := dec.Decode(&num); err != nil {
		return Optional[int64]{}, fmt.Errorf("%w: %s must be an integer", ErrInvalidDocument, path)
	}
	v, err := num.Int64()
	if err != nil {
		return Optional[int64]{}, fmt.Errorf("%w: %s must be a plain integer", ErrInvalidDocument, path)
	}
	return present(v), nil
}

func decodeOptionalStringList(raw json.RawMessage, path string) (Optional[[]string], error) {
	if len(raw) == 0 || isNull(raw) {
		return Optional[[]string]{}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return Optional[[]string]{}, fmt.Errorf("%w: %s must be an array", ErrInvalidDocument, path)
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		s, err := decodeString(item, fmt.Sprintf("%s[%d]", path, i))
		if err != nil {
			return Optional[[]string]{}, err
		}
		if s == "" {
			return Optional[[]string]{}, fmt.Errorf("%w: %s[%d] is empty", ErrInvalidDocument, path, i)
		}
		out = append(out, s)
	}
	return present(out), nil
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func wrapPath(err error, path string) error {
	return fmt.Errorf("%w (%s)", err, path)
}

// validateOrigin accepts a sanitized HTTP(S) URL without userinfo, query or
// fragment, or an opaque local label without URL or path separators.
func validateOrigin(origin string) error {
	if strings.ContainsAny(origin, "\r\n\t ") {
		return fmt.Errorf("%w: whitespace in origin", ErrInvalidSource)
	}
	if strings.Contains(origin, ":") {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
			return fmt.Errorf("%w: unsafe origin", ErrInvalidSource)
		}
		return nil
	}
	// An opaque local label must not be able to escape into a filesystem path.
	if strings.ContainsAny(origin, "?#@%\\") || strings.Contains(origin, "..") || strings.HasPrefix(origin, ".") || strings.HasPrefix(origin, "/") {
		return fmt.Errorf("%w: unsafe origin", ErrInvalidSource)
	}
	return nil
}

// ErrAmbiguousDocument marks entries whose identity cannot be established
// because the document contradicts itself. It is distinct from ErrNotFound.
var ErrAmbiguousDocument = errors.New("reference: ambiguous document entry")

// IsAmbiguous reports whether err is an ambiguity error.
func IsAmbiguous(err error) bool { return errors.Is(err, ErrAmbiguousDocument) }
