// Package kyceapp runs the Kyce instances of the accounts
// (docs/KYCE-APP.md, "Instanz je Konto"): one isolated container per
// account that only titand manages. The image comes only from the Kyce
// entry of the official App Center source, pinned by digest; the
// instance reaches nothing but titand's web listener and holds a token
// of its own whose hash alone titand keeps.
package kyceapp
