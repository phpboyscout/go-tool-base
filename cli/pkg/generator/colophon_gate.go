package generator

import (
	"strings"

	"golang.org/x/mod/semver"
)

// colophonOptionalAssetsCICDFloor is the first phpboyscout/cicd release whose
// colophon component defaults to an image that reads optional_assets, and
// colophonOptionalAssetsImageFloor that image. An older colophon refuses the
// whole of .colophon.yaml on the key (spec 0230 D6).
const (
	colophonOptionalAssetsCICDFloor  = "v0.68.3"
	colophonOptionalAssetsImageFloor = "v0.2.6"

	releaseToolsImage = "registry.gitlab.com/phpboyscout/images/release-tools"
)

// cicdPinReadsOptionalAssets reports a plain vX.Y.Z cicd pin at or above the
// floor. A branch, a SHA or a pre-release says nothing about its colophon.
func cicdPinReadsOptionalAssets(version string) bool {
	return atOrAbove(version, colophonOptionalAssetsCICDFloor)
}

// imageReadsOptionalAssets reports a release-tools image at a plain vX.Y.Z at
// or above the floor.
func imageReadsOptionalAssets(image string) bool {
	repo, tag, ok := strings.Cut(image, ":")

	return ok && repo == releaseToolsImage && atOrAbove(tag, colophonOptionalAssetsImageFloor)
}

func atOrAbove(version, floor string) bool {
	return semver.IsValid(version) && semver.Canonical(version) == version && semver.Prerelease(version) == "" &&
		semver.Compare(version, floor) >= 0
}
