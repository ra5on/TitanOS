package kyceapp

import (
	"context"
	"strconv"

	cmdrun "github.com/ra5on/TitanOS/backend/internal/run"
)

// GuardTable is the nft table that keeps the instances to titand's web
// listener. Their networks are internal (no route out of the host, no
// NAT), but the bridge's own address is the host's: without this rule an
// instance reaches every service that listens on all addresses (measured
// 07.12.2026: SSH answered on the gateway). The table is TitanOS's own and
// independent of the firewall (on or off); the firewall's rules still
// apply after it.
const GuardTable = "titanos_kyce"

// guardScript replaces the table in one transaction: from the instances'
// bridges the host takes only replies and new connections to titand's
// HTTPS port, and nothing is forwarded from or to them.
func guardScript(port int) string {
	p := strconv.Itoa(port)
	return "table inet " + GuardTable + "\n" +
		"delete table inet " + GuardTable + "\n" +
		"table inet " + GuardTable + " {\n" +
		"\tchain input {\n" +
		"\t\ttype filter hook input priority -10; policy accept;\n" +
		"\t\tiifname \"" + bridgePrefix + "*\" ct state established,related accept\n" +
		"\t\tiifname \"" + bridgePrefix + "*\" tcp dport " + p + " accept\n" +
		"\t\tiifname \"" + bridgePrefix + "*\" drop\n" +
		"\t}\n" +
		"\tchain forward {\n" +
		"\t\ttype filter hook forward priority -10; policy accept;\n" +
		"\t\tiifname \"" + bridgePrefix + "*\" drop\n" +
		"\t\toifname \"" + bridgePrefix + "*\" drop\n" +
		"\t}\n" +
		"}\n"
}

// HostGuard loads the rule with nft through runner for titand's HTTPS
// port; cheap and idempotent, so each start repairs a flushed ruleset.
func HostGuard(runner cmdrun.Runner, port int) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := runner.Run(ctx, guardScript(port), "nft", "-f", "-")
		return err
	}
}
