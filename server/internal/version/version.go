// Package version holds the build's version strings.
package version

// Version is the server's semver. Release builds set it with
// -ldflags "-X github.com/V1ct0reo/qmember/server/internal/version.Version=0.1.0".
var Version = "0.1.0-dev"

// APIVersion is the HTTP API version, the same as the /api/v1 path
// (api.md §2.5).
const APIVersion = "v1"
