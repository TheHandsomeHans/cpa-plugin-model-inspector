package matching

import (
	"reflect"
	"strings"
	"testing"

	"cpa-model-inspector/internal/reference"
)

// Synthetic document; provider and model IDs are not real reference data.
const doc = `{
 "vendor-a": {"id": "vendor-a", "name": "Vendor A", "models": {
   "alpha-1": {"id": "alpha-1", "name": "Alpha 1"},
   "shared-1": {"id": "shared-1", "name": "Shared 1"},
   "Case-1": {"id": "Case-1", "name": "Case 1"}
 }},
 "vendor-b": {"id": "vendor-b", "name": "Vendor B", "models": {
   "beta-1": {"id": "beta-1", "name": "Beta 1"},
   "shared-1": {"id": "shared-1", "name": "Shared 1 hosted"}
 }},
 "gateway": {"id": "gateway", "name": "Gateway", "models": {
   "alpha-1": {"id": "alpha-1", "name": "Alpha 1 via gateway"},
   "hosted-only": {"id": "hosted-only", "name": "Hosted only"},
   "vendor-a/alpha-1": {"id": "vendor-a/alpha-1", "name": "Prefixed"}
 }}
}`

func setup(t *testing.T) (*reference.Document, Options) {
	t.Helper()
	d, err := reference.Parse(strings.NewReader(doc), reference.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d, Options{
		FirstParty:    []string{"vendor-a", "vendor-b"},
		ProviderHints: map[string][]string{"cpa-b": {"vendor-b"}},
		Suffixes:      []string{"-thinking"},
	}
}

func TestMatch(t *testing.T) {
	d, opts := setup(t)
	cases := []struct {
		name, provider, model string
		want                  Result
	}{
		{"exact at one first party ignores gateway copy", "any", "alpha-1",
			Result{Status: Exact, Match: &Ref{"vendor-a", "alpha-1", RuleFirstParty}, Candidates: []Ref{}}},
		{"several first parties without hint stay ambiguous", "any", "shared-1",
			Result{Status: Ambiguous, Candidates: []Ref{{"vendor-a", "shared-1", RuleFirstParty}, {"vendor-b", "shared-1", RuleFirstParty}}}},
		{"hint breaks first-party tie", "cpa-b", "shared-1",
			Result{Status: Exact, Match: &Ref{"vendor-b", "shared-1", RuleProviderHint}, Candidates: []Ref{}}},
		{"prefix is only a candidate", "any", "myprefix/beta-1",
			Result{Status: Candidate, Candidates: []Ref{{"vendor-b", "beta-1", RuleStripPrefix}}}},
		{"suffix is only a candidate", "any", "beta-1-thinking",
			Result{Status: Candidate, Candidates: []Ref{{"vendor-b", "beta-1", RuleStripSuffix}}}},
		{"third-party only is a candidate", "any", "hosted-only",
			Result{Status: Candidate, Candidates: []Ref{{"gateway", "hosted-only", RuleNonFirstParty}}}},
		{"prefixed gateway ID and stripped first party both offered", "any", "vendor-a/alpha-1",
			Result{Status: Candidate, Candidates: []Ref{{"vendor-a", "alpha-1", RuleStripPrefix}, {"gateway", "vendor-a/alpha-1", RuleNonFirstParty}}}},
		{"case-insensitive single first party matches with its rule", "any", "case-1",
			Result{Status: Exact, Match: &Ref{"vendor-a", "Case-1", RuleCaseInsensitive}, Candidates: []Ref{}}},
		{"case-insensitive at several first parties stays ambiguous", "any", "SHARED-1",
			Result{Status: Ambiguous, Candidates: []Ref{{"vendor-a", "shared-1", RuleCaseInsensitive}, {"vendor-b", "shared-1", RuleCaseInsensitive}}}},
		{"case-insensitive third-party copy is no match", "any", "HOSTED-ONLY", Result{Status: NotFound, Candidates: []Ref{}}},
		{"no trimming", "any", " alpha-1", Result{Status: NotFound, Candidates: []Ref{}}},
		{"unknown", "any", "nothing", Result{Status: NotFound, Candidates: []Ref{}}},
		{"empty", "any", "", Result{Status: NotFound, Candidates: []Ref{}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Match(d, c.provider, c.model, opts); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestNilDocumentIsNotFound(t *testing.T) {
	if got := Match(nil, "x", "alpha-1", DefaultOptions()); got.Status != NotFound || got.Candidates == nil {
		t.Fatalf("got %+v", got)
	}
}

func TestHintNeverOverridesSingleFirstParty(t *testing.T) {
	d, opts := setup(t)
	// cpa-b prefers vendor-b, but alpha-1 exists only at vendor-a.
	if got := Match(d, "cpa-b", "alpha-1", opts); got.Status != Exact || got.Match.ProviderID != "vendor-a" {
		t.Fatalf("got %+v", got)
	}
}

func TestCandidatesBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < MaxCandidates+5; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		id := "gw" + string(rune('a'+i))
		b.WriteString(`"` + id + `":{"id":"` + id + `","name":"G","models":{"m":{"id":"m","name":"M"}}}`)
	}
	b.WriteString("}")
	d, err := reference.Parse(strings.NewReader(b.String()), reference.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := Match(d, "x", "m", Options{}); got.Status != Candidate || len(got.Candidates) != MaxCandidates {
		t.Fatalf("got %d candidates", len(got.Candidates))
	}
}

func TestDefaultHintsReferToFirstParties(t *testing.T) {
	opts := DefaultOptions()
	fp := map[string]bool{}
	for _, p := range opts.FirstParty {
		fp[p] = true
	}
	for cpa, hints := range opts.ProviderHints {
		for _, h := range hints {
			if !fp[h] {
				t.Fatalf("hint %s -> %s is not a first party", cpa, h)
			}
		}
	}
}
