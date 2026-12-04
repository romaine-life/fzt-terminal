package fzt

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"forgejo.romaine.life/romaine-life/buildinfo"
	"github.com/romaine-life/fzt/render"
)

// The release suite stamps buildinfo.version (pipeline-templates suites/go/build.mjs); --version
// prints it as render.Version.
func TestVersionPrintsTheStampedRelease(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fzt.exe")
	if out, err := exec.Command("go", "build", "-ldflags", "-X forgejo.romaine.life/romaine-life/buildinfo.version=v0.1.999", "-o", bin, "../../cmd/fzt").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "v0.1.999" {
		t.Fatalf("--version printed %q", got)
	}
}

// A build with no release (this test's, or ordos built from fzt-terminal's folder) says so
// in buildinfo's words, as every Go role does, never "UNSET".
func TestAnUnstampedBuildSaysSoAsBuildinfoDoes(t *testing.T) {
	setVersion()
	if render.Version != buildinfo.Version() || render.Version == "UNSET" || render.Version == "" {
		t.Fatalf("render.Version %q, buildinfo %q", render.Version, buildinfo.Version())
	}
}
