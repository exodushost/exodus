package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/config"
	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/i18n"
)

func loginCmd() *cobra.Command {
	var token, endpoint string
	var noBrowser bool
	c := &cobra.Command{
		Use:   "login",
		Short: i18n.T("Войти: подтвердить доступ в браузере", "Log in: approve access in the browser"),
		Long: i18n.T(`Открывает панель exodus.host: выберите проект и нажмите «Разрешить доступ».
CLI получит свой API-токен и добавит в проект собственный SSH-ключ, чтобы
«exodus ssh» работал на новых серверах без паролей.

Без браузера (сервер, CI): exodus login --token exo_… (токен из раздела
«API-токены»), или переменная окружения EXODUS_TOKEN.`, `Opens the exodus.host panel: choose a project and click "Allow access".
The CLI gets its own API token and adds its own SSH key to the project, so
"exodus ssh" works on new servers without passwords.

Without a browser (a server, CI): exodus login --token exo_… (a token from the
"API tokens" section), or the EXODUS_TOKEN environment variable.`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if token == "-" {
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				token = strings.TrimSpace(line)
			}
			if token == "" {
				c, start, err := core.StartLogin(ctx, endpoint, "exodus-cli")
				if err != nil {
					return err
				}
				info(i18n.T("Код: %s", "Code: %s"), start.UserCode)
				if noBrowser || openBrowser(start.VerificationURL) != nil {
					info(i18n.T("Откройте в браузере: %s", "Open in the browser: %s"), start.VerificationURL)
				} else {
					info(i18n.T("Открыл браузер. Если не открылся: %s", "Opened the browser. If it did not open: %s"), start.VerificationURL)
				}
				info(i18n.T("Проверьте, что код в браузере тот же, и нажмите «Разрешить доступ». Жду…", "Check that the code in the browser is the same and click \"Allow access\". Waiting…"))
				tok, err := core.PollLogin(ctx, c, start)
				if err != nil {
					return err
				}
				token = tok.Token
			}
			if !strings.HasPrefix(token, "exo_") {
				return errors.New(i18n.T("токен выглядит как exo_…; создайте его в панели, раздел «API-токены»", "a token looks like exo_…; create one in the panel, under \"API tokens\""))
			}
			s, name, err := core.SaveLogin(ctx, endpoint, token, "exodus-cli")
			if s == nil {
				return err
			}
			if err != nil {
				info(i18n.T("Внимание: %v", "Warning: %v"), err)
			}
			info(i18n.T("Готово: проект «%s» (вход сохранён как %q).", "Done: project \"%s\" (login saved as %q)."), s.Project, name)
			info(i18n.T("Дальше: exodus server create web --plan lc-1, потом exodus ssh web", "Next: exodus server create web --plan lc-1, then exodus ssh web"))
			return nil
		},
	}
	c.Flags().StringVar(&token, "token", "", i18n.T("API-токен exo_… вместо браузера («-» — прочитать из stdin)", "an exo_… API token instead of the browser (\"-\" reads it from stdin)"))
	c.Flags().StringVar(&endpoint, "endpoint", "", i18n.T("адрес API (по умолчанию https://exodus.host/api/v1)", "API address (default https://exodus.host/api/v1)"))
	c.Flags().BoolVar(&noBrowser, "no-browser", false, i18n.T("не открывать браузер, только показать ссылку", "do not open the browser, only print the link"))
	return c
}

func logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: i18n.T("Забыть текущий вход (токен остаётся в панели, удалите его там)", "Forget the current login (the token stays in the panel, delete it there)"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			name, c, err := cfg.Active(g.context)
			if err != nil {
				return err
			}
			if c == nil {
				info(i18n.T("Вход не сохранён.", "No saved login."))
				return nil
			}
			delete(cfg.Contexts, name)
			if cfg.Current == name {
				cfg.Current = ""
				if names := cfg.Names(); len(names) > 0 {
					cfg.Current = names[0]
				}
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			info(i18n.T("Вход %q удалён. Токен в панели остался: удалите его в разделе «API-токены», если он больше не нужен.", "Login %q removed. The token is still in the panel: delete it under \"API tokens\" if you no longer need it."), name)
			return nil
		},
	}
}

func whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: i18n.T("Проект, токен и баланс", "Project, token and balance"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			tok, err := s.API.Init(ctx)
			if err != nil {
				return core.Explain(err)
			}
			bill, err := s.API.Billing(ctx)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), map[string]any{
					"project_id": tok.ProjectID, "project_name": tok.ProjectName, "token_name": tok.Name,
					"context": s.Name, "endpoint": s.API.Endpoint(), "billing": bill,
				})
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, i18n.T("Проект:  %s (%s)\n", "Project: %s (%s)\n"), tok.ProjectName, tok.ProjectID)
			fmt.Fprintf(w, i18n.T("Токен:   %s\n", "Token:   %s\n"), tok.Name)
			if s.Name != "" {
				fmt.Fprintf(w, i18n.T("Вход:    %s\n", "Login:   %s\n"), s.Name)
			} else {
				fmt.Fprintln(w, i18n.T("Вход:    из EXODUS_TOKEN", "Login:   from EXODUS_TOKEN"))
			}
			fmt.Fprintf(w, i18n.T("Баланс:  %s, расход %s/ч (~%s/мес)\n", "Balance: %s, spending %s/h (~%s/mo)\n"), rub(bill.Balance), rub(bill.Hourly), rub(bill.Monthly))
			if bill.Suspended {
				fmt.Fprintln(w, i18n.T("Внимание: баланс отрицательный, серверы остановлены. Пополните баланс в панели.", "Warning: the balance is negative and servers are stopped. Top up the balance in the panel."))
			}
			return nil
		},
	}
}

func contextCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "context",
		Aliases: []string{"ctx"},
		Short:   i18n.T("Сохранённые входы (по одному на проект)", "Saved logins (one per project)"),
	}
	c.AddCommand(&cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   i18n.T("Список входов", "List logins"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if jsonOut() {
				type row struct {
					Name, ProjectID, ProjectName, Endpoint string
					Current                                bool
				}
				var rows []row
				for _, n := range cfg.Names() {
					c := cfg.Contexts[n]
					rows = append(rows, row{n, c.ProjectID, c.ProjectName, orDefault(c.Endpoint), n == cfg.Current})
				}
				return printJSON(cmd.OutOrStdout(), rows)
			}
			if len(cfg.Contexts) == 0 {
				info(i18n.T("Входов нет: exodus login", "No logins: exodus login"))
				return nil
			}
			rows := [][]string{{"", i18n.T("ВХОД", "LOGIN"), i18n.T("ПРОЕКТ", "PROJECT"), "API"}}
			for _, n := range cfg.Names() {
				c := cfg.Contexts[n]
				mark := ""
				if n == cfg.Current {
					mark = "*"
				}
				rows = append(rows, []string{mark, n, c.ProjectName, orDefault(c.Endpoint)})
			}
			table(cmd.OutOrStdout(), rows)
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:   i18n.T("use <вход>", "use <login>"),
		Short: i18n.T("Сделать вход текущим", "Make a login the current one"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if _, _, err := cfg.Active(args[0]); err != nil {
				return err
			}
			cfg.Current = args[0]
			if err := cfg.Save(); err != nil {
				return err
			}
			info(i18n.T("Текущий вход: %s (проект «%s»)", "Current login: %s (project \"%s\")"), args[0], cfg.Contexts[args[0]].ProjectName)
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:     i18n.T("rm <вход>", "rm <login>"),
		Aliases: []string{"remove"},
		Short:   i18n.T("Удалить сохранённый вход", "Remove a saved login"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g.context = args[0]
			return logoutCmd().RunE(cmd, nil)
		},
	})
	return c
}

func orDefault(endpoint string) string {
	if endpoint == "" {
		return api.DefaultEndpoint
	}
	return endpoint
}
