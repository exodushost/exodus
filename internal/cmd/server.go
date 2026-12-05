package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/i18n"
)

func serverCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "server",
		Aliases: []string{"servers", "srv"},
		Short:   i18n.T("Серверы: создать, список, включить, изменить размер, удалить", "Servers: create, list, power, change plan, delete"),
	}
	c.AddCommand(serverLsCmd(), serverShowCmd(), serverCreateCmd(), serverRmCmd(),
		powerCmd("start", i18n.T("Включить сервер", "Start the server")), powerCmd("shutdown", i18n.T("Выключить через ОС (мягко)", "Shut down through the OS (gracefully)")),
		powerCmd("stop", i18n.T("Выключить сразу, как кнопкой питания", "Power off at once, like the power button")), powerCmd("reboot", i18n.T("Перезагрузить", "Reboot")),
		serverResizeCmd(), serverPasswordCmd(), serverHistoryCmd(), serverAuthorizeCmd())
	return c
}

func ramGB(s *api.Server) int64 { return s.RAMMB / 1024 }

// sizeOf is the plan name, or vCPU/RAM/disk for servers made before plans.
func sizeOf(s *api.Server) string {
	if s.PlanName != nil && *s.PlanName != "" {
		return *s.PlanName
	}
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
		Short:   i18n.T("Список серверов", "List servers"),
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
				info(i18n.T("Серверов нет. Создать: exodus server create web --plan lc-1 (тарифы: exodus catalog)", "No servers. Create one: exodus server create web --plan lc-1 (plans: exodus catalog)"))
				return nil
			}
			rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("СТАТУС", "STATUS"), i18n.T("ТАРИФ", "PLAN"), i18n.T("ОБРАЗ", "IMAGE"), i18n.T("РЕГИОН", "REGION"), "SSH", "ID"}}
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
	fmt.Fprintf(w, i18n.T("Имя:       %s\n", "Name:      %s\n"), srv.Name)
	fmt.Fprintf(w, "ID:        %s\n", srv.ID)
	fmt.Fprintf(w, i18n.T("Статус:    %s\n", "Status:    %s\n"), srv.Status)
	if srv.PlanName != nil {
		fmt.Fprintf(w, i18n.T("Тариф:     %s %s\n", "Plan:      %s %s\n"), core.TierName(deref(srv.PlanTier)), *srv.PlanName)
	}
	fmt.Fprintf(w, i18n.T("Размер:    %s, %d ГБ RAM, %d ГБ диск\n", "Size:      %s, %d GB RAM, %d GB disk\n"), core.CPULabel(srv.VCPU, srv.Dedicated), ramGB(srv), srv.DiskGB)
	if srv.NetMbps > 0 {
		fmt.Fprintf(w, i18n.T("Порт:      %s\n", "Port:      %s\n"), core.PortSpeed(srv.NetMbps))
	}
	if srv.TrafficQuotaTB != nil {
		fmt.Fprintf(w, i18n.T("Трафик:    %s из %d ТБ за месяц (исходящий)\n", "Traffic:   %s of %d TB this month (outbound)\n"), core.Traffic(srv.TrafficUsedBytes), *srv.TrafficQuotaTB)
		if srv.Throttled {
			fmt.Fprintln(w, i18n.T("           квота исчерпана: порт 100 Мбит/с до 1-го числа", "           quota used up: the port is 100 Mbit/s until the 1st"))
		}
	}
	fmt.Fprintf(w, i18n.T("Образ:     %s\n", "Image:     %s\n"), srv.ImageName)
	fmt.Fprintf(w, i18n.T("Регион:    %s (%s)\n", "Region:    %s (%s)\n"), srv.RegionName, srv.RegionID)
	if host, port, ok := srv.SSHAddress(); ok {
		fmt.Fprintf(w, i18n.T("SSH:       ssh -p %d root@%s   (или: exodus ssh %s)\n", "SSH:       ssh -p %d root@%s   (or: exodus ssh %s)\n"), port, host, srv.Name)
		if !srv.SSHAvailable {
			fmt.Fprintln(w, i18n.T("           сейчас недоступен: агент ноды не отвечает", "           unavailable right now: the node agent is not responding"))
		}
	}
	if ip := net.ParseIP(srv.PrivateIP); ip != nil && !ip.IsPrivate() {
		fmt.Fprintf(w, i18n.T("IP:        %s (публичный; ssh root@%s)\n", "IP:        %s (public; ssh root@%s)\n"), srv.PrivateIP, srv.PrivateIP)
	} else {
		fmt.Fprintf(w, i18n.T("Внутр. IP: %s\n", "Inner IP:  %s\n"), srv.PrivateIP)
	}
	if srv.VPCID != nil {
		fmt.Fprintf(w, "VPC:       %s, %s\n", deref(srv.VPCName), deref(srv.VPCIP))
	}
	if len(srv.FirewallIDs) > 0 {
		fmt.Fprintf(w, "Firewall:  %s\n", strings.Join(srv.FirewallIDs, ", "))
	}
	if srv.LastError != nil && *srv.LastError != "" {
		fmt.Fprintf(w, i18n.T("Ошибка:    %s\n", "Error:     %s\n"), *srv.LastError)
	}
	if srv.NetworkBlocked {
		fmt.Fprintln(w, i18n.T("Сеть сервера отключена администратором.", "The server's network was turned off by an administrator."))
	}
	if srv.AdminSuspended {
		fmt.Fprintln(w, i18n.T("Сервер приостановлен администратором.", "The server was suspended by an administrator."))
	}
	fmt.Fprintf(w, i18n.T("Создан:    %s\n", "Created:   %s\n"), srv.CreatedAt.Local().Format("02.01.2006 15:04"))
}

func serverShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     i18n.T("show <сервер>", "show <server>"),
		Aliases: []string{"get", "info"},
		Short:   i18n.T("Подробности о сервере", "Server details"),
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
	var noWait bool
	c := &cobra.Command{
		Use:   i18n.T("create <имя>", "create <name>"),
		Short: i18n.T("Создать сервер и дождаться запуска", "Create a server and wait for it to start"),
		Long: i18n.T(`Создаёт сервер и ждёт, пока он запустится (обычно меньше минуты).
SSH-ключ CLI добавляется сам, так что сразу работает «exodus ssh <имя>».
Root-пароль показывается один раз.

Тариф задаётся --plan (по умолчанию lc-1); тарифы и цены: exodus catalog.`, `Creates a server and waits until it starts (usually under a minute).
The CLI's SSH key is added automatically, so "exodus ssh <name>" works right away.
The root password is shown once.

The plan is set with --plan (lc-1 by default); plans and prices: exodus catalog.`),
		Example: `  exodus server create web --plan lc-3
  exodus server create db --plan tb-3 --image debian-13 --firewall db --vpc backend`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			o.Name = args[0]
			o.Wait = !noWait
			if o.Wait {
				info(i18n.T("Создаю %s (тариф %s)…", "Creating %s (plan %s)…"), o.Name, o.Plan)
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
				info(i18n.T("Сервер %s создан, но не запустился: %v", "Server %s was created but did not start: %v"), srv.Name, err)
				return err
			}
			w := cmd.OutOrStdout()
			if o.Wait {
				info(i18n.T("%s запущен, жду SSH (на новом сервере около минуты)…", "%s is running, waiting for SSH (about a minute on a new server)…"), srv.Name)
				if core.WaitSSH(cmd.Context(), srv, 3*time.Minute) {
					fmt.Fprintf(w, i18n.T("%s готов за %d с. Подключиться: exodus ssh %s\n", "%s is ready in %d s. Connect: exodus ssh %s\n"), srv.Name, int(time.Since(start).Seconds()), srv.Name)
				} else {
					fmt.Fprintf(w, i18n.T("%s запущен, но SSH пока не отвечает. Попробуйте через минуту: exodus ssh %s\n", "%s is running, but SSH is not responding yet. Try in a minute: exodus ssh %s\n"), srv.Name, srv.Name)
				}
			} else {
				fmt.Fprintf(w, i18n.T("%s создаётся (статус: exodus server show %s)\n", "%s is being created (status: exodus server show %s)\n"), srv.Name, srv.Name)
			}
			if password != "" {
				fmt.Fprintf(w, i18n.T("Root-пароль (показан один раз): %s\n", "Root password (shown once): %s\n"), password)
			}
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&o.Plan, "plan", core.DefaultPlan, i18n.T("тариф, например lc-3, tb-2, tt-1 (exodus catalog)", "plan, for example lc-3, tb-2, tt-1 (exodus catalog)"))
	f.StringVar(&o.Image, "image", core.DefaultImage, i18n.T("образ (exodus catalog)", "image (exodus catalog)"))
	f.StringVar(&o.Region, "region", "", i18n.T("регион; по умолчанию первый доступный", "region; the first available one by default"))
	f.StringSliceVar(&o.SSHKeys, "ssh-key", nil, i18n.T("ещё SSH-ключи проекта (имя или id), можно несколько", "more of the project's SSH keys (name or id), repeatable"))
	f.StringSliceVar(&o.Firewalls, "firewall", nil, i18n.T("firewall (имя или id), можно несколько", "firewall (name or id), repeatable"))
	f.StringVar(&o.VPC, "vpc", "", i18n.T("подключить к сети VPC (имя или id)", "attach to a VPC network (name or id)"))
	f.BoolVar(&o.NoCLIKey, "no-cli-key", false, i18n.T("не добавлять SSH-ключ CLI", "do not add the CLI's SSH key"))
	f.BoolVar(&noWait, "no-wait", false, i18n.T("не ждать запуска", "do not wait for the start"))
	return c
}

func serverRmCmd() *cobra.Command {
	var noWait bool
	c := &cobra.Command{
		Use:     i18n.T("rm <сервер>", "rm <server>"),
		Aliases: []string{"delete", "remove"},
		Short:   i18n.T("Удалить сервер вместе с диском и снапшотами", "Delete a server with its disk and snapshots"),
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
			if err := confirm(fmt.Sprintf(i18n.T("Удалить сервер %s (%s) со всеми данными?", "Delete server %s (%s) with all its data?"), srv.Name, srv.ID)); err != nil {
				return err
			}
			if err := s.API.DeleteServer(ctx, srv.ID); err != nil {
				return core.Explain(err)
			}
			if !noWait {
				info(i18n.T("Удаляю %s…", "Deleting %s…"), srv.Name)
				if err := s.API.WaitServerGone(ctx, srv.ID); err != nil {
					return err
				}
			}
			info(i18n.T("Сервер %s удалён.", "Server %s deleted."), srv.Name)
			return nil
		},
	}
	c.Flags().BoolVar(&noWait, "no-wait", false, i18n.T("не ждать окончания удаления", "do not wait for the deletion to finish"))
	return c
}

func powerCmd(action, short string) *cobra.Command {
	var noWait bool
	c := &cobra.Command{
		Use:   action + i18n.T(" <сервер>", " <server>"),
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
				if err := confirm(fmt.Sprintf(i18n.T("Выключить %s без завершения работы ОС? Несохранённые данные пропадут.", "Power off %s without shutting the OS down? Unsaved data will be lost."), srv.Name)); err != nil {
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
	c.Flags().BoolVar(&noWait, "no-wait", false, i18n.T("не ждать окончания", "do not wait for it to finish"))
	return c
}

func serverResizeCmd() *cobra.Command {
	var plan string
	c := &cobra.Command{
		Use:   i18n.T("resize <сервер> --plan <тариф>", "resize <server> --plan <plan>"),
		Short: i18n.T("Сменить тариф в пределах линейки (диск только растёт)", "Change the plan within its tier (the disk only grows)"),
		Long: i18n.T(`Переводит сервер на другой тариф той же линейки (Low Cost, Turbo или Titan).
Диск можно только увеличить. Если меняются CPU или RAM, запущенный сервер
выключается через ОС, меняет тариф и включается снова (около минуты простоя).`, `Moves the server to another plan of the same tier (Low Cost, Turbo or Titan).
The disk can only grow. If CPU or RAM change, a running server is shut down
through the OS, changes its plan and starts again (about a minute of downtime).`),
		Example: "  exodus server resize web --plan lc-4",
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
			cat, err := s.API.Catalog(ctx)
			if err != nil {
				return core.Explain(err)
			}
			p, err := core.FindPlan(cat, plan)
			if err != nil {
				return err
			}
			if (p.VCPU != srv.VCPU || p.RAMGB != ramGB(srv) || p.Dedicated) && srv.Status == "running" {
				if err := confirm(fmt.Sprintf(i18n.T("Для смены тарифа сервер %s может быть перезапущен. Продолжить?", "Server %s may be restarted to change the plan. Continue?"), srv.Name)); err != nil {
					return err
				}
			}
			out, err := s.Resize(ctx, srv, p.ID, func(step string) { info("%s: %s…", srv.Name, step) })
			if err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), out)
			}
			info(i18n.T("%s: тариф %s, статус %s", "%s: plan %s, status %s"), out.Name, sizeOf(out), out.Status)
			return nil
		},
	}
	c.Flags().StringVar(&plan, "plan", "", i18n.T("новый тариф той же линейки (exodus catalog)", "the new plan of the same tier (exodus catalog)"))
	_ = c.MarkFlagRequired("plan")
	return c
}

func serverPasswordCmd() *cobra.Command {
	var stdin bool
	c := &cobra.Command{
		Use:   i18n.T("password <сервер>", "password <server>"),
		Short: i18n.T("Сменить root-пароль (сервер должен быть запущен)", "Change the root password (the server must be running)"),
		Long:  i18n.T("Пароль спрашивается в терминале; с --stdin читается из stdin. В аргументах его не передать: он попал бы в историю shell.", "The password is asked for in the terminal; with --stdin it is read from stdin. It cannot be passed as an argument: it would end up in the shell history."),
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
				fmt.Fprint(os.Stderr, i18n.T("Новый пароль: ", "New password: "))
				p1, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				fmt.Fprint(os.Stderr, i18n.T("Ещё раз: ", "Again: "))
				p2, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				if string(p1) != string(p2) {
					return errors.New(i18n.T("пароли не совпали", "the passwords do not match"))
				}
				password = string(p1)
			}
			if err := s.API.SetRootPassword(ctx, srv.ID, password); err != nil {
				return core.Explain(err)
			}
			info(i18n.T("Пароль root на %s изменён.", "The root password on %s was changed."), srv.Name)
			return nil
		},
	}
	c.Flags().BoolVar(&stdin, "stdin", false, i18n.T("прочитать пароль из stdin", "read the password from stdin"))
	return c
}

func serverHistoryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   i18n.T("history <сервер>", "history <server>"),
		Short: i18n.T("Журнал действий с сервером", "Log of actions on the server"),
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
			rows := [][]string{{i18n.T("КОГДА", "WHEN"), i18n.T("ДЕЙСТВИЕ", "ACTION"), i18n.T("СТАТУС", "STATUS"), i18n.T("КТО", "WHO"), i18n.T("ОШИБКА", "ERROR")}}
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
		Use:   i18n.T("authorize <сервер>", "authorize <server>"),
		Short: i18n.T("Добавить SSH-ключ CLI на уже созданный сервер", "Add the CLI's SSH key to an existing server"),
		Long: i18n.T(`Дописывает SSH-ключ CLI в /root/.ssh/authorized_keys на запущенном сервере
через гостевой агент: пароль и SSH для этого не нужны. Полезно для серверов,
созданных в панели или до первого «exodus login».`, `Appends the CLI's SSH key to /root/.ssh/authorized_keys on a running server
through the guest agent: no password or SSH is needed. Useful for servers
created in the panel or before the first "exodus login".`),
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
			info(i18n.T("Ключ CLI добавлен на %s. Подключиться: exodus ssh %s", "The CLI key was added to %s. Connect: exodus ssh %s"), srv.Name, srv.Name)
			return nil
		},
	}
}

// parsePort reads a TCP port.
func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf(i18n.T("порт %q: нужно число от 1 до 65535", "port %q: a number from 1 to 65535 is needed"), s)
	}
	return n, nil
}
