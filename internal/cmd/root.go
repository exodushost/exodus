// Package cmd is the `exodus` command line.
package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/i18n"
)

type globals struct {
	context string
	output  string
	yes     bool
}

var g globals

// exitCode lets `exodus ssh web -- cmd` return the remote exit code.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	root := newRoot()
	err := root.ExecuteContext(ctx)
	var code exitCode
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return int(code)
	case errors.Is(err, context.Canceled):
		return 130
	}
	fmt.Fprintln(os.Stderr, i18n.T("Ошибка:", "Error:"), err)
	return 1
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "exodus",
		Short: i18n.T("Серверы exodus.host из терминала и для AI-агентов", "exodus.host servers from the terminal and for AI agents"),
		Long: i18n.T(`exodus управляет серверами exodus.host: создаёт, подключается по SSH,
копирует файлы, меняет тариф. Команда «exodus mcp» превращает его в MCP-сервер
для Claude Code, Codex, Cursor и Claude Desktop.

Начало работы:
  exodus login                         вход через браузер
  exodus server create web --plan lc-3
  exodus ssh web
  exodus agents install                подключить AI-агентов`, `exodus manages exodus.host servers: creates them, connects over SSH,
copies files, changes plans. The "exodus mcp" command turns it into an MCP
server for Claude Code, Codex, Cursor and Claude Desktop.

Getting started:
  exodus login                         log in through the browser
  exodus server create web --plan lc-3
  exodus ssh web
  exodus agents install                connect AI agents`),
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       core.Version,
	}
	root.SetVersionTemplate("exodus {{.Version}}\n")
	pf := root.PersistentFlags()
	pf.StringVar(&g.context, "context", "", i18n.T("какой сохранённый вход использовать (exodus context ls)", "which saved login to use (exodus context ls)"))
	pf.StringVarP(&g.output, "output", "o", "table", i18n.T("формат вывода: table или json", "output format: table or json"))
	pf.BoolVarP(&g.yes, "yes", "y", false, i18n.T("не спрашивать подтверждений", "do not ask for confirmation"))

	root.AddGroup(
		&cobra.Group{ID: "start", Title: i18n.T("Вход:", "Login:")},
		&cobra.Group{ID: "servers", Title: i18n.T("Серверы и подключение:", "Servers and connecting:")},
		&cobra.Group{ID: "resources", Title: i18n.T("Ресурсы проекта:", "Project resources:")},
		&cobra.Group{ID: "agents", Title: i18n.T("AI-агенты:", "AI agents:")},
	)
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	add("start", loginCmd(), logoutCmd(), whoamiCmd(), contextCmd(), catalogCmd(), balanceCmd())
	add("servers", serverCmd(), sshCmd(), execCmd(), cpCmd(), uploadCmd(), tunnelCmd(), sshConfigCmd())
	add("resources", sshKeyCmd(), firewallCmd(), vpcCmd(), snapshotCmd(), volumeCmd())
	add("agents", mcpCmd(), agentsCmd())
	root.AddCommand(versionCmd())
	return root
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: i18n.T("Версия", "Version"),
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), "exodus", core.Version)
		},
	}
}

// session opens the active login or explains how to log in.
func session(cmd *cobra.Command) (*core.Session, error) {
	s, err := core.Open(cmd.Context(), g.context, "exodus-cli")
	if s != nil {
		s.Progress = func(msg string) { info("%s", msg) }
	}
	return s, err
}

func jsonOut() bool { return g.output == "json" }

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// table prints rows aligned in columns; the first row is the header.
func table(w io.Writer, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

// info prints progress to stderr, so stdout stays clean for -o json.
func info(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
}

func isTerminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// confirm asks a yes/no question unless --yes; without a terminal it refuses.
func confirm(question string) error {
	if g.yes {
		return nil
	}
	if !isTerminal() {
		return fmt.Errorf(i18n.T("%s — подтвердите флагом --yes", "%s (confirm with --yes)"), question)
	}
	fmt.Fprintf(os.Stderr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "д", "да":
		return nil
	}
	return errors.New(i18n.T("отменено", "cancelled"))
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Start()
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func rub(v float64) string {
	s := fmt.Sprintf("%.2f ₽", v)
	if i18n.En() {
		return s
	}
	return strings.Replace(s, ".", ",", 1)
}
