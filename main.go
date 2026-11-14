// Command exodus manages exodus.host servers from the terminal and serves
// them to AI agents over MCP. See https://github.com/exodushost/exodus.
package main

import (
	"os"

	"github.com/exodushost/exodus/internal/cmd"
)

func main() {
	cmd.Skills = skills()
	os.Exit(cmd.Execute())
}
