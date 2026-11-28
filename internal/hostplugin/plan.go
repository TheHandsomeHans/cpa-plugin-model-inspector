package hostplugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"cpa-model-inspector/internal/configpatch"
	"cpa-model-inspector/internal/matching"
)

// The plan route computes proposals and verified candidate sections. It never
// reads or writes the core config itself: the page reads a section with its
// ETag, asks this route for a candidate and writes it with If-Match. Request
// bodies can contain plaintext upstream keys; they are neither stored nor
// logged, and only an "apply" response echoes the candidate section.

const maxPlanBody = configpatch.MaxSectionBytes + 256<<10

type planRequest struct {
	Action  string               `json:"action"` // propose or apply
	Kind    configpatch.Kind     `json:"kind"`
	Section json.RawMessage      `json:"section"`
	Targets []configpatch.Target `json:"targets"`
	Changes []configpatch.Change `json:"changes"`
}

type planTarget struct {
	Provider    string                   `json:"provider"`
	ModelID     string                   `json:"model_id"`
	Path        string                   `json:"path,omitempty"`
	Error       string                   `json:"error,omitempty"`
	Upstream    string                   `json:"upstream,omitempty"` // list sections: configured name behind an alias
	Alias       string                   `json:"alias,omitempty"`    // list sections: configured alias
	MatchID     string                   `json:"match_id"`           // ID that was matched against models.dev
	MatchStatus matching.Status          `json:"match_status"`
	Reference   *matching.Ref            `json:"reference,omitempty"`
	Values      *referenceResult         `json:"reference_values,omitempty"`
	LiveRequest *configpatch.LiveRequest `json:"live_request,omitempty"`
	OutputLimit any                      `json:"output_limit,omitempty"` // read-only: no core field exists
	Proposals   []configpatch.Proposal   `json:"proposals"`
	PinGroups   []pinGroup               `json:"pin_groups,omitempty"` // unresolved target: groups that could be pinned
}

// pinGroup is an api-keys group without a model list; a "models" change with
// Group set to Index pins the list. It never carries the group's keys.
type pinGroup struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Prefix string `json:"prefix,omitempty"`
}

const reencodeWarning = "On every write the core re-encodes the config file: YAML anchors are expanded and a legacy layout is migrated to v8."

const pinWarning = "Pinning a model list freezes the group's models: later additions to the core's default catalog are not offered by this group until the list is removed."

// Warnings shown in every preview; they describe proven core behavior. The
// map also lists the accepted section kinds.
var planWarnings = func() map[configpatch.Kind][]string {
	w := map[configpatch.Kind][]string{
		configpatch.KindOpenAI: {"The core replaces the whole api-keys.openai-compatibility list: comments inside it are lost and its keys are written in alphabetical order.", reencodeWarning},
		configpatch.KindOAuth:  {"The core replaces the whole oauth.settings map: comments inside it are lost and its keys are written in alphabetical order.", reencodeWarning},
	}
	for _, k := range configpatch.APIKeyKinds {
		fam := strings.TrimSuffix(string(k), "-api-key")
		first := "The core replaces the whole api-keys." + fam + " list: comments inside it are lost and its keys are written in alphabetical order."
		if pinnable(k) {
			first += " " + pinWarning
		}
		w[k] = []string{first, reencodeWarning}
	}
	return w
}()

// pinnable reports the families whose groups can take a pinned model list.
// Codex is excluded because its default models depend on the account plan.
func pinnable(k configpatch.Kind) bool {
	switch k {
	case configpatch.KindClaude, configpatch.KindGemini, configpatch.KindXAI, configpatch.KindMeta:
		return true
	}
	return false
}

// pinGroups lists the groups of the target's family whose model list is absent,
// null or empty, so that the unlisted model could be pinned there.
func pinGroups(kind configpatch.Kind, section any, t configpatch.Target) []pinGroup {
	if !pinnable(kind) || strings.ToLower(strings.TrimSpace(t.Provider)) != strings.TrimSuffix(string(kind), "-api-key") {
		return nil
	}
	groups, _ := section.([]any)
	var out []pinGroup
	for i, gv := range groups {
		g, ok := gv.(map[string]any)
		if !ok {
			continue
		}
		if v, present := g["models"]; present && v != nil {
			if list, ok := v.([]any); !ok || len(list) > 0 {
				continue
			}
		}
		name, _ := g["name"].(string)
		prefix, _ := g["prefix"].(string)
		out = append(out, pinGroup{Index: i, Name: name, Prefix: prefix})
	}
	return out
}

func planError(code int, kind, message string) managementResponse {
	return jsonResponse(code, map[string]string{"error": kind, "message": message})
}

func (p *Plugin) planRequest(req managementRequest) managementResponse {
	media, _, err := mime.ParseMediaType(req.Headers.Get("Content-Type"))
	if err != nil || media != "application/json" || len(req.Body) == 0 || len(req.Body) > maxPlanBody {
		return planError(http.StatusBadRequest, "invalid_request", "JSON body required")
	}
	var r planRequest
	dec := json.NewDecoder(bytes.NewReader(req.Body))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if dec.Decode(&r) != nil || dec.Decode(new(any)) != io.EOF {
		return planError(http.StatusBadRequest, "invalid_request", "malformed request")
	}
	if planWarnings[r.Kind] == nil {
		return planError(http.StatusBadRequest, "invalid_request", "unknown section kind")
	}
	section, err := configpatch.Decode(r.Section)
	if err != nil {
		return planError(http.StatusBadRequest, "invalid_section", "section must be the JSON returned by the config API")
	}
	switch r.Action {
	case "propose":
		if len(r.Changes) != 0 || len(r.Targets) == 0 || len(r.Targets) > 512 {
			return planError(http.StatusBadRequest, "invalid_request", "1 to 512 targets required")
		}
		return jsonResponse(http.StatusOK, p.propose(r.Kind, section, r.Targets))
	case "apply":
		if len(r.Targets) != 0 {
			return planError(http.StatusBadRequest, "invalid_request", "apply takes changes only")
		}
		candidate, diff, err := configpatch.Apply(r.Kind, section, r.Changes)
		switch {
		case errors.Is(err, configpatch.ErrPrecondition):
			return planError(http.StatusConflict, "precondition_failed", err.Error())
		case errors.Is(err, configpatch.ErrNotFound), errors.Is(err, configpatch.ErrAmbiguous):
			return planError(http.StatusUnprocessableEntity, "target_unresolved", err.Error())
		case err != nil:
			return planError(http.StatusUnprocessableEntity, "invalid_change", err.Error())
		}
		if diff == nil {
			diff = []configpatch.DiffEntry{}
		}
		// Returned as a JSON string so the page can PUT it byte-exact; parsing
		// it in JavaScript could round large integers in unrelated fields.
		encoded, err := json.Marshal(candidate)
		if err != nil {
			return planError(http.StatusUnprocessableEntity, "invalid_change", "candidate could not be encoded")
		}
		return jsonResponse(http.StatusOK, map[string]any{"section_json": string(encoded), "diff": diff, "warnings": planWarnings[r.Kind]})
	}
	return planError(http.StatusBadRequest, "invalid_request", "unknown action")
}

// propose uses only the plugin's own cached catalog and exact matches; values
// supplied by the browser are never used as reference evidence.
func (p *Plugin) propose(kind configpatch.Kind, section any, targets []configpatch.Target) map[string]any {
	doc, info := p.references.catalog()
	out := make([]planTarget, 0, len(targets))
	for _, t := range targets {
		e := planTarget{Provider: t.Provider, ModelID: t.ModelID, Proposals: []configpatch.Proposal{}}
		loc, err := configpatch.Resolve(kind, section, t)
		if err != nil {
			e.Error = err.Error()
			if errors.Is(err, configpatch.ErrNotFound) {
				e.PinGroups = pinGroups(kind, section, t)
			}
			out = append(out, e)
			continue
		}
		e.Path = loc.Path
		e.LiveRequest = configpatch.LiveRequestFor(kind, section, loc)
		e.Upstream, e.Alias = configpatch.ModelNames(section, loc)
		// An alias hides the vendor ID; match the upstream name instead.
		e.MatchID = t.ModelID
		if t.MatchID != "" {
			e.MatchID = t.MatchID
		} else if e.Alias != "" && e.Upstream != "" {
			e.MatchID = e.Upstream
		}
		m := matching.Match(doc, t.Provider, e.MatchID, p.matchOptions)
		e.MatchStatus = m.Status
		ref := configpatch.Reference{}
		if m.Status == matching.Exact {
			e.Reference = m.Match
			if r, err := lookupReference(doc, m.Match.ProviderID, m.Match.ModelID); err == nil {
				e.Values = &r
				ref = toPatchReference(r)
				if r.OutputLimit.Present {
					e.OutputLimit = r.OutputLimit.Value
				}
			} else {
				e.Error = "reference fields unavailable"
			}
		}
		e.Proposals = configpatch.Propose(kind, section, loc, ref)
		out = append(out, e)
	}
	return map[string]any{"catalog": info, "targets": out, "warnings": planWarnings[kind]}
}

func toPatchReference(r referenceResult) configpatch.Reference {
	ref := configpatch.Reference{}
	if r.ContextLimit.Present {
		v := r.ContextLimit.Value
		ref.ContextLimit = &v
	}
	if r.Name.Present {
		v := r.Name.Value
		ref.Name = &v
	}
	if r.InputModalities.Present {
		ref.InputModalities = r.InputModalities.Value
	}
	if r.OutputModalities.Present {
		ref.OutputModalities = r.OutputModalities.Value
	}
	if r.Reasoning.Present {
		v := r.Reasoning.Value
		ref.Reasoning = &v
	}
	if r.ReasoningOptions.Present {
		for _, o := range r.ReasoningOptions.Value {
			ref.ReasoningKinds = append(ref.ReasoningKinds, o.Kind)
		}
		if len(r.ReasoningOptions.Value) == 1 {
			o := r.ReasoningOptions.Value[0]
			if o.Values.Present {
				ref.EffortValues = o.Values.Value
			}
			// models.dev names the kind "budget_tokens".
			if o.Kind == "budget" || o.Kind == "budget_tokens" {
				if o.Min.Present {
					v := o.Min.Value
					ref.BudgetMin = &v
				}
				if o.Max.Present {
					v := o.Max.Value
					ref.BudgetMax = &v
				}
			}
		}
	}
	return ref
}
