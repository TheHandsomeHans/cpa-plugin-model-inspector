package reference

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const minimalDoc = `{"p":{"id":"p","name":"P","models":{"m":{"id":"m","name":"M","modalities":{"input":["text"],"output":["text"]},"limit":{"context":1,"output":1}}}}}`

func TestParseRejectsBrokenInput(t *testing.T) {
	cases := []struct {
		name string
		body string
		want error
	}{
		{"empty", "", ErrInvalidJSON},
		{"whitespace", "  \n\t ", ErrInvalidJSON},
		{"truncated", `{"p":`, ErrInvalidJSON},
		// Well-formed JSON with the wrong root shape is a document error, not a
		// syntax error.
		{"array root", `[]`, ErrInvalidDocument},
		{"string root", `"x"`, ErrInvalidDocument},
		{"null root", `null`, ErrInvalidDocument},
		{"trailing data", minimalDoc + `{}`, ErrInvalidJSON},
		{"trailing garbage", minimalDoc + ` x`, ErrInvalidJSON},
		{"no providers", `{}`, ErrInvalidDocument},
		{"empty provider id", `{"":{"id":"","models":{}}}`, ErrInvalidDocument},
		{"missing models", `{"p":{"id":"p"}}`, ErrInvalidDocument},
		{"provider id mismatch", `{"p":{"id":"q","models":{}}}`, ErrAmbiguousDocument},
		{"model id missing", `{"p":{"models":{"m":{"name":"M"}}}}`, ErrInvalidDocument},
		{"model id mismatch", `{"p":{"models":{"m":{"id":"n"}}}}`, ErrAmbiguousDocument},
		{"empty model id", `{"p":{"models":{"":{"id":""}}}}`, ErrInvalidDocument},
		{"duplicate provider key", `{"p":{"models":{}},"p":{"models":{}}}`, ErrAmbiguousDocument},
		{"duplicate model key", `{"p":{"models":{"m":{"id":"m"},"m":{"id":"m"}}}}`, ErrAmbiguousDocument},
		{"bool as string", `{"p":{"models":{"m":{"id":"m","tool_call":"true"}}}}`, ErrInvalidDocument},
		{"string as bool", `{"p":{"models":{"m":{"id":"m","attachment":1}}}}`, ErrInvalidDocument},
		{"float limit", `{"p":{"models":{"m":{"id":"m","limit":{"context":1.5}}}}}`, ErrInvalidDocument},
		{"string limit", `{"p":{"models":{"m":{"id":"m","limit":{"context":"1000"}}}}}`, ErrInvalidDocument},
		{"negative limit", `{"p":{"models":{"m":{"id":"m","limit":{"output":-1}}}}}`, ErrInvalidDocument},
		{"limit as array", `{"p":{"models":{"m":{"id":"m","limit":[]}}}}`, ErrInvalidDocument},
		{"modalities as string", `{"p":{"models":{"m":{"id":"m","modalities":"text"}}}}`, ErrInvalidDocument},
		{"modality item not string", `{"p":{"models":{"m":{"id":"m","modalities":{"input":[1]}}}}}`, ErrInvalidDocument},
		{"empty modality", `{"p":{"models":{"m":{"id":"m","modalities":{"input":[""]}}}}}`, ErrInvalidDocument},
		{"empty string field", `{"p":{"models":{"m":{"id":"m","name":""}}}}`, ErrInvalidDocument},
		{"reasoning_options not array", `{"p":{"models":{"m":{"id":"m","reasoning_options":{}}}}}`, ErrInvalidDocument},
		{"reasoning option without type", `{"p":{"models":{"m":{"id":"m","reasoning_options":[{"values":["low"]}]}}}}`, ErrInvalidDocument},
		{"reasoning option empty type", `{"p":{"models":{"m":{"id":"m","reasoning_options":[{"type":""}]}}}}`, ErrInvalidDocument},
		{"reasoning option null values", `{"p":{"models":{"m":{"id":"m","reasoning_options":[{"type":"effort","values":null}]}}}}`, ErrInvalidDocument},
		{"reasoning option bad min", `{"p":{"models":{"m":{"id":"m","reasoning_options":[{"type":"budget_tokens","min":"1024"}]}}}}`, ErrInvalidDocument},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseString(t, c.body)
			if err == nil {
				t.Fatalf("expected error %v, got nil", c.want)
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("error = %v, want %v", err, c.want)
			}
		})
	}
}

func TestParseAcceptsMinimalAndNulls(t *testing.T) {
	doc, err := parseString(t, minimalDoc)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	m := mustModel(t, doc, "p", "m")
	if m.ContextLimit.Value != 1 || m.Name.Value != "M" {
		t.Fatalf("model = %+v", m)
	}

	// null means absent, not zero and not false.
	doc, err = parseString(t, `{"p":{"models":{"m":{"id":"m","name":null,"reasoning":null,"limit":{"context":null,"output":7},"modalities":null}}}}`)
	if err != nil {
		t.Fatalf("parse nulls: %v", err)
	}
	m = mustModel(t, doc, "p", "m")
	if m.Name.Present || m.Reasoning.Present || m.ContextLimit.Present || m.InputModalities.Present {
		t.Fatalf("null must be absent: %+v", m)
	}
	if !m.OutputLimit.Present || m.OutputLimit.Value != 7 {
		t.Fatalf("output limit = %+v", m.OutputLimit)
	}

	// An empty models object is a valid, empty provider.
	doc, err = parseString(t, `{"p":{"id":"p","models":{}}}`)
	if err != nil {
		t.Fatalf("parse empty models: %v", err)
	}
	if p, ok := doc.Provider("p"); !ok || p.ModelCount != 0 || p.Name.Present {
		t.Fatalf("provider = %+v", p)
	}
	if _, err := doc.Model("p", "m"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("model err = %v", err)
	}
}

func TestParseSizeLimit(t *testing.T) {
	body := minimalDoc
	_, err := Parse(strings.NewReader(body), ParseOptions{MaxBytes: int64(len(body)) - 1, Now: fixtureNow})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Parse(strings.NewReader(body), ParseOptions{MaxBytes: int64(len(body)), Now: fixtureNow}); err != nil {
		t.Fatalf("exact size must pass: %v", err)
	}
	if _, err := Parse(strings.NewReader(body), ParseOptions{Now: fixtureNow}); err != nil {
		t.Fatalf("default size limit: %v", err)
	}
}

func TestParseSourceValidation(t *testing.T) {
	bad := []string{
		"https://user:pass@models.dev/api.json",
		"https://models.dev/api.json?token=abc",
		"https://models.dev/api.json#frag",
		"file:///etc/passwd",
		"ftp://models.dev/api.json",
		"https://",
		"https://models.dev/api.json\r\nx",
		"../local/path",
		"secret@host",
	}
	for _, origin := range bad {
		_, err := Parse(strings.NewReader(minimalDoc), ParseOptions{Origin: origin, Now: fixtureNow})
		if !errors.Is(err, ErrInvalidSource) {
			t.Errorf("origin %q: err = %v", origin, err)
		}
	}
	good := []string{"https://models.dev/api.json", "local-snapshot-2026-11-26", "testdata/api.json"}
	for _, origin := range good {
		if _, err := Parse(strings.NewReader(minimalDoc), ParseOptions{Origin: origin, Now: fixtureNow}); err != nil {
			t.Errorf("origin %q: %v", origin, err)
		}
	}
	_, err := Parse(strings.NewReader(minimalDoc), ParseOptions{Now: fixtureNow, RetrievedAt: fixtureNow.Add(time.Hour)})
	if !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("future retrieval err = %v", err)
	}
}

func TestParseUnknownFieldsTolerated(t *testing.T) {
	body := `{"p":{"id":"p","unknown":"x","models":{"m":{"id":"m","unknown":[1,2,{"a":null}],"experimental":{"modes":{}},"limit":{"context":5,"output":6,"provider_specific":9}}}}}`
	doc, err := parseString(t, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	m := mustModel(t, doc, "p", "m")
	if m.ContextLimit.Value != 5 || m.OutputLimit.Value != 6 {
		t.Fatalf("model = %+v", m)
	}
}

func TestParseErrorsDoNotLeakPayload(t *testing.T) {
	secret := "sk-live-should-not-appear"
	body := `{"p":{"models":{"m":{"id":"m","name":""}},"doc":"` + secret + `"}}`
	_, err := parseString(t, body)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked payload: %v", err)
	}
}

func TestParseDeterministicOrder(t *testing.T) {
	body := `{"z":{"models":{}},"a":{"models":{}},"m":{"models":{}}}`
	for i := 0; i < 5; i++ {
		doc, err := parseString(t, body)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		var ids []string
		for _, p := range doc.Providers() {
			ids = append(ids, p.ID)
		}
		if strings.Join(ids, ",") != "a,m,z" {
			t.Fatalf("order = %v", ids)
		}
	}
}

func TestParseSHA256Stable(t *testing.T) {
	a, err := parseString(t, minimalDoc)
	if err != nil {
		t.Fatal(err)
	}
	b, err := parseString(t, minimalDoc)
	if err != nil {
		t.Fatal(err)
	}
	if a.Source().SHA256 != b.Source().SHA256 || a.Source().Bytes != b.Source().Bytes {
		t.Fatal("source fingerprint must be stable for identical bytes")
	}
	c, err := parseString(t, minimalDoc+" ")
	if err != nil {
		t.Fatal(err)
	}
	if c.Source().SHA256 == a.Source().SHA256 {
		t.Fatal("whitespace change must change fingerprint")
	}
}

func TestParseNilReader(t *testing.T) {
	if _, err := Parse(nil, ParseOptions{Now: fixtureNow}); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("err = %v", err)
	}
}

func TestSchemaprovenOptionalFlags(t *testing.T) {
	// The observed public schema carries attachment, reasoning, tool_call,
	// structured_output, temperature, open_weights and cost as booleans or
	// objects. Only those with a proven, unambiguous meaning are exposed.
	// open_weights describes weight availability, not a capability of this
	// access, and cost units are not verified, so both stay unmodeled.
	doc := loadFixture(t)
	m := mustModel(t, doc, "alpha", "chat-mini")
	if !m.Temperature.Present || !m.Temperature.Value {
		t.Fatalf("temperature = %+v", m.Temperature)
	}
	if !m.Attachment.Present || !m.Attachment.Value {
		t.Fatalf("attachment = %+v", m.Attachment)
	}
}
