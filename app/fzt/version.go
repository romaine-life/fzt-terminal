package fzt

import (
	"forgejo.romaine.life/romaine-life/buildinfo"
	"github.com/romaine-life/fzt/render"
)

// setVersion makes fzt report its release: buildinfo's, which the release suite stamps
// and which ordos sets to this role's own when the role starts (one Go archive holds
// every role, so a stamp in this package couldn't be told apart from the others'). A
// build with no release (a checkout, or ordos built from a component's folder) says so
// in buildinfo's words, as every other Go role does, never fzt's own "UNSET". It runs
// when fzt starts, never at package init: in ordos every Go role's process runs every
// role package's init.
func setVersion() {
	render.Version = buildinfo.Version()
}
