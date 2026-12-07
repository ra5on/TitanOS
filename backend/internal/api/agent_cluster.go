package api

import (
	"time"
)

// The KI-Agent across a cluster (PLAN 47, decision 5.11.2026): every node
// chooses its own agent or the one of the admin node. With the admin
// node's agent only the model comes from there: chats, memory and rights
// stay on the node. The admin node releases each node (a request with a
// button, revocable at any time).

// agentShare is a node that asked to use the model of this (admin) node.
type agentShare struct {
	Node    string    `json:"node"`
	Name    string    `json:"name"`
	Allowed bool      `json:"allowed"`
	Asked   time.Time `json:"asked"`
}
