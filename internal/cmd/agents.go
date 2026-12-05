package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/agents"
	"github.com/exodushost/exodus/internal/i18n"
	"github.com/exodushost/exodus/internal/mcp"
)

// Skills are the embedded agent skills (set by main).
var Skills fs.FS

func mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: i18n.T("Запустить MCP-сервер (stdio) для AI-агента", "Run the MCP server (stdio) for an AI agent"),
		Long: i18n.T(`Работает как MCP-сервер через stdin/stdout: агент получает инструменты
для серверов exodus.host (создать, выполнить команду, залить файлы…).
Обычно запускать вручную не нужно: «exodus agents install» прописывает его
в Claude Code, Codex, Cursor и Claude Desktop.

Вход тот же, что у CLI (exodus login) или из EXODUS_TOKEN. Если входа нет,
агент может войти сам: инструмент login покажет ссылку и код.`, `Runs as an MCP server over stdin/stdout: the agent gets tools for
exodus.host servers (create one, run a command, upload files…).
You rarely need to start it by hand: "exodus agents install" registers it
in Claude Code, Codex, Cursor and Claude Desktop.

It uses the CLI's login (exodus login) or EXODUS_TOKEN. Without a login the
agent can log in itself: the login tool shows a link and a code.`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Agents read the tool results, and the skills quote the messages:
			// one language keeps them predictable.
			i18n.Use("en")
			return mcp.Serve(cmd.Context())
		},
	}
}

func agentsCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "agents",
		Aliases: []string{"agent"},
		Short:   i18n.T("Подключить exodus к Claude Code, Codex, Cursor, Claude Desktop", "Connect exodus to Claude Code, Codex, Cursor and Claude Desktop"),
		Long: i18n.T(`Прописывает «exodus mcp» как MCP-сервер и ставит скиллы, которые учат агента
создавать серверы, подключаться к ним и деплоить проекты.

Агенты: claude-code, codex, cursor, claude-desktop. Без аргументов — все,
что найдены на этом компьютере.`, `Registers "exodus mcp" as an MCP server and installs skills that teach the
agent to create servers, connect to them and deploy projects.

Agents: claude-code, codex, cursor, claude-desktop. With no arguments, every
agent found on this computer.`),
	}
	var noSkills bool
	install := &cobra.Command{
		Use:     i18n.T("install [агент…]", "install [agent…]"),
		Short:   i18n.T("Установить MCP-сервер и скиллы", "Install the MCP server and skills"),
		Example: "  exodus agents install\n  exodus agents install claude-code cursor",
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := agents.DefaultEnv(Skills)
			if err != nil {
				return err
			}
			list, err := agents.Find(e, args)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				return errors.New(i18n.T("не нашёл ни одного агента; укажите явно: exodus agents install claude-code|codex|cursor|claude-desktop", "no agent found; name one: exodus agents install claude-code|codex|cursor|claude-desktop"))
			}
			failed := 0
			skillDirs := map[string]bool{}
			for _, a := range list {
				msg, err := a.MCP(e, false)
				if err != nil {
					failed++
					info("✗ %s: %v", a.Name, err)
					continue
				}
				info("✓ %s: %s", a.Name, msg)
				if noSkills {
					continue
				}
				dir := a.SkillsDir(e)
				if dir == "" {
					zipDir := filepath.Join(e.Home, "Downloads")
					if _, err := os.Stat(zipDir); err != nil {
						zipDir = e.Home
					}
					zipDir = filepath.Join(zipDir, "exodus-skills")
					paths, err := agents.SkillZips(Skills, zipDir)
					if err != nil {
						info(i18n.T("  скиллы: %v", "  skills: %v"), err)
						continue
					}
					info(i18n.T("  скиллы: загрузите в Claude Desktop (Customize → Skills → Upload) файлы из %s:", "  skills: upload to Claude Desktop (Customize → Skills → Upload) the files from %s:"), zipDir)
					for _, p := range paths {
						info("    %s", filepath.Base(p))
					}
					continue
				}
				if skillDirs[dir] {
					continue
				}
				skillDirs[dir] = true
				names, err := agents.InstallSkills(Skills, dir)
				if err != nil {
					info(i18n.T("  скиллы: %v", "  skills: %v"), err)
					continue
				}
				info(i18n.T("  скиллы %v → %s", "  skills %v → %s"), names, dir)
			}
			info(i18n.T("\nВход: если ещё не входили, выполните exodus login (или агент вызовет инструмент login сам).", "\nLogin: if you have not logged in yet, run exodus login (or the agent will call the login tool itself)."))
			info(i18n.T("Перезапустите агента, чтобы он увидел новый MCP-сервер.", "Restart the agent so that it sees the new MCP server."))
			if failed == len(list) {
				return errors.New(i18n.T("ни один агент не настроен", "no agent was set up"))
			}
			return nil
		},
	}
	install.Flags().BoolVar(&noSkills, "no-skills", false, i18n.T("только MCP-сервер, без скиллов", "only the MCP server, without skills"))

	status := &cobra.Command{
		Use:   "status",
		Short: i18n.T("Что куда установлено", "What is installed where"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := agents.DefaultEnv(Skills)
			if err != nil {
				return err
			}
			yes := func(b bool) string {
				if b {
					return i18n.T("да", "yes")
				}
				return i18n.T("нет", "no")
			}
			rows := [][]string{{i18n.T("АГЕНТ", "AGENT"), i18n.T("НАЙДЕН", "FOUND"), "MCP", i18n.T("СКИЛЛЫ", "SKILLS")}}
			for _, a := range agents.All() {
				skills := i18n.T("загрузка вручную", "manual upload")
				if dir := a.SkillsDir(e); dir != "" {
					skills = yes(agents.HasSkills(Skills, dir))
				}
				rows = append(rows, []string{a.ID, yes(a.Found(e)), yes(a.HasMCP(e)), skills})
			}
			table(cmd.OutOrStdout(), rows)
			fmt.Fprintf(cmd.OutOrStdout(), i18n.T("\nКоманда MCP: %s mcp\n", "\nMCP command: %s mcp\n"), e.Exe)
			return nil
		},
	}

	uninstall := &cobra.Command{
		Use:   i18n.T("uninstall [агент…]", "uninstall [agent…]"),
		Short: i18n.T("Убрать MCP-сервер и скиллы", "Remove the MCP server and skills"),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := agents.DefaultEnv(Skills)
			if err != nil {
				return err
			}
			list, err := agents.Find(e, args)
			if err != nil {
				return err
			}
			for _, a := range list {
				if msg, err := a.MCP(e, true); err != nil {
					info("✗ %s: %v", a.Name, err)
				} else {
					info("✓ %s: %s", a.Name, msg)
				}
				if dir := a.SkillsDir(e); dir != "" {
					if err := agents.RemoveSkills(Skills, dir); err != nil {
						info(i18n.T("  скиллы: %v", "  skills: %v"), err)
					}
				}
			}
			return nil
		},
	}
	c.AddCommand(install, status, uninstall)
	return c
}
