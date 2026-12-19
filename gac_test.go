package gac_test

import (
	"regexp"
	"testing"

	"github.com/shodo/gac"
)

func TestVersionIsSemVer(t *testing.T) {
	semver := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	if !semver.MatchString(gac.Version) {
		t.Fatalf("Version %q is not in MAJOR.MINOR.PATCH form", gac.Version)
	}
}
