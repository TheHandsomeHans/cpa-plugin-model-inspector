package catalog

import (
	"reflect"
	"time"
)

// Recommendation is a proposal, not permission to write. AutoApplicable is
// only a prerequisite for a separate preview, confirmation and safe apply.
type Recommendation[T any] struct {
	Value          T
	HasValue       bool
	State          State
	Evidence       Provenance
	Reason         string
	Uncertainty    string
	Warnings       []string
	AutoApplicable bool
}

type Options struct {
	Now         time.Time
	CoreVersion string
	Locked      bool
	// LocalAbsentVerified distinguishes an inspected absent override from an
	// unknown local value. Never set it when local configuration was unreadable.
	LocalAbsentVerified bool
	// SemanticMappingVerified is required for lists: the adapter has established
	// that every item has the same meaning in the target schema.
	SemanticMappingVerified bool
	// NegativeReasoningVerified confirms the core version's explicit negative
	// representation; an absent or empty thinking config is not sufficient.
	NegativeReasoningVerified bool
	ManufacturerMatch         ManufacturerMatch
}

func sourceRank(s SourceKind) int {
	switch s {
	case SourceAccess:
		return 4
	case SourceProvider:
		return 3
	case SourceManufacturer:
		return 2
	case SourceReference:
		return 1
	}
	return 0
}

func evidenceOK[T any](v Value[T], id Identity, opts Options) bool {
	p := v.Provenance
	if v.State != Known || !ExactMatch(id, p.ModelIdentity) || p.validate(opts.Now) != nil || p.Confidence != ConfidenceHigh {
		return false
	}
	switch p.Source {
	case SourceAccess:
		return p.Scope == ScopeAccount
	case SourceProvider:
		return p.Scope == ScopeAccount || p.Scope == ScopeProvider
	case SourceManufacturer, SourceReference:
		return p.Scope == ScopeModel && opts.ManufacturerMatch.Matches(id, p.ManufacturerID)
	default:
		return false
	}
}

func recommend[T any](id Identity, field Field, views Views[T], writable Writeability, opts Options, reduction func(T, T) bool) Recommendation[T] {
	r := Recommendation[T]{State: Unknown, Reason: "Kein ausreichend belegter Wert.", Uncertainty: "Zugang, Quelle und Schema müssen nachgewiesen sein."}
	if opts.Now.IsZero() || !id.Complete() {
		r.Reason = "Zeitpunkt oder Zugangsidentität fehlt."
		return r
	}
	// A source in the wrong view is never promoted into independent evidence.
	groups := []struct {
		values  []Value[T]
		allowed map[SourceKind]bool
	}{
		{views.ProviderAccount, map[SourceKind]bool{SourceAccess: true, SourceProvider: true}},
		{views.Manufacturer, map[SourceKind]bool{SourceManufacturer: true}},
		{views.References, map[SourceKind]bool{SourceReference: true}},
	}
	best := 0
	var chosen Value[T]
	tiedConflict := false
	for _, group := range groups {
		for _, v := range group.values {
			// An explicit adverse state is not ignored in favour of another source.
			if v.State != Known || !group.allowed[v.Provenance.Source] || !evidenceOK(v, id, opts) {
				r.Reason = "Mindestens ein Beleg ist unbekannt, veraltet, nicht zugeordnet oder unzureichend verifiziert."
				if v.State == Conflict {
					r.State = Conflict
				} else if v.State == Stale {
					r.State = Stale
				}
				return r
			}
			rank := sourceRank(v.Provenance.Source)
			if rank > best {
				best, chosen, tiedConflict = rank, v, false
			} else if rank == best && !reflect.DeepEqual(chosen.Value, v.Value) {
				tiedConflict = true
			}
		}
	}
	if best == 0 {
		return r
	}
	if tiedConflict {
		r.State, r.Reason = Conflict, "Gleichrangige Belege widersprechen sich."
		return r
	}
	// Avoid recommending non-positive token limits and inverted/invalid data.
	if field == FieldContext || field == FieldMaxInput || field == FieldMaxOutput {
		n, ok := any(chosen.Value).(int64)
		if !ok || n <= 0 {
			r.Reason = "Ungültiges Tokenlimit."
			return r
		}
	}
	r.Value, r.HasValue, r.State, r.Evidence = chosen.Value, true, Known, chosen.Provenance
	r.Reason = "Höchstpriorisierter eindeutig zugeordneter Beleg."
	r.Uncertainty = "Die Quellenangabe belegt keine zusätzlichen Account-, Tarif- oder Protokollrechte."
	if views.Local.State == Known {
		if !ExactMatch(id, views.Local.Provenance.ModelIdentity) || views.Local.Provenance.Source != SourceLocal || (views.Local.Provenance.Scope != ScopeRoute && views.Local.Provenance.Scope != ScopeAccount) || views.Local.Provenance.Confidence != ConfidenceHigh || views.Local.Provenance.validate(opts.Now) != nil {
			r.State, r.Reason = Unknown, "Lokaler Wert ist nicht verlässlich zugeordnet."
			return r
		}
		if reduction != nil && reduction(views.Local.Value, chosen.Value) {
			r.Warnings = append(r.Warnings, "Eine Reduktion kann bestehende Agent-Workflows beeinträchtigen.")
			// A gateway token limit above an official value is a conflict, not an
			// instruction to overwrite it automatically.
			if field == FieldContext || field == FieldMaxInput || field == FieldMaxOutput {
				r.State, r.Reason = Conflict, "Gateway-Limit liegt über dem belegten Limit; Version und Implementierung prüfen."
				return r
			}
		}
	} else if (views.Local.State != Unknown && views.Local.State != "") || !opts.LocalAbsentVerified {
		r.Reason = "Lokaler Override ist nicht sicher als fehlend oder bekannt nachgewiesen."
		return r
	}
	if opts.Locked {
		r.Reason = "Manueller Override ist gesperrt."
		return r
	}
	if !writable.Verified || !writable.Writable || writable.Field != field || writable.Channel != id.Channel || opts.CoreVersion == "" || writable.CoreVersion != opts.CoreVersion || writable.Method == "" {
		r.Reason = "Schreibbarkeit für Feld, Channel und Core-Version ist nicht nachgewiesen."
		return r
	}
	r.AutoApplicable = true
	return r
}

// RecommendLimit compares only the selected semantic limit; context, input and
// output are never substituted for each other.
func RecommendLimit(m Metadata, field Field, opts Options) Recommendation[int64] {
	var views Views[int64]
	switch field {
	case FieldContext:
		views = m.ContextWindow
	case FieldMaxInput:
		views = m.MaxInputTokens
	case FieldMaxOutput:
		views = m.MaxOutputTokens
	default:
		return Recommendation[int64]{State: NotApplicable, Reason: "Kein unterstütztes Tokenlimit."}
	}
	return recommend(m.Identity, field, views, m.Writeability[field], opts, func(old, proposed int64) bool { return proposed < old })
}

// RecommendCapability handles independent boolean capabilities. Protocol
// support must be established by adapters for the identity's exact protocol.
func RecommendCapability(m Metadata, field Field, opts Options) Recommendation[bool] {
	var views Views[bool]
	switch field {
	case FieldReasoning:
		views = m.ReasoningSupported
	case FieldToolCalling:
		views = m.ToolCalling
	case FieldParallelTools:
		views = m.ParallelToolCalling
	case FieldStructuredOutput:
		views = m.StructuredOutput
	default:
		return Recommendation[bool]{State: NotApplicable, Reason: "Keine unterstützte Capability."}
	}
	r := recommend(m.Identity, field, views, m.Writeability[field], opts, func(old, proposed bool) bool { return old && !proposed })
	if field == FieldReasoning && r.HasValue && !r.Value && !opts.NegativeReasoningVerified {
		r.AutoApplicable = false
		r.Reason = "Explizite Negativdarstellung für Reasoning ist nicht nachgewiesen."
	}
	return r
}

// RecommendList never derives effort levels from a default, a budget or a
// modality from the opposite direction. Mapping must be explicitly verified.
func RecommendList(m Metadata, field Field, opts Options) Recommendation[[]string] {
	var views Views[[]string]
	switch field {
	case FieldEffortLevels:
		views = m.EffortLevels
	case FieldInputModalities:
		views = m.InputModalities
	case FieldOutputModalities:
		views = m.OutputModalities
	case FieldProtocols:
		views = m.Protocols
	case FieldEndpoints:
		views = m.Endpoints
	default:
		return Recommendation[[]string]{State: NotApplicable, Reason: "Keine unterstützte Liste."}
	}
	if !opts.SemanticMappingVerified {
		return Recommendation[[]string]{State: Unknown, Reason: "Zuordnung zur Zielsemantik ist nicht nachgewiesen."}
	}
	if field == FieldEffortLevels {
		// Evaluate all supplied access evidence, including contradictory or stale
		// entries, instead of accepting the first true value.
		reasoning := recommend(m.Identity, FieldReasoning, Views[bool]{ProviderAccount: m.ReasoningSupported.ProviderAccount}, Writeability{}, Options{Now: opts.Now, LocalAbsentVerified: true}, nil)
		if !reasoning.HasValue || reasoning.State != Known || !reasoning.Value {
			return Recommendation[[]string]{State: Unknown, Reason: "Reasoning-Capability ist für diesen Zugang nicht explizit und widerspruchsfrei belegt."}
		}
	}
	r := recommend(m.Identity, field, views, m.Writeability[field], opts, nil)
	// Never expose a shared slice that a caller could mutate into a new proposal.
	if r.HasValue {
		r.Value = append([]string{}, r.Value...)
	}
	if field == FieldEffortLevels && r.HasValue && len(r.Value) == 0 {
		r.AutoApplicable = false
		r.Reason = "Leere Effort-Liste hat keine nachgewiesene Negativsemantik."
	}
	if field == FieldEffortLevels && m.EffortLevels.Local.State == Known && r.HasValue {
		for _, old := range m.EffortLevels.Local.Value {
			found := false
			for _, proposed := range r.Value {
				if old == proposed {
					found = true
					break
				}
			}
			if !found {
				r.Warnings = append(r.Warnings, "Reduzierte Thinking-Level können bestehende Agent-Workflows beeinträchtigen.")
				break
			}
		}
	}
	return r
}
