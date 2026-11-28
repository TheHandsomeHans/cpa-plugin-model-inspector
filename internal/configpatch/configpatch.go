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
//     input-modalities, output-modalities and the thinking fields.
//   - api-keys/<family> (claude, codex, gemini, xai, meta): the same list
//     shape. Writable fields: max-context-length, display-name and the
//     thinking fields.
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
	KindClaude Kind = "claude-api-key"
	KindCodex  Kind = "codex-api-key"
	KindGemini Kind = "gemini-api-key"
	KindXAI    Kind = "xai-api-key"
	KindMeta   Kind = "meta-api-key"
)

// APIKeyKinds lists the api-keys/<family> section kinds.
var APIKeyKinds = []Kind{KindClaude, KindCodex, KindGemini, KindXAI, KindMeta}

// family returns the api-keys family name of an API-key kind, or "".
func family(k Kind) string {
	for _, f := range APIKeyKinds {
		if k == f {
			return strings.TrimSuffix(string(k), "-api-key")
		}
	}
	return ""
}

// listShaped reports kinds whose section is a list of groups with models.
func listShaped(k Kind) bool { return k == KindOpenAI || family(k) != "" }

type Field string

const (
	FieldContext          Field = "max-context-length"
	FieldDisplayName      Field = "display-name"
	FieldInputModalities  Field = "input-modalities"
	FieldOutputModalities Field = "output-modalities"
	FieldThinkingLevels   Field = "thinking.levels"
	FieldThinkingMin      Field = "thinking.min"
	FieldThinkingMax      Field = "thinking.max"
	FieldThinkingZero     Field = "thinking.zero-allowed"
	FieldThinkingDynamic  Field = "thinking.dynamic-allowed"
	// FieldModels pins an API-key group's model list. It is not in Fields: it is
	// handled by applyModels before all other changes.
	FieldModels Field = "models"
)

// thinkingKeys maps the fields stored in a model's "thinking" object to their key.
var thinkingKeys = map[Field]string{
	FieldThinkingLevels:  "levels",
	FieldThinkingMin:     "min",
	FieldThinkingMax:     "max",
	FieldThinkingZero:    "zero-allowed",
	FieldThinkingDynamic: "dynamic-allowed",
}

// Fields lists the writable fields per section kind.
func Fields(k Kind) []Field {
	switch {
	case k == KindOpenAI:
		return []Field{FieldContext, FieldDisplayName, FieldInputModalities, FieldOutputModalities, FieldThinkingLevels, FieldThinkingMin, FieldThinkingMax, FieldThinkingZero, FieldThinkingDynamic}
	case k == KindOAuth:
		return []Field{FieldContext}
	case family(k) != "":
		return []Field{FieldContext, FieldDisplayName, FieldThinkingLevels, FieldThinkingMin, FieldThinkingMax, FieldThinkingZero, FieldThinkingDynamic}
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
	Group   int    // openai and API-key families: index into the group list
	Model   int    // openai and API-key families: index into the group's models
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
	if fam := family(kind); fam != "" {
		return resolveFamily(kind, fam, section, t)
	}
	return Location{}, fmt.Errorf("%w: kind", ErrInvalid)
}

// matchModels returns every (group, model) index pair that exposes id. A
// model is exposed under its alias, else its name; a group "prefix" may
// additionally qualify the ID as "<prefix>/<id>". only >= 0 limits the scan
// to that group.
func matchModels(groups []any, only int, id string) [][2]int {
	var out [][2]int
	for gi, g := range groups {
		group, ok := g.(map[string]any)
		if !ok || (only >= 0 && gi != only) {
			continue
		}
		ids := []string{id}
		if prefix := strings.Trim(strings.TrimSpace(str(group["prefix"])), "/"); prefix != "" && strings.HasPrefix(id, prefix+"/") {
			ids = append(ids, strings.TrimPrefix(id, prefix+"/"))
		}
		models, _ := group["models"].([]any)
		for mi, mv := range models {
			m, ok := mv.(map[string]any)
			if !ok {
				continue
			}
			exposed := str(m["alias"])
			if exposed == "" {
				exposed = str(m["name"])
			}
			for _, x := range ids {
				if exposed == x {
					out = append(out, [2]int{gi, mi})
					break
				}
			}
		}
	}
	return out
}

func modelAt(section any, gi, mi int) map[string]any {
	return section.([]any)[gi].(map[string]any)["models"].([]any)[mi].(map[string]any)
}

func resolveFamily(kind Kind, fam string, section any, t Target) (Location, error) {
	groups, ok := section.([]any)
	if !ok {
		return Location{}, fmt.Errorf("%w: api-keys.%s must be a list", ErrInvalid, fam)
	}
	if strings.ToLower(strings.TrimSpace(t.Provider)) != fam || t.ModelID == "" {
		return Location{}, fmt.Errorf("%w: provider %q is not the %s API-key family", ErrNotFound, t.Provider, fam)
	}
	matches := matchModels(groups, -1, t.ModelID)
	switch {
	case len(matches) == 0:
		return Location{}, fmt.Errorf("%w: model %q is not configured as a model entry in api-keys.%s; adding one would change routing", ErrNotFound, t.ModelID, fam)
	case len(matches) > 1 && matches[0][0] != matches[len(matches)-1][0]:
		return Location{}, fmt.Errorf("%w: model %q is configured in several groups of api-keys.%s; edit manually", ErrAmbiguous, t.ModelID, fam)
	case len(matches) > 1:
		return Location{}, fmt.Errorf("%w: several models expose %q", ErrAmbiguous, t.ModelID)
	}
	gi, mi := matches[0][0], matches[0][1]
	return Location{Kind: kind, Group: gi, Model: mi, Path: fmt.Sprintf("api-keys.%s[%d].models[%s]", fam, gi, modelLabel(modelAt(section, gi, mi)))}, nil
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
	matches := matchModels(groups, gi, t.ModelID)
	if len(matches) > 1 {
		return Location{}, fmt.Errorf("%w: several models expose %q", ErrAmbiguous, t.ModelID)
	}
	if len(matches) == 0 {
		return Location{}, fmt.Errorf("%w: model %q not configured in this group", ErrNotFound, t.ModelID)
	}
	mi := matches[0][1]
	return Location{Kind: KindOpenAI, Group: gi, Model: mi, Path: fmt.Sprintf("api-keys.openai-compatibility[name=%s].models[%s]", str(groups[gi].(map[string]any)["name"]), modelLabel(modelAt(section, gi, mi)))}, nil
}

// ModelNames returns the upstream name and the alias of a resolved model
// entry of a list-shaped section; both are empty for other kinds.
func ModelNames(section any, loc Location) (name, alias string) {
	if !listShaped(loc.Kind) {
		return "", ""
	}
	m := modelAt(section, loc.Group, loc.Model)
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
	switch {
	case listShaped(loc.Kind):
		entry = modelAt(section, loc.Group, loc.Model)
	case loc.Kind == KindOAuth:
		if loc.Entry < 0 {
			return nil, ""
		}
		entry = section.(map[string]any)[loc.Channel].([]any)[loc.Entry].(map[string]any)
	}
	if key, ok := thinkingKeys[f]; ok {
		thinking, ok := entry["thinking"].(map[string]any)
		if !ok {
			if !create || (entry["thinking"] != nil) {
				return nil, ""
			}
			thinking = map[string]any{}
			entry["thinking"] = thinking
		}
		return thinking, key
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
// the field to be absent. Group is used only by FieldModels: the index of the
// API-key group whose model list is pinned or unpinned.
type Change struct {
	Target       Target `json:"target"`
	Field        Field  `json:"field"`
	Value        any    `json:"value,omitempty"`
	Delete       bool   `json:"delete,omitempty"`
	Expect       any    `json:"expect,omitempty"`
	ExpectAbsent bool   `json:"expect_absent,omitempty"`
	Group        *int   `json:"group,omitempty"`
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
	// Pinning goes first so that field changes in the same batch can target
	// the models it creates.
	pinned := map[int]bool{}
	for _, c := range changes {
		if c.Field != FieldModels {
			continue
		}
		if c.Group != nil && pinned[*c.Group] {
			return nil, nil, fmt.Errorf("%w: several model changes for api-keys group %d", ErrInvalid, *c.Group)
		}
		entry, err := applyModels(kind, candidate, c)
		if err != nil {
			return nil, nil, err
		}
		pinned[*c.Group] = true
		diff = append(diff, entry)
	}
	touched := map[string]bool{}
	for _, c := range changes {
		if c.Field == FieldModels {
			continue
		}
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
			if thinkingKeys[c.Field] != "" && len(parent) == 0 {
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
	// Fields are validated one by one above. The core uses a configured thinking
	// object instead of the catalog profile (modelconfig.ResolveModelInfo), so a
	// touched object must be usable on its own: levels, or a budget with max > 0
	// and min <= max.
	for _, c := range changes {
		if _, isThinking := thinkingKeys[c.Field]; !isThinking {
			continue
		}
		loc, err := Resolve(kind, candidate, c.Target)
		if err != nil {
			continue
		}
		thinking, _ := fieldParent(candidate, loc, FieldThinkingMin, false)
		if thinking == nil {
			continue
		}
		lo, okLo := toInt(thinking["min"])
		hi, okHi := toInt(thinking["max"])
		levels, _ := thinking["levels"].([]any)
		switch {
		case okLo && okHi && lo > hi:
			return nil, nil, fmt.Errorf("%w: %s thinking.min exceeds thinking.max", ErrInvalid, loc.Path)
		case len(levels) == 0 && (!okHi || hi <= 0):
			return nil, nil, fmt.Errorf("%w: %s thinking needs reasoning levels or a budget maximum above 0; a configured thinking object replaces the catalog profile", ErrInvalid, loc.Path)
		}
	}
	if err := verify(kind, section, candidate, changes); err != nil {
		return nil, nil, err
	}
	return candidate, diff, nil
}

// applyModels pins (Value) or unpins (Delete with Expect) the "models" list of
// one api-keys group. A group with a list is never overwritten by a pin.
func applyModels(kind Kind, candidate any, c Change) (DiffEntry, error) {
	switch kind {
	case KindClaude, KindGemini, KindXAI, KindMeta:
	default:
		return DiffEntry{}, fmt.Errorf("%w: models cannot be pinned for %s", ErrInvalid, kind)
	}
	fam := family(kind)
	if strings.ToLower(strings.TrimSpace(c.Target.Provider)) != fam {
		return DiffEntry{}, fmt.Errorf("%w: models target provider %q is not the %s API-key family", ErrInvalid, c.Target.Provider, fam)
	}
	groups, ok := candidate.([]any)
	if !ok {
		return DiffEntry{}, fmt.Errorf("%w: api-keys.%s must be a list", ErrInvalid, fam)
	}
	if c.Group == nil || *c.Group < 0 || *c.Group >= len(groups) {
		return DiffEntry{}, fmt.Errorf("%w: models group index out of range", ErrInvalid)
	}
	group, ok := groups[*c.Group].(map[string]any)
	if !ok {
		return DiffEntry{}, fmt.Errorf("%w: api-keys.%s[%d] must be an object", ErrInvalid, fam, *c.Group)
	}
	path := fmt.Sprintf("api-keys.%s[%d].models", fam, *c.Group)
	cur := group["models"]
	if c.Delete {
		if c.Value != nil {
			return DiffEntry{}, fmt.Errorf("%w: delete with value", ErrInvalid)
		}
		names, ok := pinNames(c.Expect)
		if !ok {
			return DiffEntry{}, fmt.Errorf("%w: models expect must be a list of names", ErrInvalid)
		}
		list, ok := cur.([]any)
		if !ok || len(list) != len(names) {
			return DiffEntry{}, fmt.Errorf("%w: %s", ErrPrecondition, path)
		}
		for i, x := range list {
			m, ok := x.(map[string]any)
			if !ok || len(m) != 1 {
				return DiffEntry{}, fmt.Errorf("%w: %s", ErrPrecondition, path)
			}
			if s, _ := m["name"].(string); s != names[i] {
				return DiffEntry{}, fmt.Errorf("%w: %s", ErrPrecondition, path)
			}
		}
		delete(group, "models")
		return DiffEntry{c.Target, path, FieldModels, len(names), nil}, nil
	}
	if cur != nil {
		if list, ok := cur.([]any); !ok || len(list) > 0 {
			return DiffEntry{}, fmt.Errorf("%w: %s", ErrPrecondition, path)
		}
	}
	names, ok := pinNames(c.Value)
	if !ok {
		return DiffEntry{}, fmt.Errorf("%w: models must be 1 to 1000 unique model names", ErrInvalid)
	}
	list := make([]any, len(names))
	for i, n := range names {
		list[i] = map[string]any{"name": n}
	}
	group["models"] = list
	return DiffEntry{c.Target, path, FieldModels, nil, len(names)}, nil
}

// pinNames returns the model names of a pinned list: 1 to 1000 unique, non-empty
// strings of at most 256 characters without control characters.
func pinNames(v any) ([]string, bool) {
	var out []string
	switch list := v.(type) {
	case []string:
		out = list
	case []any:
		for _, x := range list {
			s, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
	default:
		return nil, false
	}
	if len(out) == 0 || len(out) > 1000 {
		return nil, false
	}
	seen := map[string]bool{}
	for _, s := range out {
		if strings.TrimSpace(s) == "" || len(s) > 256 || strings.IndexFunc(s, unicode.IsControl) >= 0 || seen[s] {
			return nil, false
		}
		seen[s] = true
	}
	return out, true
}

func removeEmptyThinking(section any, loc Location) {
	delete(modelAt(section, loc.Group, loc.Model), "thinking")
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
	// Field strips run before the model lists go, so a field change on a pinned
	// model still resolves in the candidate and is removed there.
	for _, c := range changes {
		if c.Field != FieldModels {
			strip(kind, a, c)
			strip(kind, b, c)
		}
	}
	for _, c := range changes {
		if c.Field == FieldModels {
			stripModels(a, c)
			stripModels(b, c)
		}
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
	if thinkingKeys[c.Field] != "" && len(parent) == 0 {
		removeEmptyThinking(tree, loc)
	}
	if loc.Kind == KindOAuth {
		removeBareOAuthEntry(tree, loc)
	}
}

// stripModels removes the "models" key of the pinned group from a tree copy.
func stripModels(tree any, c Change) {
	groups, ok := tree.([]any)
	if !ok || c.Group == nil || *c.Group < 0 || *c.Group >= len(groups) {
		return
	}
	if group, ok := groups[*c.Group].(map[string]any); ok {
		delete(group, "models")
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
	case FieldThinkingMin, FieldThinkingMax:
		n, ok := toInt(v)
		if !ok || n < 0 || n > 10_000_000 {
			return nil, bad
		}
		return json.Number(fmt.Sprint(n)), nil
	case FieldThinkingZero, FieldThinkingDynamic:
		b, ok := v.(bool)
		if !ok {
			return nil, bad
		}
		return b, nil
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
	case FieldContext, FieldThinkingMin, FieldThinkingMax:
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
