package personalagent

const BrokerSocket = "/run/titanos-personal-agent/broker.sock"
const WorkerUser = "_titanos-agent"

// Transactions carry opaque leases. Cookies, account names, text, file paths and model keys
// never cross this process boundary; the broker binds every lease to an authorized native job.
type Command struct {
	Op    string `json:"op"`
	Lease string `json:"lease,omitempty"`
}
type Reply struct {
	Lease string `json:"lease,omitempty"`
	Apply bool   `json:"apply,omitempty"`
	OK    bool   `json:"ok"`
}
