package main

import (
	"embed"
	"io/fs"
)

// The skills live in the Claude Code plugin, which is also what the binary
// installs for Codex, Cursor and Claude Desktop.
//
//go:embed all:plugins/exodus/skills
var skillsFS embed.FS

func skills() fs.FS {
	sub, err := fs.Sub(skillsFS, "plugins/exodus/skills")
	if err != nil {
		panic(err)
	}
	return sub
}
