// Package catalog models normalized, non-secret model metadata and conservative
// comparisons. Adapters are responsible for establishing the evidence they supply.
package catalog

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type State string

const (
	Known         State = "known"
	Unknown       State = "unknown"
	Unsupported   State = "unsupported"
	NotApplicable State = "not_applicable"
	Conflict      State = "conflict"
	Stale         State = "stale"
	ReadOnly      State = "read_only"
)

type SourceKind string

const (
	SourceLocal        SourceKind = "local_config"
	SourceRuntime      SourceKind = "runtime"
	SourceDefault      SourceKind = "cpa_default"
	SourceImport       SourceKind = "cpa_import"
	SourceAccess       SourceKind = "access_capability"
	SourceProvider     SourceKind = "provider_documentation"
	SourceManufacturer SourceKind = "manufacturer"
	SourceReference    SourceKind = "reference"
)

type Scope string

const (
	ScopeAccount  Scope = "account"
	ScopeProvider Scope = "provider"
	ScopeModel    Scope = "model"
	ScopeRoute    Scope = "route"
)

type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

// Identity identifies an access route, not just a model name. CredentialID is
// a non-sensitive stable pseudonym supplied by the inventory, never a token.
type Identity struct {
	Provider        string
	Channel         string
	AuthKind        string
	CredentialID    string
	UpstreamModelID string
	RouteAlias      string
	Prefix          string
	RoutingTarget   string
	Protocol        string
}

// Complete requires an account-specific identity and an actual routing target.
// Empty aliases and prefixes are valid and compare exactly.
func (i Identity) Complete() bool {
	return i.Provider != "" && i.Channel != "" && i.AuthKind != "" && i.CredentialID != "" && i.UpstreamModelID != "" && i.RoutingTarget != "" && i.Protocol != ""
}

// ExactMatch never folds case, resolves aliases or infers version equivalence.
func ExactMatch(a, b Identity) bool { return a.Complete() && b.Complete() && a == b }

// ManufacturerMatch requires an independently verified association to an exact,
// versioned manufacturer ID. An alias or unversioned ID is not evidence.
type ManufacturerMatch struct {
	Access         Identity
	ManufacturerID string
	Verified       bool
	Versioned      bool
}

func (m ManufacturerMatch) Matches(access Identity, manufacturerID string) bool {
	return m.Verified && m.Versioned && manufacturerID != "" && m.ManufacturerID == manufacturerID && ExactMatch(m.Access, access)
}

// Provenance deliberately has no raw payload, headers, credentials or tokens.
// Origin must be a sanitized HTTP(S) URL without userinfo, query or fragment,
// or a non-sensitive local identifier. Do not put secrets in any string field.
type Provenance struct {
	Source        SourceKind
	Origin        string
	RetrievedAt   time.Time
	ModelIdentity Identity
	// ManufacturerID is the exact versioned ID for model-scoped evidence.
	ManufacturerID    string
	Scope             Scope
	Confidence        Confidence
	NormalizationRule string
	RawFieldPath      string
	ExpiresAt         time.Time
}

func (p Provenance) validate(now time.Time) error {
	switch p.Source {
	case SourceLocal, SourceRuntime, SourceDefault, SourceImport, SourceAccess, SourceProvider, SourceManufacturer, SourceReference:
	default:
		return fmt.Errorf("unknown source kind")
	}
	switch p.Scope {
	case ScopeAccount, ScopeProvider, ScopeModel, ScopeRoute:
	default:
		return fmt.Errorf("unknown scope")
	}
	switch p.Confidence {
	case ConfidenceHigh, ConfidenceMedium, ConfidenceLow:
	default:
		return fmt.Errorf("unknown confidence")
	}
	if p.Origin == "" || p.NormalizationRule == "" || p.RetrievedAt.IsZero() || p.RetrievedAt.After(now) {
		return fmt.Errorf("incomplete provenance")
	}
	if strings.ContainsAny(p.Origin, "\r\n\t") {
		return fmt.Errorf("invalid origin")
	}
	// A colon in an origin must denote an HTTP(S) URL, not a credential-bearing
	// URI or platform path; adapters may use opaque local labels without a colon.
	if strings.Contains(p.Origin, ":") {
		u, err := url.Parse(p.Origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf("unsafe origin")
		}
	} else if strings.ContainsAny(p.Origin, "?#@") {
		return fmt.Errorf("unsafe origin")
	}
	if !p.ExpiresAt.IsZero() && (!p.ExpiresAt.After(p.RetrievedAt) || !now.Before(p.ExpiresAt)) {
		return fmt.Errorf("expired provenance")
	}
	if p.Source == SourceAccess && p.Scope != ScopeAccount {
		return fmt.Errorf("access evidence must be account scoped")
	}
	return nil
}

// Value uses State rather than a zero value to indicate presence: false, 0 and
// an explicitly known empty list remain distinct from unknown.
type Value[T any] struct {
	Value      T
	State      State
	Provenance Provenance
}

// Views keeps local, effective, default, import, provider/account and
// manufacturer values independent. Additional evidence may contain references.
type Views[T any] struct {
	Local           Value[T]
	Effective       Value[T]
	Default         Value[T]
	Import          Value[T]
	ProviderAccount []Value[T]
	Manufacturer    []Value[T]
	References      []Value[T]
}

// Writeability is specific to a field, target channel and core version. Its
// existence alone is not evidence that a field is supported.
type Writeability struct {
	Field       Field
	Channel     string
	CoreVersion string
	Writable    bool
	Verified    bool
	Method      string
	Reason      string
}

type Field string

const (
	FieldContext           Field = "context_window"
	FieldMaxInput          Field = "max_input_tokens"
	FieldMaxOutput         Field = "max_output_tokens"
	FieldReasoning         Field = "reasoning_supported"
	FieldEffortLevels      Field = "effort_levels"
	FieldDefaultEffort     Field = "default_effort"
	FieldBudgetMin         Field = "budget_min"
	FieldBudgetMax         Field = "budget_max"
	FieldZeroAllowed       Field = "zero_allowed"
	FieldDynamicAllowed    Field = "dynamic_allowed"
	FieldInputModalities   Field = "input_modalities"
	FieldOutputModalities  Field = "output_modalities"
	FieldToolCalling       Field = "tool_calling"
	FieldParallelTools     Field = "parallel_tool_calling"
	FieldStructuredOutput  Field = "structured_output"
	FieldProtocols         Field = "protocols"
	FieldEndpoints         Field = "endpoints"
	FieldStreaming         Field = "streaming"
	FieldPromptCaching     Field = "prompt_caching"
	FieldStatus            Field = "status"
	FieldInputPrice        Field = "input_price"
	FieldOutputPrice       Field = "output_price"
	FieldCachePrice        Field = "cache_price"
	FieldCurrency          Field = "currency"
	FieldBillingUnit       Field = "billing_unit"
	FieldTariff            Field = "tariff"
	FieldTemperature       Field = "temperature"
	FieldTopP              Field = "top_p"
	FieldMaxTokenParameter Field = "max_token_parameter"
	FieldRequestParameters Field = "request_parameters"
	FieldDisplayName       Field = "display_name"
	FieldManufacturer      Field = "manufacturer"
	FieldReleaseDate       Field = "release_date"
	FieldModelVersion      Field = "model_version"
)

// NumericParameter keeps parameter availability, bounds and default distinct.
type NumericParameter struct {
	Available Views[bool]
	Minimum   Views[float64]
	Maximum   Views[float64]
	Default   Views[float64]
}

// Metadata separates semantic quantities and input/output capabilities. Values
// not listed as dedicated members can be stored in the typed extension maps.
type Metadata struct {
	Identity            Identity
	ContextWindow       Views[int64]
	MaxInputTokens      Views[int64]
	MaxOutputTokens     Views[int64]
	ReasoningSupported  Views[bool]
	EffortLevels        Views[[]string]
	DefaultEffort       Views[string]
	BudgetMin           Views[int64]
	BudgetMax           Views[int64]
	ZeroAllowed         Views[bool]
	DynamicAllowed      Views[bool]
	InputModalities     Views[[]string]
	OutputModalities    Views[[]string]
	ToolCalling         Views[bool]
	ParallelToolCalling Views[bool]
	StructuredOutput    Views[bool]
	Protocols           Views[[]string]
	Endpoints           Views[[]string]
	Temperature         NumericParameter
	TopP                NumericParameter
	Text                map[Field]Views[string]
	Numbers             map[Field]Views[float64]
	Flags               map[Field]Views[bool]
	Lists               map[Field]Views[[]string]
	Writeability        map[Field]Writeability
}
