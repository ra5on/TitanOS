package api

// chat.ask with tools (1.45). The model proposes, TitanOS decides:
//
//   - a tool whose capability is "never" for the account is not offered;
//   - a read at "auto" runs inside the answer, its result goes back to
//     the model as data (never as an instruction);
//   - a read at "ask" pauses the answer: a job of its own [tool, chat.ask]
//     waits for the person and then answers with the result;
//   - every change becomes a job of its own with the capability's preview
//     and rights (personalEnqueueProposals). It never runs inside the
//     answer, and after the model read anything at all it waits for the
//     person whatever the level says.
//
// The internet rule of the archived KI-Agent is kept (docs/AGENT.md
// "Internet"): once a chat read account data (calendar, files, mail, Home
// Assistant, logs …), every search and every page asks for the rest of the
// chat, so that nothing of the NAS reaches the internet unseen. A chat that
// read only the web searches on freely and reads pages whose address stood
// in the person's words or in an earlier search result.

// personalFocusKey carries the question to the page reader: of a long
// page only the parts that match it reach the model (§142 snippets).
type personalFocusKey struct{}
