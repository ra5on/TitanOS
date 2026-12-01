package nod

import (
	"context"

	cmdrun "github.com/ra5on/TitanOS/backend/internal/run"
)

// GuardTable is the nft table that keeps the browsers of the Nods out of
// the home network and away from the NAS (PLAN §149). Nod blocks private
// addresses in its own code only; a browser that got past that would
// still reach nothing here. The table is TitanOS's own and independent of
// the firewall (on or off). The server of a Nod is not affected: it needs
// the home network (Ollama, a model server) and reaches the NAS through the
// app proxy like every app.
const GuardTable = "titanos_nod"

// browserPrefix is the start of the Linux names of the browsers' networks
// (BrowserBridge).
const browserPrefix = "tnb"

// guardScript replaces the table in one transaction: from the browsers'
// bridges the host takes only replies, and nothing is forwarded to
// private, link-local, CGNAT (Tailscale) or unique local addresses.
func guardScript() string {
	private4 := "{ 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 100.64.0.0/10, 127.0.0.0/8 }"
	private6 := "{ fc00::/7, fe80::/10, ::1/128 }"
	return "table inet " + GuardTable + "\n" +
		"delete table inet " + GuardTable + "\n" +
		"table inet " + GuardTable + " {\n" +
		"\tchain input {\n" +
		"\t\ttype filter hook input priority -10; policy accept;\n" +
		"\t\tiifname \"" + browserPrefix + "*\" ct state established,related accept\n" +
		"\t\tiifname \"" + browserPrefix + "*\" drop\n" +
		"\t}\n" +
		"\tchain forward {\n" +
		"\t\ttype filter hook forward priority -10; policy accept;\n" +
		"\t\tiifname \"" + browserPrefix + "*\" ip daddr " + private4 + " drop\n" +
		"\t\tiifname \"" + browserPrefix + "*\" ip6 daddr " + private6 + " drop\n" +
		"\t}\n" +
		"}\n"
}

// HostGuard loads the rules with nft through runner; cheap and
// idempotent, so each start of a Nod repairs a flushed ruleset.
func HostGuard(runner cmdrun.Runner) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := runner.Run(ctx, guardScript(), "nft", "-f", "-")
		return err
	}
}
