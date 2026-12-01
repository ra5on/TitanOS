package nod

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// ID names an account's Nod: 10 hex digits of the account's name, UID and
// creation time, so that an account made anew with the same name never
// gets its predecessor's Nod (like the personal Agent's key).
func ID(name string, uid int, created time.Time) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "nod/%s/%d/%d", name, uid, created.UnixNano()))
	return hex.EncodeToString(sum[:5])
}

var idRE = regexp.MustCompile(`^[0-9a-f]{10}$`)

// ValidID tells whether s is an ID as ID makes them.
func ValidID(s string) bool { return idRE.MatchString(s) }

// The names of one Nod. Nod itself wants its workspace and browser
// containers to start with nod-workspace- and nod-browser-; everything
// else starts with titanos-nod-. titand touches only objects with the
// label titanos.nod=<id> and one of these names.
func App(id string) string       { return "nod-" + id }
func Project(id string) string   { return "titanos-nod-" + id }
func Server(id string) string    { return "titanos-nod-" + id + "-server" }
func Postgres(id string) string  { return "titanos-nod-" + id + "-postgres" }
func Network(id string) string   { return "titanos-nod-" + id + "-wsnet" }
func Workspace(id string) string { return "nod-workspace-titanos-" + id }
func Browser(id string) string   { return "nod-browser-titanos-" + id }

// BrowserBridge and NASBridge are the Linux names of two of its networks:
// the browser's, which the firewall rule of titand keeps out of the home
// network (guard.go), and the one on which titand answers MCP for it.
func BrowserBridge(id string) string { return "tnb" + id }
func NASBridge(id string) string     { return "tnn" + id }

// Label marks the objects of a Nod.
const Label = "titanos.nod"

// Containers are all containers of a Nod.
func Containers(id string) []string {
	return []string{Server(id), Postgres(id), Network(id), Workspace(id), Browser(id)}
}
