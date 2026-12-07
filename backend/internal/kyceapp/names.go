package kyceapp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// ID names an account's instance: 10 hex digits of the account's name and
// creation time, so that an account made anew with the same name never
// gets its predecessor's instance or data.
func ID(account string, created time.Time) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "kyce/%s/%d", account, created.UnixNano()))
	return hex.EncodeToString(sum[:5])
}

var idRE = regexp.MustCompile(`^[0-9a-f]{10}$`)

// ValidID tells whether s is an ID as ID makes them.
func ValidID(s string) bool { return idRE.MatchString(s) }

// accountRE is auth's rule for account names; the name is a folder below
// .titanos/kyce, so nothing else may pass.
var accountRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// The names of one instance. Every Docker object starts with
// titanos-kyce- (docker refuses that prefix for apps); titand touches
// only objects with the label titanos.kyce=<id> and one of these names.
// App is the instance's name in the app proxy: kyce-<id>.<nas>.
func App(id string) string           { return "kyce-" + id }
func Project(id string) string       { return "titanos-kyce-" + id }
func ContainerName(id string) string { return "titanos-kyce-" + id }
func Network(id string) string       { return "titanos-kyce-" + id }

// Bridge is the Linux name of the instance's network; the host rule of
// titand (guard.go) knows the instances' networks by its prefix.
func Bridge(id string) string { return bridgePrefix + id }

const bridgePrefix = "tky"

// Label marks the objects of an instance.
const Label = "titanos.kyce"

// UIPort is the port of Kyce's web server inside its container; the app
// proxy dials it on the container's address.
const UIPort = 8080

// Repository is the only image an instance runs, by digest
// (docs/KYCE-APP.md "Image und Digest").
const Repository = "ghcr.io/ra5on/kyce-server"

// TitanName is the name an instance reaches titand by: mapped to its
// network's gateway (extra_hosts), never looked up in DNS, under .local so
// that the TitanOS authority may vouch for it. titand serves the
// authority's certificate for it (tlscert.Manager.Internal).
const TitanName = "titand.kyce.local"
