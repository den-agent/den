// Package plugins holds the plugins den ships with: plugins for work any
// product on den may want, written for den and measured in its eval. Each
// is a directory of FS, named as the plugin, in Claude Code's layout,
// which plugin.Read reads.
//
// den's runtime does not offer them by itself: who may use a plugin is the
// caller's, as for any other. A caller installs one as it does any plugin:
// copies it to a directory ([os.CopyFS] on [fs.Sub] of FS), reads and
// packs it ([plugin.Read], [plugin.Pack]), serves the bundle by its digest, and
// names it on the turn. The version pinned is the den module's.
package plugins

import "embed"

// FS holds the plugins, each a directory by its name.
//
//go:embed all:research
var FS embed.FS

// Names are the plugins in FS.
var Names = []string{"research"}
