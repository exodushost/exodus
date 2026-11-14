package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/agents"
	"github.com/exodushost/exodus/internal/mcp"
)

// Skills are the embedded agent skills (set by main).
var Skills fs.FS

func mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Запустить MCP-сервер (stdio) для AI-агента",
		Long: `Работает как MCP-сервер через stdin/stdout: агент получает инструменты
для серверов exodus.host (создать, выполнить команду, залить файлы…).
Обычно запускать вручную не нужно: «exodus agents install» прописывает его
в Claude Code, Codex, Cursor и Claude Desktop.

Вход тот же, что у CLI (exodus login) или из EXODUS_TOKEN. Если входа нет,
агент может войти сам: инструмент login покажет ссылку и код.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return mcp.Serve(cmd.Context())
		},
	}
}

func agentsCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "agents",
		Aliases: []string{"agent"},
		Short:   "Подключить exodus к Claude Code, Codex, Cursor, Claude Desktop",
		Long: `Прописывает «exodus mcp» как MCP-сервер и ставит скиллы, которые учат агента
создавать серверы, подключаться к ним и деплоить проекты.

Агенты: claude-code, codex, cursor, claude-desktop. Без аргументов — все,
что найдены на этом компьютере.`,
	}
	var noSkills bool
	install := &cobra.Command{
		Use:     "install [агент…]",
		Short:   "Установить MCP-сервер и скиллы",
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
				return fmt.Errorf("не нашёл ни одного агента; укажите явно: exodus agents install claude-code|codex|cursor|claude-desktop")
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
						info("  скиллы: %v", err)
						continue
					}
					info("  скиллы: загрузите в Claude Desktop (Customize → Skills → Upload) файлы из %s:", zipDir)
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
					info("  скиллы: %v", err)
					continue
				}
				info("  скиллы %v → %s", names, dir)
			}
			info("\nВход: если ещё не входили, выполните exodus login (или агент вызовет инструмент login сам).")
			info("Перезапустите агента, чтобы он увидел новый MCP-сервер.")
			if failed == len(list) {
				return fmt.Errorf("ни один агент не настроен")
			}
			return nil
		},
	}
	install.Flags().BoolVar(&noSkills, "no-skills", false, "только MCP-сервер, без скиллов")

	status := &cobra.Command{
		Use:   "status",
		Short: "Что куда установлено",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := agents.DefaultEnv(Skills)
			if err != nil {
				return err
			}
			yes := func(b bool) string {
				if b {
					return "да"
				}
				return "нет"
			}
			rows := [][]string{{"АГЕНТ", "НАЙДЕН", "MCP", "СКИЛЛЫ"}}
			for _, a := range agents.All() {
				skills := "загрузка вручную"
				if dir := a.SkillsDir(e); dir != "" {
					skills = yes(agents.HasSkills(Skills, dir))
				}
				rows = append(rows, []string{a.ID, yes(a.Found(e)), yes(a.HasMCP(e)), skills})
			}
			table(cmd.OutOrStdout(), rows)
			fmt.Fprintf(cmd.OutOrStdout(), "\nКоманда MCP: %s mcp\n", e.Exe)
			return nil
		},
	}

	uninstall := &cobra.Command{
		Use:   "uninstall [агент…]",
		Short: "Убрать MCP-сервер и скиллы",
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
						info("  скиллы: %v", err)
					}
				}
			}
			return nil
		},
	}
	c.AddCommand(install, status, uninstall)
	return c
}
