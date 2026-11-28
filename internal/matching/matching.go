// Package matching associates an inventory model ID with models.dev reference
// entries. It performs no network access and never invents an association:
// only an exact model ID (or, as a reported fallback, the same ID up to letter
// case) at exactly one first-party provider counts as a match. Every other association is reported as a candidate together with the
// rule that produced it, or as ambiguous, and is never auto-selected.
package matching

import (
	"sort"
	"strings"

	"cpa-model-inspector/internal/reference"
)

type Status string

const (
	Exact     Status = "exact"
	Ambiguous Status = "ambiguous"
	Candidate Status = "candidate"
	NotFound  Status = "not_found"
)

// Rule names how an association was found. It is always reported.
type Rule string

const (
	RuleFirstParty    Rule = "exact_first_party" // exact ID at exactly one first-party provider
	RuleProviderHint  Rule = "provider_hint"     // exact ID at several first parties, narrowed by the CPA provider
	RuleStripPrefix   Rule = "strip_prefix"      // part after the first "/" matched a first party
	RuleStripSuffix   Rule = "strip_suffix"      // ID without a listed suffix matched a first party
	RuleNonFirstParty Rule = "non_first_party"   // exact ID only at third-party hosts/gateways
	// RuleCaseInsensitive: the ID differs only in letter case at exactly one first party.
	RuleCaseInsensitive Rule = "exact_case_insensitive"
)

// MaxCandidates bounds the response size per model.
const MaxCandidates = 16

type Ref struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Rule       Rule   `json:"rule"`
}

type Result struct {
	Status     Status `json:"status"`
	Match      *Ref   `json:"match,omitempty"` // set only for Exact
	Candidates []Ref  `json:"candidates"`
}

type Options struct {
	// FirstParty lists models.dev provider IDs that publish their own models.
	FirstParty []string
	// ProviderHints maps a CPA provider ID to preferred first-party IDs. A hint
	// only breaks a tie between first parties that list the exact same ID.
	ProviderHints map[string][]string
	// Suffixes are stripped one at a time to produce candidates, never matches.
	Suffixes []string
}

// DefaultOptions returns provider IDs verified against https://models.dev/api.json
// on 2026-11-27. Some first parties also host other vendors' models (alibaba
// lists kimi-k3 and glm-5.2); such overlaps stay ambiguous without a hint.
func DefaultOptions() Options {
	return Options{
		FirstParty: []string{"anthropic", "openai", "google", "xai", "mistral", "deepseek", "moonshotai", "alibaba", "zai", "minimax", "cohere", "meta"},
		ProviderHints: map[string][]string{
			"claude":     {"anthropic"},
			"codex":      {"openai"},
			"gemini":     {"google"},
			"gemini-cli": {"google"},
			"aistudio":   {"google"},
			"vertex":     {"google"},
			"xai":        {"xai"},
			"kimi":       {"moonshotai"},
		},
		Suffixes: []string{"-thinking"},
	}
}

// Match folds letter case only as a fallback (reported as its own rule); it
// never trims, resolves aliases or compares versions.
func Match(doc *reference.Document, cpaProvider, modelID string, opts Options) Result {
	empty := Result{Status: NotFound, Candidates: []Ref{}}
	if doc == nil || modelID == "" {
		return empty
	}
	firstParty := map[string]bool{}
	for _, id := range opts.FirstParty {
		firstParty[id] = true
	}

	fp, third := split(doc.Occurrences(modelID), firstParty)
	switch {
	case len(fp) == 1:
		return Result{Status: Exact, Match: &Ref{fp[0], modelID, RuleFirstParty}, Candidates: []Ref{}}
	case len(fp) > 1:
		var hinted []string
		for _, h := range opts.ProviderHints[cpaProvider] {
			for _, p := range fp {
				if p == h {
					hinted = append(hinted, p)
				}
			}
		}
		if len(hinted) == 1 {
			return Result{Status: Exact, Match: &Ref{hinted[0], modelID, RuleProviderHint}, Candidates: []Ref{}}
		}
		refs := make([]Ref, 0, len(fp))
		for _, p := range fp {
			refs = append(refs, Ref{p, modelID, RuleFirstParty})
		}
		return Result{Status: Ambiguous, Candidates: bound(refs)}
	}

	// Same ID up to letter case: one first-party hit counts, several stay ambiguous.
	var folded []Ref
	for p, ids := range doc.FoldedOccurrences(modelID) {
		if firstParty[p] {
			for _, id := range ids {
				folded = append(folded, Ref{p, id, RuleCaseInsensitive})
			}
		}
	}
	sort.Slice(folded, func(i, j int) bool {
		return folded[i].ProviderID+"\x00"+folded[i].ModelID < folded[j].ProviderID+"\x00"+folded[j].ModelID
	})
	if len(folded) == 1 {
		return Result{Status: Exact, Match: &folded[0], Candidates: []Ref{}}
	}
	if len(folded) > 1 {
		return Result{Status: Ambiguous, Candidates: bound(folded)}
	}

	var refs []Ref
	add := func(id string, rule Rule) {
		ps, _ := split(doc.Occurrences(id), firstParty)
		for _, p := range ps {
			refs = append(refs, Ref{p, id, rule})
		}
	}
	if i := strings.Index(modelID, "/"); i >= 0 && i+1 < len(modelID) {
		add(modelID[i+1:], RuleStripPrefix)
	}
	for _, s := range opts.Suffixes {
		if s != "" && strings.HasSuffix(modelID, s) && len(modelID) > len(s) {
			add(strings.TrimSuffix(modelID, s), RuleStripSuffix)
		}
	}
	for _, p := range third {
		refs = append(refs, Ref{p, modelID, RuleNonFirstParty})
	}
	if len(refs) == 0 {
		return empty
	}
	return Result{Status: Candidate, Candidates: bound(dedupe(refs))}
}

func split(occ []reference.ProviderInfo, firstParty map[string]bool) (fp, third []string) {
	for _, p := range occ {
		if firstParty[p.ID] {
			fp = append(fp, p.ID)
		} else {
			third = append(third, p.ID)
		}
	}
	sort.Strings(fp)
	sort.Strings(third)
	return fp, third
}

func dedupe(refs []Ref) []Ref {
	seen := map[[2]string]bool{}
	out := refs[:0]
	for _, r := range refs {
		k := [2]string{r.ProviderID, r.ModelID}
		if !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out
}

func bound(refs []Ref) []Ref {
	if len(refs) > MaxCandidates {
		return refs[:MaxCandidates]
	}
	return refs
}
