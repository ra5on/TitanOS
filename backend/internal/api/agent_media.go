package api

// Speech and pictures for the KI-Agent (PLAN 49, decisions of the owner of
// 5.11.2026): speech to text with a Whisper service on the Ollama computer
// (OpenAI-compatible /v1/audio/transcriptions, e.g. Speaches), switched on
// and off in the settings; pictures with the main model when it sees them,
// otherwise with a model of its own. Both are off until set up.

type agentVoice struct {
	Enabled bool   `json:"enabled,omitempty"`
	URL     string `json:"url,omitempty"`
	Model   string `json:"model,omitempty"`
}

// agentSearch is the web search of one's own (owner 15.11.2026): the
// address of a SearXNG, usually the Docker app on this NAS. With it the
// agent asks that instead of DuckDuckGo's page.
type agentSearch struct {
	URL string `json:"url,omitempty"`
}

type agentVision struct {
	Enabled bool   `json:"enabled,omitempty"`
	Model   string `json:"model,omitempty"`
}
