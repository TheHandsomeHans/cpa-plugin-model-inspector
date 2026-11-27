package reference

import "time"

// Optional distinguishes an explicitly present value from an absent one.
// Present is the only presence signal; false, 0 and an empty list are valid
// present values and must never be treated as missing.
type Optional[T any] struct {
	Present bool
	Value   T
}

func present[T any](v T) Optional[T] { return Optional[T]{Present: true, Value: v} }

// Source describes where the parsed document came from. SHA256 pins the exact
// bytes so that displayed reference data can be traced to one snapshot.
type Source struct {
	Origin      string
	RetrievedAt time.Time // zero means the retrieval time was not supplied
	SHA256      string
	Bytes       int
}

// ProviderInfo is the non-model part of a provider entry.
type ProviderInfo struct {
	ID         string
	Name       Optional[string]
	ModelCount int
}

// ReasoningOption is one literal entry of a model's reasoning_options array.
// Kind is the raw schema value ("effort", "budget_tokens", "toggle" observed).
// Values is an explicit allowed-value list; it is never derived from a default.
// Min and Max are only meaningful for budget-based kinds and are not converted
// into effort levels.
type ReasoningOption struct {
	Kind   string
	Values Optional[[]string]
	Min    Optional[int64]
	Max    Optional[int64]
}

// Model holds only schema-proven facts for one provider-bound model entry.
// Every boolean and number is wrapped in Optional so that an explicit false or
// 0 remains distinguishable from an absent field.
type Model struct {
	ProviderID string
	ID         string

	Name       Optional[string]
	Family     Optional[string]
	Type       Optional[string] // e.g. chat, embedding, image, transcription
	Status     Optional[string] // e.g. deprecated, beta, alpha
	Attachment Optional[bool]   // literal models.dev "attachment" flag

	Reasoning        Optional[bool]
	ReasoningOptions Optional[[]ReasoningOption]
	ToolCall         Optional[bool]
	StructuredOutput Optional[bool]
	Temperature      Optional[bool]

	InputModalities  Optional[[]string]
	OutputModalities Optional[[]string]

	ContextLimit Optional[int64]
	InputLimit   Optional[int64]
	OutputLimit  Optional[int64]

	ReleaseDate Optional[string]
	LastUpdated Optional[string]
	// CanonicalModelID is display data only. It is never used for matching.
	CanonicalModelID Optional[string]
}

func (m Model) clone() Model {
	m.InputModalities = cloneOptionalSlice(m.InputModalities)
	m.OutputModalities = cloneOptionalSlice(m.OutputModalities)
	if m.ReasoningOptions.Present {
		opts := make([]ReasoningOption, len(m.ReasoningOptions.Value))
		for i, o := range m.ReasoningOptions.Value {
			o.Values = cloneOptionalSlice(o.Values)
			opts[i] = o
		}
		m.ReasoningOptions = present(opts)
	}
	return m
}

func cloneOptionalSlice[T any](o Optional[[]T]) Optional[[]T] {
	if !o.Present {
		return Optional[[]T]{}
	}
	out := make([]T, len(o.Value))
	copy(out, o.Value)
	return present(out)
}
