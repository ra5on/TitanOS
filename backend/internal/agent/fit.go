package agent

// Fitting a tool result into what the model may see (1.10, V4). A hard
// cut after N characters broke the JSON and, because json.Marshal sorts
// the keys, took exactly the fields that say how much there is: "total",
// "nextOffset", "note" stand behind a long "entities". So:
//
//   - the counts and hints of a result come first, the lists last;
//   - a list that does not fit ends at its last whole entry, and a field
//     before it says how many are shown and how to get the rest;
//   - a result that is no JSON object is cut at a line end, with the same
//     kind of hint.
//
// This is how the model sees a result; the chat keeps it as it was.

// CutMark stands wherever the fitter shortened a value of a JSON result
// (a string, the rest of a list or of an object). Tools that save what the
// model gives back (ha_automation_save) refuse anything holding it: a cut
// config saved back would lose its end (security review 1.10, M5).
const CutMark = "[cut for length]"
