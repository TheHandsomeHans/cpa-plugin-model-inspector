// Package configpatch computes reviewable, minimal edits of CLIProxyAPI v8
// config sections as returned by GET /v8/management/config/<path> (JSON).
//
// It performs no I/O and never logs. Sections can contain plaintext upstream
// API keys; callers must not persist or log them. Every edit is verified by
// reverting the allowed paths in the candidate and requiring the result to be
// deeply equal to the original, so nothing else (keys, other providers,
// unknown fields, other models) can change.
//
// Supported sections (core schema 38fe929, internal/config/config_types.go):
//   - api-keys/openai-compatibility: a list of provider groups, each with a
//     "models" list. Writable fields: max-context-length, display-name,
//     input-modalities, output-modalities, thinking.levels.
//   - oauth/settings: a map of channel to a list of {name, alias,
//     max-context-length}. Writable field: max-context-length.
//
// The core schema has no per-model output-token limit; it is never written.
package configpatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"unicode"
)

type Kind string

const (
	KindOpenAI Kind = "openai-compatibility"
	KindOAuth  Kind = "oauth-settings"
)

type Field string

const (
	FieldContext          Field = "max-context-length"
	FieldDisplayName      Field = "display-name"
	FieldInputModalities  Field = "input-modalities"
	FieldOutputModalities Field = "output-modalities"
	FieldThinkingLevels   Field = "thinking.levels"
)

// Fields lists the writable fields per section kind.
func Fields(k Kind) []Field {
	switch k {
	case KindOpenAI:
		return []Field{FieldContext, FieldDisplayName, FieldInputModalities, FieldOutputModalities, FieldThinkingLevels}
	case KindOAuth:
		return []Field{FieldContext}
	}
	return nil
}

const openAIProviderPrefix = "openai-compatible-"

// MaxSectionBytes bounds a section document.
const MaxSectionBytes = 4 << 20

var (
	ErrInvalid       = errors.New("configpatch: invalid section or change")
	ErrNotFound      = errors.New("configpatch: target not found")
	ErrAmbiguous     = errors.New("configpatch: target is ambiguous")
	ErrPrecondition  = errors.New("configpatch: current value differs from expected value")
	ErrUnexpectedDif = errors.New("configpatch: candidate differs outside the selected fields")
)

// Target names an inventory access route: the provider as reported by the
// host registry and the model ID as listed for it.
type Target struct {
	Provider string `json:"provider"`
	ModelID  string `json:"model_id"`
	// MatchID optionally names the model ID used for the reference lookup,
	// e.g. the upstream name behind a global alias. It never affects Resolve.
	MatchID string `json:"match_id,omitempty"`
}

// Location is a resolved target inside one section.
type Location struct {
	Kind    Kind
	Group   int    // openai: index into the group list
	Model   int    // openai: index into the group's models
	Channel string // oauth: channel key
	Entry   int    // oauth: index into the channel list, -1 = not present yet
	Path    string // human-readable, secret-free path
}

// Decode parses a section with exact numbers. Trailing data is rejected.
func Decode(raw []byte) (any, error) {
	if len(raw) == 0 || len(raw) > MaxSectionBytes {
		return nil, fmt.Errorf("%w: section size", ErrInvalid)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: section is not JSON", ErrInvalid)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing data", ErrInvalid)
	}
	return v, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// Resolve finds the single config entry that controls the target.
func Resolve(kind Kind, section any, t Target) (Location, error) {
	switch kind {
	case KindOpenAI:
		return resolveOpenAI(section, t)
	case KindOAuth:
		return resolveOAuth(section, t)
	}
	return Location{}, fmt.Errorf("%w: kind", ErrInvalid)
}

func resolveOpenAI(section any, t Target) (Location, error) {
	groups, ok := section.([]any)
	if !ok {
		return Location{}, fmt.Errorf("%w: openai-compatibility must be a list", ErrInvalid)
	}
	if !strings.HasPrefix(t.Provider, openAIProviderPrefix) || t.ModelID == "" {
		return Location{}, fmt.Errorf("%w: provider %q is not an OpenAI-compatible group", ErrNotFound, t.Provider)
	}
	want := strings.TrimPrefix(t.Provider, openAIProviderPrefix)
	gi := -1
	for i, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			continue
		}
		// The core derives the provider key from the lowercased, trimmed name.
		if strings.ToLower(strings.TrimSpace(str(m["name"]))) == want {
			if gi >= 0 {
				return Location{}, fmt.Errorf("%w: several groups map to provider %q", ErrAmbiguous, t.Provider)
			}
			gi = i
		}
	}
	if gi < 0 {
		return Location{}, fmt.Errorf("%w: no group for provider %q", ErrNotFound, t.Provider)
	}
	group := groups[gi].(map[string]any)
	ids := []string{t.ModelID}
	if prefix := strings.Trim(strings.TrimSpace(str(group["prefix"])), "/"); prefix != "" && strings.HasPrefix(t.ModelID, prefix+"/") {
		ids = append(ids, strings.TrimPrefix(t.ModelID, prefix+"/"))
	}
	models, _ := group["models"].([]any)
	mi := -1
	for i, mv := range models {
		m, ok := mv.(map[string]any)
		if !ok {
			continue
		}
		exposed := str(m["alias"])
		if exposed == "" {
			exposed = str(m["name"])
		}
		for _, id := range ids {
			if exposed == id {
				if mi >= 0 && mi != i {
					return Location{}, fmt.Errorf("%w: several models expose %q", ErrAmbiguous, t.ModelID)
				}
				mi = i
			}
		}
	}
	if mi < 0 {
		return Location{}, fmt.Errorf("%w: model %q not configured in this group", ErrNotFound, t.ModelID)
	}
	m := models[mi].(map[string]any)
	return Location{Kind: KindOpenAI, Group: gi, Model: mi, Path: fmt.Sprintf("api-keys.openai-compatibility[name=%s].models[%s]", str(group["name"]), modelLabel(m))}, nil
}

// ModelNames returns the upstream name and the alias of a resolved
// OpenAI-compatible model entry; both are empty for other kinds.
func ModelNames(section any, loc Location) (name, alias string) {
	if loc.Kind != KindOpenAI {
		return "", ""
	}
	m := section.([]any)[loc.Group].(map[string]any)["models"].([]any)[loc.Model].(map[string]any)
	return str(m["name"]), str(m["alias"])
}

func modelLabel(m map[string]any) string {
	if a := str(m["alias"]); a != "" {
		return "alias=" + a
	}
	return "name=" + str(m["name"])
}

func resolveOAuth(section any, t Target) (Location, error) {
	channels, ok := section.(map[string]any)
	if !ok {
		return Location{}, fmt.Errorf("%w: oauth settings must be an object", ErrInvalid)
	}
	channel := strings.ToLower(strings.TrimSpace(t.Provider))
	if channel == "" || strings.HasPrefix(channel, openAIProviderPrefix) || t.ModelID == "" {
		return Location{}, fmt.Errorf("%w: provider %q is not an OAuth channel", ErrNotFound, t.Provider)
	}
	// Keys are lowercased on load; differing case would collide.
	key := ""
	for k := range channels {
		if strings.ToLower(k) == channel {
			if key != "" {
				return Location{}, fmt.Errorf("%w: several keys for channel %q", ErrAmbiguous, channel)
			}
			key = k
		}
	}
	loc := Location{Kind: KindOAuth, Channel: channel, Entry: -1, Path: fmt.Sprintf("oauth.settings.%s[name=%s]", channel, t.ModelID)}
	if key == "" {
		return loc, nil
	}
	loc.Channel = key
	entries, ok := channels[key].([]any)
	if !ok {
		return Location{}, fmt.Errorf("%w: channel %q must be a list", ErrInvalid, key)
	}
	for i, ev := range entries {
		e, ok := ev.(map[string]any)
		if !ok {
			return Location{}, fmt.Errorf("%w: channel entry is not an object", ErrInvalid)
		}
		// An alias match takes precedence over a name match in the core.
		if str(e["alias"]) == t.ModelID {
			return Location{}, fmt.Errorf("%w: an alias entry already overrides %q; edit it manually", ErrAmbiguous, t.ModelID)
		}
		if str(e["name"]) == t.ModelID && str(e["alias"]) == "" {
			if loc.Entry >= 0 {
				return Location{}, fmt.Errorf("%w: several entries for %q", ErrAmbiguous, t.ModelID)
			}
			loc.Entry = i
		}
	}
	return loc, nil
}

// fieldParent returns the object holding the field's leaf key, or nil.
func fieldParent(section any, loc Location, f Field, create bool) (map[string]any, string) {
	var entry map[string]any
	switch loc.Kind {
	case KindOpenAI:
		group := section.([]any)[loc.Group].(map[string]any)
		entry = group["models"].([]any)[loc.Model].(map[string]any)
	case KindOAuth:
		if loc.Entry < 0 {
			return nil, ""
		}
		entry = section.(map[string]any)[loc.Channel].([]any)[loc.Entry].(map[string]any)
	}
	if f == FieldThinkingLevels {
		thinking, ok := entry["thinking"].(map[string]any)
		if !ok {
			if !create || (entry["thinking"] != nil) {
				return nil, ""
			}
			thinking = map[string]any{}
			entry["thinking"] = thinking
		}
		return thinking, "levels"
	}
	return entry, string(f)
}

// Current returns the configured value of a field (nil, false if absent).
func Current(section any, loc Location, f Field) (any, bool) {
	parent, key := fieldParent(section, loc, f, false)
	if parent == nil {
		return nil, false
	}
	v, ok := parent[key]
	return v, ok && v != nil
}

// Change sets (or with Delete removes) one field. Expect, when set, is a
// precondition on the current value (used for undo); ExpectAbsent requires
// the field to be absent.
type Change struct {
	Target       Target `json:"target"`
	Field        Field  `json:"field"`
	Value        any    `json:"value,omitempty"`
	Delete       bool   `json:"delete,omitempty"`
	Expect       any    `json:"expect,omitempty"`
	ExpectAbsent bool   `json:"expect_absent,omitempty"`
}

type DiffEntry struct {
	Target Target `json:"target"`
	Path   string `json:"path"`
	Field  Field  `json:"field"`
	Old    any    `json:"old"` // nil = absent
	New    any    `json:"new"` // nil = removed
}

// Apply returns a verified candidate section and the effective diff. The
// input section is not modified. Changes that set the current value again
// produce no diff entry (idempotent); an empty diff is not an error.
func Apply(kind Kind, section any, changes []Change) (any, []DiffEntry, error) {
	if len(changes) == 0 || len(changes) > 512 {
		return nil, nil, fmt.Errorf("%w: change count", ErrInvalid)
	}
	allowed := map[Field]bool{}
	for _, f := range Fields(kind) {
		allowed[f] = true
	}
	candidate := clone(section)
	var diff []DiffEntry
	touched := map[string]bool{}
	for _, c := range changes {
		if !allowed[c.Field] {
			return nil, nil, fmt.Errorf("%w: field %q not writable for %s", ErrInvalid, c.Field, kind)
		}
		value, err := normalizeValue(c.Field, c.Value, c.Delete)
		if err != nil {
			return nil, nil, err
		}
		loc, err := Resolve(kind, candidate, c.Target)
		if err != nil {
			return nil, nil, err
		}
		key := loc.Path + "\x00" + string(c.Field)
		if touched[key] {
			return nil, nil, fmt.Errorf("%w: duplicate change for %s %s", ErrInvalid, loc.Path, c.Field)
		}
		touched[key] = true
		old, present := Current(candidate, loc, c.Field)
		if c.ExpectAbsent && present {
			return nil, nil, fmt.Errorf("%w: %s %s", ErrPrecondition, loc.Path, c.Field)
		}
		if c.Expect != nil && (!present || !Equal(c.Field, old, c.Expect)) {
			return nil, nil, fmt.Errorf("%w: %s %s", ErrPrecondition, loc.Path, c.Field)
		}
		if c.Delete {
			if !present {
				continue
			}
			parent, k := fieldParent(candidate, loc, c.Field, false)
			delete(parent, k)
			if c.Field == FieldThinkingLevels && len(parent) == 0 {
				removeEmptyThinking(candidate, loc)
			}
			if loc.Kind == KindOAuth {
				removeBareOAuthEntry(candidate, loc)
			}
			diff = append(diff, DiffEntry{c.Target, loc.Path, c.Field, old, nil})
			continue
		}
		if present && Equal(c.Field, old, value) {
			continue
		}
		if loc.Kind == KindOAuth && loc.Entry < 0 {
			loc = appendOAuthEntry(candidate, loc, c.Target.ModelID)
		}
		parent, k := fieldParent(candidate, loc, c.Field, true)
		if parent == nil {
			return nil, nil, fmt.Errorf("%w: %s has a non-object thinking value", ErrInvalid, loc.Path)
		}
		parent[k] = value
		var oldOut any
		if present {
			oldOut = old
		}
		diff = append(diff, DiffEntry{c.Target, loc.Path, c.Field, oldOut, value})
	}
	if err := verify(kind, section, candidate, changes); err != nil {
		return nil, nil, err
	}
	return candidate, diff, nil
}

func removeEmptyThinking(section any, loc Location) {
	entry := section.([]any)[loc.Group].(map[string]any)["models"].([]any)[loc.Model].(map[string]any)
	delete(entry, "thinking")
}

// removeBareOAuthEntry drops an entry that only names the model, so undoing
// an appended override restores the original list.
func removeBareOAuthEntry(section any, loc Location) {
	channels := section.(map[string]any)
	entries := channels[loc.Channel].([]any)
	e := entries[loc.Entry].(map[string]any)
	if len(e) == 1 && e["name"] != nil {
		entries = append(entries[:loc.Entry:loc.Entry], entries[loc.Entry+1:]...)
		if len(entries) == 0 {
			delete(channels, loc.Channel)
		} else {
			channels[loc.Channel] = entries
		}
	}
}

func appendOAuthEntry(section any, loc Location, modelID string) Location {
	channels := section.(map[string]any)
	entries, _ := channels[loc.Channel].([]any)
	channels[loc.Channel] = append(entries, map[string]any{"name": modelID})
	loc.Entry = len(entries)
	return loc
}

// verify removes every selected field from copies of the original and the
// candidate and requires both to be exactly equal afterwards. Entries that
// only name a model (appended OAuth overrides) and empty channel lists are
// removed symmetrically.
func verify(kind Kind, original, candidate any, changes []Change) error {
	a, b := clone(original), clone(candidate)
	for _, c := range changes {
		strip(kind, a, c)
		strip(kind, b, c)
	}
	if kind == KindOAuth {
		dropEmptyChannels(a)
		dropEmptyChannels(b)
	}
	if !reflect.DeepEqual(a, b) {
		return ErrUnexpectedDif
	}
	return nil
}

func strip(kind Kind, tree any, c Change) {
	loc, err := Resolve(kind, tree, c.Target)
	if err != nil || (loc.Kind == KindOAuth && loc.Entry < 0) {
		return
	}
	parent, key := fieldParent(tree, loc, c.Field, false)
	if parent == nil {
		return
	}
	delete(parent, key)
	if c.Field == FieldThinkingLevels && len(parent) == 0 {
		removeEmptyThinking(tree, loc)
	}
	if loc.Kind == KindOAuth {
		removeBareOAuthEntry(tree, loc)
	}
}

func dropEmptyChannels(tree any) {
	channels, ok := tree.(map[string]any)
	if !ok {
		return
	}
	for k, v := range channels {
		if list, ok := v.([]any); ok && len(list) == 0 {
			delete(channels, k)
		}
	}
}

func clone(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = clone(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = clone(x)
		}
		return out
	}
	return v
}

var tokenPattern = func(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// normalizeValue validates the shape of a value. Allowlists for proposed
// values live in Propose; any well-formed value may be restored by undo.
func normalizeValue(f Field, v any, del bool) (any, error) {
	if del {
		if v != nil {
			return nil, fmt.Errorf("%w: delete with value", ErrInvalid)
		}
		return nil, nil
	}
	bad := fmt.Errorf("%w: invalid value for %s", ErrInvalid, f)
	switch f {
	case FieldContext:
		n, ok := toInt(v)
		if !ok || n <= 0 || n > 100_000_000 {
			return nil, bad
		}
		return json.Number(fmt.Sprint(n)), nil
	case FieldDisplayName:
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" || len(s) > 256 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return nil, bad
		}
		return s, nil
	case FieldInputModalities, FieldOutputModalities, FieldThinkingLevels:
		list, ok := v.([]any)
		if !ok || len(list) == 0 || len(list) > 16 {
			return nil, bad
		}
		out := make([]any, 0, len(list))
		seen := map[string]bool{}
		for _, x := range list {
			s, ok := x.(string)
			if !ok || !tokenPattern(s) || seen[s] {
				return nil, bad
			}
			seen[s] = true
			out = append(out, s)
		}
		return out, nil
	}
	return nil, bad
}

func toInt(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case float64:
		i := int64(n)
		return i, float64(i) == n
	case int64:
		return n, true
	case int:
		return int64(n), true
	}
	return 0, false
}

// Equal compares values the way the core interprets them: numbers by value,
// modality and level lists as case-insensitive sets.
func Equal(f Field, a, b any) bool {
	switch f {
	case FieldContext:
		x, ok1 := toInt(a)
		y, ok2 := toInt(b)
		return ok1 && ok2 && x == y
	case FieldInputModalities, FieldOutputModalities, FieldThinkingLevels:
		return reflect.DeepEqual(set(a), set(b)) && set(a) != nil
	}
	return reflect.DeepEqual(a, b)
}

func set(v any) []string {
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			for _, x := range s {
				list = append(list, x)
			}
		} else {
			return nil
		}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, x := range list {
		s, ok := x.(string)
		if !ok {
			return nil
		}
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
