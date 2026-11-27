// Package reference reads a models.dev api.json document that the caller has
// already obtained. It performs no network access of its own and depends only
// on the Go standard library.
//
// Scope:
//
//   - Selection is explicit, strictly exact and provider-bound. A lookup always
//     names a provider ID and a model ID. There is no alias resolution, no
//     canonical-ID resolution, no case folding, no trimming and no "latest",
//     "preview", "free" or variant heuristic. An unknown, ambiguous or
//     mistyped ID stays not found.
//   - models.dev is a supplementary structured reference. Nothing in this
//     package is evidence of an account entitlement, a provider tariff, a live
//     upstream capability, an official manufacturer specification or a
//     permission to write configuration.
//   - Only fields observed in the public schema are exposed, and only with
//     their literal meaning. Absent fields stay absent: Optional.Present
//     distinguishes false, 0 and an empty list from missing data.
//   - Context window, max input tokens and max output tokens are kept as three
//     separate quantities. They are never substituted for each other.
//
// Schema basis: https://models.dev/api.json, checked 2026-11-26. Observed
// top-level shape is an object of provider IDs; each provider has id, name,
// env, npm, doc, optional api and a models object; each model has id, name,
// description, attachment, reasoning, tool_call, release_date, last_updated,
// modalities{input,output}, open_weights and limit{context,output[,input]}
// plus optional family, temperature, structured_output, reasoning_options,
// canonical_model_id, status, type, knowledge, interleaved, cost, provider and
// experimental. Fields whose meaning is not proven (for example parallel tool
// calling, streaming, endpoints, protocols, pricing semantics, interleaved
// thinking) are deliberately not modeled here.
package reference

// ReferenceCaveat is the fixed qualification that applies to every value this
// package returns. Callers should surface it wherever models.dev data is shown.
const ReferenceCaveat = "models.dev ist eine ergänzende strukturierte Referenz, kein Nachweis von Account-Entitlement, Tarif, Live-Upstream-Fähigkeit oder Herstellerspezifikation und keine Schreibfreigabe."

// DefaultOrigin is the public origin used when ParseOptions.Origin is empty.
// Parse never fetches it; the caller decides whether and when to download.
const DefaultOrigin = "https://models.dev/api.json"
