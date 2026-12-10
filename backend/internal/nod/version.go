package nod

import (
	_ "embed"
	"encoding/json"
	"regexp"
)

//go:embed version.json
var versionJSON []byte

// Version is the Nod of this TitanOS release: its tag and the digests of
// the three images the workflow nod.yml of ra5on/TitanOS-Apps built and
// probed (before 2.01: nod-images.yml here).
type Version struct {
	Version string `json:"version"`
	Tag     string `json:"tag"`
	Commit  string `json:"commit"`
	Images  Images `json:"images"`
}

// Images are the pinned references, repository@sha256:….
type Images struct {
	Server    string `json:"server"`
	Browser   string `json:"browser"`
	Workspace string `json:"workspace"`
}

// PostgresImage is the database of every Nod, as Nod's own self-host
// compose file pins it.
const PostgresImage = "postgres:17-alpine@sha256:eee6c6e1b0894fa4fe0075eb054af9fd1cf39a35321c2d4110626cfe506411fb"

var pinnedRE = regexp.MustCompile(`^ghcr\.io/[a-z0-9-]+/titanos-nod-(server|browser|workspace)@sha256:[0-9a-f]{64}$`)

// Pinned is the Nod of this release.
func Pinned() Version {
	var v Version
	_ = json.Unmarshal(versionJSON, &v)
	return v
}

// Ready tells whether every image is pinned by digest: before the first
// run of the workflow there are none, and Nod cannot be switched on.
func (v Version) Ready() bool {
	return pinnedRE.MatchString(v.Images.Server) && pinnedRE.MatchString(v.Images.Browser) && pinnedRE.MatchString(v.Images.Workspace)
}

// All are the images a Nod runs, the database included.
func (v Version) All() []string {
	return []string{v.Images.Server, v.Images.Browser, v.Images.Workspace, PostgresImage}
}
