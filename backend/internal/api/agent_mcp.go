package api

// Connections of the KI-Agent to MCP servers (owner 15.11.2026: the agent
// shall be able to connect to other programs and agents, e.g. n8n). The
// owner or an administrator enters a server – name, address, an optional
// token – and its tools stand beside the agent's own, named
// mcp_<server>_<tool>, in the area "mcp".
//
// What comes from such a server is outside content: the names and
// descriptions of its tools are shortened and never treated as
// instructions, a result marks the chat like a page read from the web,
// and every call is a change (the agent cannot know what a foreign tool
// does) – it asks under "Standard" and runs without asking only under
// "Alles ohne Nachfrage" or with the area "Verbindungen" allowed.

// agentMCPServer is one connection.
type agentMCPServer struct {
	// ID is short and stable; it is part of the tool names.
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// Token is sent as "Authorization: Bearer"; it never goes to the page
	// (TokenSet says whether there is one) and an empty token in a request
	// keeps the stored one, Clear removes it.
	Token    string `json:"token,omitempty"`
	TokenSet bool   `json:"tokenSet,omitempty"`
	Clear    bool   `json:"clearToken,omitempty"`
	Enabled  bool   `json:"enabled,omitempty"`
}
