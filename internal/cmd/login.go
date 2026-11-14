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
)

func loginCmd() *cobra.Command {
	var token, endpoint string
	var noBrowser bool
	c := &cobra.Command{
		Use:   "login",
		Short: "Войти: подтвердить доступ в браузере",
		Long: `Открывает панель exodus.host: выберите проект и нажмите «Разрешить».
CLI получит свой API-токен и добавит в проект собственный SSH-ключ, чтобы
«exodus ssh» работал на новых серверах без паролей.

Без браузера (сервер, CI): exodus login --token exo_… (токен из раздела
«API-токены»), или переменная окружения EXODUS_TOKEN.`,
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
				info("Код: %s", start.UserCode)
				if noBrowser || openBrowser(start.VerificationURL) != nil {
					info("Откройте в браузере: %s", start.VerificationURL)
				} else {
					info("Открыл браузер. Если не открылся: %s", start.VerificationURL)
				}
				info("Проверьте, что код в браузере тот же, и нажмите «Разрешить». Жду…")
				tok, err := core.PollLogin(ctx, c, start)
				if err != nil {
					return err
				}
				token = tok.Token
			}
			if !strings.HasPrefix(token, "exo_") {
				return errors.New("токен выглядит как exo_…; создайте его в панели, раздел «API-токены»")
			}
			s, name, err := core.SaveLogin(ctx, endpoint, token, "exodus-cli")
			if s == nil {
				return err
			}
			if err != nil {
				info("Внимание: %v", err)
			}
			info("Готово: проект «%s» (вход сохранён как %q).", s.Project, name)
			info("Дальше: exodus server create web --size 1/1/20, потом exodus ssh web")
			return nil
		},
	}
	c.Flags().StringVar(&token, "token", "", "API-токен exo_… вместо браузера («-» — прочитать из stdin)")
	c.Flags().StringVar(&endpoint, "endpoint", "", "адрес API (по умолчанию https://exodus.host/api/v1)")
	c.Flags().BoolVar(&noBrowser, "no-browser", false, "не открывать браузер, только показать ссылку")
	return c
}

func logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Забыть текущий вход (токен остаётся в панели, удалите его там)",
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
				info("Вход не сохранён.")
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
			info("Вход %q удалён. Токен в панели остался: удалите его в разделе «API-токены», если он больше не нужен.", name)
			return nil
		},
	}
}

func whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Проект, токен и баланс",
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
			fmt.Fprintf(w, "Проект:  %s (%s)\n", tok.ProjectName, tok.ProjectID)
			fmt.Fprintf(w, "Токен:   %s\n", tok.Name)
			if s.Name != "" {
				fmt.Fprintf(w, "Вход:    %s\n", s.Name)
			} else {
				fmt.Fprintln(w, "Вход:    из EXODUS_TOKEN")
			}
			fmt.Fprintf(w, "Баланс:  %s, расход %s/ч (~%s/мес)\n", rub(bill.Balance), rub(bill.Hourly), rub(bill.Monthly))
			if bill.Suspended {
				fmt.Fprintln(w, "Внимание: баланс отрицательный, серверы остановлены. Пополните баланс в панели.")
			}
			return nil
		},
	}
}

func contextCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "context",
		Aliases: []string{"ctx"},
		Short:   "Сохранённые входы (по одному на проект)",
	}
	c.AddCommand(&cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "Список входов",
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
				info("Входов нет: exodus login")
				return nil
			}
			rows := [][]string{{"", "ВХОД", "ПРОЕКТ", "API"}}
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
		Use:   "use <вход>",
		Short: "Сделать вход текущим",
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
			info("Текущий вход: %s (проект «%s»)", args[0], cfg.Contexts[args[0]].ProjectName)
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:     "rm <вход>",
		Aliases: []string{"remove"},
		Short:   "Удалить сохранённый вход",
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
