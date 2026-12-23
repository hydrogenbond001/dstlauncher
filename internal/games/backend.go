// Package games defines the Backend interface that the panel uses to manage
// non-DST game servers. Each implementation is self-contained in a sub-package.
package games

import (
	"frpconsole/internal/store"
)

// Backend is the integration point for a new game type.
type Backend struct {
	// ID is the key used in URLs and the store, e.g. "minecraft".
	ID string
	// DisplayName is the Chinese label shown in the navigation.
	DisplayName string
	// DefaultDir names a subdirectory under the panel root where new instances
	// are placed when the user leaves the directory field blank.
	DefaultDir string
	// DefaultPort is the server port shown in the create form placeholder.
	DefaultPort int
	// ExeCandidates are the relative paths under GameDir where the backend looks
	// for the server binary.
	ExeCandidates []string
	// ValidateCreate checks a new instance request and returns the initial config
	// files to write (path → content) plus the resolved launch directory.
	// name   display label
	// root   parent directory; blank means the panel's default
	ValidateCreate func(name, root string) (gameDir string, configFiles map[string]string, warn string, err error)
	// LaunchArgs builds the command line for one shard. shard may be empty for
	// games that have no sharding concept.
	LaunchArgs func(prof store.GameProfile) []string
	// StopCmd is the text written to stdin for graceful shutdown.
	StopCmd func() string
	// ConfigView reads the human-editable subset of the server configuration and
	// returns a map suitable for JSON serialization.
	ConfigView func(gameDir string) (map[string]any, error)
	// ConfigSave persists the form values back into the server files.
	ConfigSave func(gameDir string, values map[string]any) error
	// ConsoleEnabled reports whether stdin/out is available.
	ConsoleEnabled bool
}
