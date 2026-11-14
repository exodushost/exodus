package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
)

func serverCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "server",
		Aliases: []string{"servers", "srv"},
		Short:   "Серверы: создать, список, включить, изменить размер, удалить",
	}
	c.AddCommand(serverLsCmd(), serverShowCmd(), serverCreateCmd(), serverRmCmd(),
		powerCmd("start", "Включить сервер"), powerCmd("shutdown", "Выключить через ОС (мягко)"),
		powerCmd("stop", "Выключить сразу, как кнопкой питания"), powerCmd("reboot", "Перезагрузить"),
		serverResizeCmd(), serverPasswordCmd(), serverHistoryCmd(), serverAuthorizeCmd())
	return c
}

func ramGB(s *api.Server) int64 { return s.RAMMB / 1024 }

func sizeOf(s *api.Server) string {
	return fmt.Sprintf("%d/%d/%d", s.VCPU, ramGB(s), s.DiskGB)
}

func sshHint(s *api.Server) string {
	if host, port, ok := s.SSHAddress(); ok {
		return fmt.Sprintf("%s:%d", host, port)
	}
	return "—"
}

func serverLsCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "Список серверов",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			all, err := s.API.Servers(cmd.Context())
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), all)
			}
			if len(all) == 0 {
				info("Серверов нет. Создать: exodus server create web --size 1/1/20")
				return nil
			}
			rows := [][]string{{"ИМЯ", "СТАТУС", "РАЗМЕР", "ОБРАЗ", "РЕГИОН", "SSH", "ID"}}
			for i := range all {
				srv := &all[i]
				rows = append(rows, []string{srv.Name, srv.Status, sizeOf(srv), srv.ImageID, srv.RegionID, sshHint(srv), srv.ID})
			}
			table(cmd.OutOrStdout(), rows)
			return nil
		},
	}
}

func printServer(w io.Writer, srv *api.Server) {
	fmt.Fprintf(w, "Имя:       %s\n", srv.Name)
	fmt.Fprintf(w, "ID:        %s\n", srv.ID)
	fmt.Fprintf(w, "Статус:    %s\n", srv.Status)
	fmt.Fprintf(w, "Размер:    %d vCPU, %d ГБ RAM, %d ГБ диск\n", srv.VCPU, ramGB(srv), srv.DiskGB)
	fmt.Fprintf(w, "Образ:     %s\n", srv.ImageName)
	fmt.Fprintf(w, "Регион:    %s (%s)\n", srv.RegionName, srv.RegionID)
	if host, port, ok := srv.SSHAddress(); ok {
		fmt.Fprintf(w, "SSH:       ssh -p %d root@%s   (или: exodus ssh %s)\n", port, host, srv.Name)
		if !srv.SSHAvailable {
			fmt.Fprintln(w, "           сейчас недоступен: агент ноды не отвечает")
		}
	}
	fmt.Fprintf(w, "Внутр. IP: %s\n", srv.PrivateIP)
	if srv.VPCID != nil {
		fmt.Fprintf(w, "VPC:       %s, %s\n", deref(srv.VPCName), deref(srv.VPCIP))
	}
	if len(srv.FirewallIDs) > 0 {
		fmt.Fprintf(w, "Firewall:  %s\n", strings.Join(srv.FirewallIDs, ", "))
	}
	if srv.LastError != nil && *srv.LastError != "" {
		fmt.Fprintf(w, "Ошибка:    %s\n", *srv.LastError)
	}
	if srv.NetworkBlocked {
		fmt.Fprintln(w, "Сеть сервера отключена администратором.")
	}
	if srv.AdminSuspended {
		fmt.Fprintln(w, "Сервер приостановлен администратором.")
	}
	fmt.Fprintf(w, "Создан:    %s\n", srv.CreatedAt.Local().Format("02.01.2006 15:04"))
}

func serverShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show <сервер>",
		Aliases: []string{"get", "info"},
		Short:   "Подробности о сервере",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			srv, err := s.ResolveServer(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), srv)
			}
			printServer(cmd.OutOrStdout(), srv)
			return nil
		},
	}
}

func serverCreateCmd() *cobra.Command {
	var o core.CreateOptions
	var size string
	var noWait bool
	c := &cobra.Command{
		Use:   "create <имя>",
		Short: "Создать сервер и дождаться запуска",
		Long: `Создаёт сервер и ждёт, пока он запустится (обычно меньше минуты).
SSH-ключ CLI добавляется сам, так что сразу работает «exodus ssh <имя>».
Root-пароль показывается один раз.

Размер — vCPU/RAM_ГБ/диск_ГБ; варианты и цены: exodus catalog.`,
		Example: `  exodus server create web --size 2/4/40
  exodus server create db --size 4/8/100 --image debian-12 --firewall db --vpc backend`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			if o.VCPU, o.RAMGB, o.DiskGB, err = core.ParseSize(size); err != nil {
				return err
			}
			o.Name = args[0]
			o.Wait = !noWait
			if o.Wait {
				info("Создаю %s (%s)…", o.Name, size)
			}
			start := time.Now()
			srv, password, err := s.CreateServer(cmd.Context(), o)
			if srv == nil {
				return err
			}
			if jsonOut() {
				out := map[string]any{"server": srv, "root_password": password}
				if perr := printJSON(cmd.OutOrStdout(), out); perr != nil {
					return perr
				}
				return err
			}
			if err != nil {
				info("Сервер %s создан, но не запустился: %v", srv.Name, err)
				return err
			}
			w := cmd.OutOrStdout()
			if o.Wait {
				info("%s запущен, жду SSH (на новом сервере около минуты)…", srv.Name)
				if core.WaitSSH(cmd.Context(), srv, 3*time.Minute) {
					fmt.Fprintf(w, "%s готов за %d с. Подключиться: exodus ssh %s\n", srv.Name, int(time.Since(start).Seconds()), srv.Name)
				} else {
					fmt.Fprintf(w, "%s запущен, но SSH пока не отвечает. Попробуйте через минуту: exodus ssh %s\n", srv.Name, srv.Name)
				}
			} else {
				fmt.Fprintf(w, "%s создаётся (статус: exodus server show %s)\n", srv.Name, srv.Name)
			}
			if password != "" {
				fmt.Fprintf(w, "Root-пароль (показан один раз): %s\n", password)
			}
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&size, "size", "1/1/20", "vCPU/RAM_ГБ/диск_ГБ")
	f.StringVar(&o.Image, "image", core.DefaultImage, "образ (exodus catalog)")
	f.StringVar(&o.Region, "region", "", "регион; по умолчанию первый доступный")
	f.StringSliceVar(&o.SSHKeys, "ssh-key", nil, "ещё SSH-ключи проекта (имя или id), можно несколько")
	f.StringSliceVar(&o.Firewalls, "firewall", nil, "firewall (имя или id), можно несколько")
	f.StringVar(&o.VPC, "vpc", "", "подключить к сети VPC (имя или id)")
	f.BoolVar(&o.NoCLIKey, "no-cli-key", false, "не добавлять SSH-ключ CLI")
	f.BoolVar(&noWait, "no-wait", false, "не ждать запуска")
	return c
}

func serverRmCmd() *cobra.Command {
	var noWait bool
	c := &cobra.Command{
		Use:     "rm <сервер>",
		Aliases: []string{"delete", "remove"},
		Short:   "Удалить сервер вместе с диском и снапшотами",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			if err := confirm(fmt.Sprintf("Удалить сервер %s (%s) со всеми данными?", srv.Name, srv.ID)); err != nil {
				return err
			}
			if err := s.API.DeleteServer(ctx, srv.ID); err != nil {
				return core.Explain(err)
			}
			if !noWait {
				info("Удаляю %s…", srv.Name)
				if err := s.API.WaitServerGone(ctx, srv.ID); err != nil {
					return err
				}
			}
			info("Сервер %s удалён.", srv.Name)
			return nil
		},
	}
	c.Flags().BoolVar(&noWait, "no-wait", false, "не ждать окончания удаления")
	return c
}

func powerCmd(action, short string) *cobra.Command {
	var noWait bool
	c := &cobra.Command{
		Use:   action + " <сервер>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			if action == "stop" {
				if err := confirm(fmt.Sprintf("Выключить %s без завершения работы ОС? Несохранённые данные пропадут.", srv.Name)); err != nil {
					return err
				}
			}
			out, err := s.Power(ctx, srv, action, !noWait)
			if err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), out)
			}
			info("%s: %s", out.Name, out.Status)
			return nil
		},
	}
	c.Flags().BoolVar(&noWait, "no-wait", false, "не ждать окончания")
	return c
}

func serverResizeCmd() *cobra.Command {
	var size string
	c := &cobra.Command{
		Use:   "resize <сервер> --size vCPU/RAM/диск",
		Short: "Изменить размер (CPU и RAM — с перезапуском, диск только растёт)",
		Long: `Меняет vCPU, RAM и диск. Для смены CPU или RAM запущенный сервер
выключается через ОС, меняет размер и включается снова (около минуты простоя).
Диск можно только увеличить.`,
		Example: "  exodus server resize web --size 4/8/80",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			vcpu, ram, disk, err := core.ParseSize(size)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			if (vcpu != srv.VCPU || ram != ramGB(srv)) && srv.Status == "running" {
				if err := confirm(fmt.Sprintf("Для смены CPU/RAM сервер %s будет перезапущен. Продолжить?", srv.Name)); err != nil {
					return err
				}
			}
			out, err := s.Resize(ctx, srv, vcpu, ram, disk, func(step string) { info("%s: %s…", srv.Name, step) })
			if err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), out)
			}
			info("%s: %s, статус %s", out.Name, sizeOf(out), out.Status)
			return nil
		},
	}
	c.Flags().StringVar(&size, "size", "", "новый размер vCPU/RAM_ГБ/диск_ГБ")
	_ = c.MarkFlagRequired("size")
	return c
}

func serverPasswordCmd() *cobra.Command {
	var stdin bool
	c := &cobra.Command{
		Use:   "password <сервер>",
		Short: "Сменить root-пароль (сервер должен быть запущен)",
		Long:  "Пароль спрашивается в терминале; с --stdin читается из stdin. В аргументах его не передать: он попал бы в историю shell.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			var password string
			if stdin || !isTerminal() {
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				password = strings.TrimRight(line, "\r\n")
			} else {
				fmt.Fprint(os.Stderr, "Новый пароль: ")
				p1, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				fmt.Fprint(os.Stderr, "Ещё раз: ")
				p2, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				if string(p1) != string(p2) {
					return fmt.Errorf("пароли не совпали")
				}
				password = string(p1)
			}
			if err := s.API.SetRootPassword(ctx, srv.ID, password); err != nil {
				return core.Explain(err)
			}
			info("Пароль root на %s изменён.", srv.Name)
			return nil
		},
	}
	c.Flags().BoolVar(&stdin, "stdin", false, "прочитать пароль из stdin")
	return c
}

func serverHistoryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "history <сервер>",
		Short: "Журнал действий с сервером",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			acts, err := s.API.ServerHistory(ctx, srv.ID)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), acts)
			}
			rows := [][]string{{"КОГДА", "ДЕЙСТВИЕ", "СТАТУС", "КТО", "ОШИБКА"}}
			for _, a := range acts {
				rows = append(rows, []string{a.CreatedAt.Local().Format("02.01 15:04:05"), a.Kind, a.Status, orDash(deref(a.UserEmail)), deref(a.Error)})
			}
			table(cmd.OutOrStdout(), rows)
			return nil
		},
	}
}

func serverAuthorizeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "authorize <сервер>",
		Short: "Добавить SSH-ключ CLI на уже созданный сервер",
		Long: `Дописывает SSH-ключ CLI в /root/.ssh/authorized_keys на запущенном сервере
через гостевой агент: пароль и SSH для этого не нужны. Полезно для серверов,
созданных в панели или до первого «exodus login».`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, args[0])
			if err != nil {
				return err
			}
			if err := s.Authorize(ctx, srv); err != nil {
				return err
			}
			info("Ключ CLI добавлен на %s. Подключиться: exodus ssh %s", srv.Name, srv.Name)
			return nil
		},
	}
}

// parsePort reads a TCP port.
func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("порт %q: нужно число от 1 до 65535", s)
	}
	return n, nil
}
