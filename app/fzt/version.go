package fzt

import "github.com/romaine-life/fzt/render"

// version is the release the suite stamps in (pipeline-templates' release suite);
// fzt reads it as render.Version, which a local build leaves "UNSET".
var version string

// setVersion makes fzt report its release. It runs when fzt starts, never at
// package init: in ordos every Go role's process runs every role package's init.
func setVersion() {
	if version != "" {
		render.Version = version
	}
}
