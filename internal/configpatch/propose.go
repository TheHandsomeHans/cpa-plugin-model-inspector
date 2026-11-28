package configpatch

import (
	"strings"
	"unicode"
)

// Reference carries the models.dev values of one exact first-party match.
// Nil or empty fields are absent in the reference and are never invented.
type Reference struct {
	ContextLimit     *int64
	Name             *string
	InputModalities  []string
	OutputModalities []string
	Reasoning        *bool
	// ReasoningKinds lists the "type" of every reasoning option; EffortValues
	// are the values of the effort option when exactly one exists.
	ReasoningKinds []string
	EffortValues   []string
	// BudgetMin and BudgetMax are the bounds of the only reasoning option
	// when it is budget-based.
	BudgetMin *int64
	BudgetMax *int64
}

type Status string

const (
	StatusMissing     Status = "missing"     // not configured; proposed by default
	StatusDiffers     Status = "differs"     // configured differently; opt-in only
	StatusEqual       Status = "equal"       // nothing to do
	StatusUnavailable Status = "unavailable" // no safe value can be derived
)

type Proposal struct {
	Field          Field  `json:"field"`
	Current        any    `json:"current"`
	CurrentPresent bool   `json:"current_present"`
	Proposed       any    `json:"proposed,omitempty"`
	Status         Status `json:"status"`
	Reason         string `json:"reason,omitempty"`
}

// Modalities accepted from the reference. The core stores modalities as free
// lowercase strings; only values with an established meaning are proposed.
var modalityAllowlist = map[string]bool{"text": true, "image": true, "audio": true, "video": true, "pdf": true}

// CPA thinking levels (core internal/thinking/convert.go levelToBudgetMap).
var levelAllowlist = map[string]bool{"none": true, "auto": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// Propose derives per-field proposals for a resolved location.
func Propose(kind Kind, section any, loc Location, ref Reference) []Proposal {
	out := []Proposal{}
	for _, f := range Fields(kind) {
		p := Proposal{Field: f}
		p.Current, p.CurrentPresent = Current(section, loc, f)
		value, reason := derive(f, ref)
		switch {
		case value == nil:
			p.Status, p.Reason = StatusUnavailable, reason
		case !p.CurrentPresent:
			p.Status, p.Proposed = StatusMissing, value
		case Equal(f, p.Current, value):
			p.Status, p.Proposed = StatusEqual, value
		default:
			p.Status, p.Proposed = StatusDiffers, value
		}
		out = append(out, p)
	}
	return out
}

func derive(f Field, ref Reference) (any, string) {
	switch f {
	case FieldContext:
		if ref.ContextLimit == nil || *ref.ContextLimit <= 0 || *ref.ContextLimit > 100_000_000 {
			return nil, "models.dev lists no usable context limit"
		}
		return *ref.ContextLimit, ""
	case FieldDisplayName:
		if ref.Name == nil {
			return nil, "models.dev lists no name"
		}
		s := strings.TrimSpace(*ref.Name)
		if s == "" || len(s) > 256 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return nil, "models.dev name is not usable as a display name"
		}
		return s, ""
	case FieldInputModalities:
		return modalities(ref.InputModalities)
	case FieldOutputModalities:
		return modalities(ref.OutputModalities)
	case FieldThinkingLevels:
		if ref.Reasoning == nil {
			return nil, "models.dev does not state reasoning support"
		}
		if !*ref.Reasoning {
			return nil, "models.dev lists no reasoning; thinking settings are left unchanged"
		}
		if len(ref.ReasoningKinds) != 1 || ref.ReasoningKinds[0] != "effort" || len(ref.EffortValues) == 0 {
			return nil, "models.dev has no single effort option; budgets are not converted to levels"
		}
		out := []any{}
		seen := map[string]bool{}
		for _, v := range ref.EffortValues {
			v = strings.ToLower(strings.TrimSpace(v))
			if !levelAllowlist[v] {
				return nil, "models.dev effort value " + quote(v) + " is not a CPA thinking level"
			}
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
		return out, ""
	case FieldThinkingMin:
		return budget(ref, ref.BudgetMin)
	case FieldThinkingMax:
		return budget(ref, ref.BudgetMax)
	case FieldThinkingZero, FieldThinkingDynamic:
		return nil, "not stated by models.dev"
	}
	return nil, "not supported"
}

// budget returns one bound of a single budget reasoning option. models.dev
// names the kind "budget_tokens"; "budget" is accepted as well.
func budget(ref Reference, v *int64) (any, string) {
	if len(ref.ReasoningKinds) != 1 || (ref.ReasoningKinds[0] != "budget" && ref.ReasoningKinds[0] != "budget_tokens") {
		return nil, "models.dev has no single budget option"
	}
	if v == nil || *v < 0 || *v > 10_000_000 {
		return nil, "models.dev lists no usable budget bound"
	}
	if ref.BudgetMin != nil && ref.BudgetMax != nil && *ref.BudgetMin > *ref.BudgetMax {
		return nil, "models.dev budget minimum exceeds its maximum"
	}
	return *v, ""
}

func modalities(values []string) (any, string) {
	if len(values) == 0 {
		return nil, "models.dev lists no modalities"
	}
	out := []any{}
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if !modalityAllowlist[v] {
			return nil, "models.dev modality " + quote(v) + " has no established CPA meaning"
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, ""
}

func quote(s string) string {
	if len(s) > 32 {
		s = s[:32]
	}
	return "\"" + s + "\""
}
