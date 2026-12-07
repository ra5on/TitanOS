package api

// Outside providers for the KI-Agent (0.96): instead of an Ollama server a
// service with the OpenAI chat API, or Claude. Off from the factory. The
// key stays on the NAS like the tokens of the MCP connections: it never
// goes to the page, an empty one in a request keeps the stored one – but
// only for the same provider and address, so that changing the address
// cannot send a stored key somewhere else.

type agentProvider struct {
	// Kind: "" (Ollama), "openai" or "claude".
	Kind string `json:"kind,omitempty"`
	// URL of an OpenAI-compatible service, e.g. https://api.openai.com/v1.
	URL      string `json:"url,omitempty"`
	Key      string `json:"key,omitempty"`
	KeySet   bool   `json:"keySet,omitempty"`
	ClearKey bool   `json:"clearKey,omitempty"`
}
