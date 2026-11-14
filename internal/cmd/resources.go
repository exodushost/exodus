package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
)

func lsCmd(short string, run func(cmd *cobra.Command, s *core.Session) error) *cobra.Command {
	return &cobra.Command{
		Use: "ls", Aliases: []string{"list"}, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			return run(cmd, s)
		},
	}
}

// ── SSH keys ────────────────────────────────────────────────────────────────

func sshKeyCmd() *cobra.Command {
	c := &cobra.Command{Use: "ssh-key", Aliases: []string{"ssh-keys", "key"}, Short: "SSH-ключи проекта"}
	c.AddCommand(lsCmd("Список ключей", func(cmd *cobra.Command, s *core.Session) error {
		keys, err := s.API.SSHKeys(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), keys)
		}
		rows := [][]string{{"ИМЯ", "ОТПЕЧАТОК", "ID"}}
		for _, k := range keys {
			rows = append(rows, []string{k.Name, k.Fingerprint, k.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var name string
	add := &cobra.Command{
		Use:     "add <файл.pub | ->",
		Short:   "Добавить публичный ключ (из файла или stdin)",
		Example: "  exodus ssh-key add ~/.ssh/id_ed25519.pub --name laptop",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			var data []byte
			if args[0] == "-" {
				data, err = io.ReadAll(os.Stdin)
			} else {
				data, err = os.ReadFile(args[0])
			}
			if err != nil {
				return err
			}
			k, err := s.API.CreateSSHKey(cmd.Context(), name, strings.TrimSpace(string(data)))
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), k)
			}
			info("Ключ %s добавлен (%s). Он попадёт на новые серверы с --ssh-key %q.", k.Name, k.Fingerprint, k.Name)
			return nil
		},
	}
	add.Flags().StringVar(&name, "name", "", "название; по умолчанию комментарий ключа")
	c.AddCommand(add, &cobra.Command{
		Use: "rm <ключ>", Aliases: []string{"delete", "remove"}, Short: "Удалить ключ из проекта (с серверов он не пропадёт)",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			keys, err := s.API.SSHKeys(cmd.Context())
			if err != nil {
				return core.Explain(err)
			}
			for _, k := range keys {
				if k.ID == args[0] || k.Name == args[0] || k.Fingerprint == args[0] {
					if err := s.API.DeleteSSHKey(cmd.Context(), k.ID); err != nil {
						return core.Explain(err)
					}
					info("Ключ %s удалён из проекта.", k.Name)
					return nil
				}
			}
			return fmt.Errorf("ключ %q не найден", args[0])
		},
	})
	return c
}

// ── Firewalls ───────────────────────────────────────────────────────────────

// ParseRule reads "proto [ports] [from source]", e.g. "tcp 80,443",
// "tcp 5432 from 10.0.0.0/8", "icmp", "any from 1.2.3.4".
func ParseRule(spec string) (api.Rule, error) {
	f := strings.Fields(spec)
	if len(f) == 0 {
		return api.Rule{}, fmt.Errorf("пустое правило")
	}
	r := api.Rule{Protocol: strings.ToLower(f[0])}
	switch r.Protocol {
	case "tcp", "udp", "icmp", "any":
	default:
		return r, fmt.Errorf("правило %q: протокол tcp, udp, icmp или any", spec)
	}
	f = f[1:]
	if len(f) > 0 && f[0] != "from" {
		p := f[0]
		r.Ports = &p
		f = f[1:]
	}
	if len(f) >= 2 && f[0] == "from" {
		src := f[1]
		r.Source = &src
		f = f[2:]
	}
	if len(f) > 0 {
		return r, fmt.Errorf("правило %q: формат «протокол [порты] [from адрес]», например «tcp 80,443» или «tcp 22 from 1.2.3.4»", spec)
	}
	return r, nil
}

func ruleString(r api.Rule) string {
	s := r.Protocol
	if r.Ports != nil && *r.Ports != "" {
		s += " " + *r.Ports
	}
	if r.Source != nil && *r.Source != "" {
		s += " from " + *r.Source
	}
	return s
}

func parseRules(specs []string) ([]api.Rule, error) {
	rules := []api.Rule{}
	for _, spec := range specs {
		r, err := ParseRule(spec)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, nil
}

func firewallCmd() *cobra.Command {
	c := &cobra.Command{
		Use: "firewall", Aliases: []string{"firewalls", "fw"},
		Short: "Firewall: разрешённый входящий трафик",
		Long: `Firewall — список правил, что разрешено принимать серверу. Правило:
«протокол [порты] [from адрес]»: tcp 22, tcp 80,443, udp 51820, tcp 5432 from
10.20.0.0/24, icmp. Без firewall сервер принимает всё; снаружи сейчас
доступен только SSH-порт, так что правила важны прежде всего внутри VPC.`,
	}
	c.AddCommand(lsCmd("Список firewall", func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Firewalls(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{"ИМЯ", "ПРАВИЛА", "СЕРВЕРЫ", "ID"}}
		for _, f := range all {
			var rules, servers []string
			for _, r := range f.Rules {
				rules = append(rules, ruleString(r))
			}
			for _, srv := range f.Servers {
				servers = append(servers, srv.Name)
			}
			rows = append(rows, []string{f.Name, orDash(strings.Join(rules, "; ")), orDash(strings.Join(servers, ", ")), f.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var createRules []string
	create := &cobra.Command{
		Use: "create <имя> --rule …", Short: "Создать firewall",
		Example: `  exodus firewall create web --rule "tcp 22" --rule "tcp 80,443" --rule icmp`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			rules, err := parseRules(createRules)
			if err != nil {
				return err
			}
			f, err := s.API.CreateFirewall(cmd.Context(), args[0], rules)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), f)
			}
			info("Firewall %s создан. Применить к серверу: exodus firewall attach %s <сервер>", f.Name, f.Name)
			return nil
		},
	}
	create.Flags().StringArrayVar(&createRules, "rule", nil, "правило, можно несколько")
	var setRules []string
	set := &cobra.Command{
		Use: "rules <firewall> --rule …", Short: "Заменить правила firewall",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			f, err := s.ResolveFirewall(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			rules, err := parseRules(setRules)
			if err != nil {
				return err
			}
			out, err := s.API.UpdateFirewall(cmd.Context(), f.ID, f.Name, rules)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), out)
			}
			info("Правила %s обновлены: %d.", f.Name, len(out.Rules))
			return nil
		},
	}
	set.Flags().StringArrayVar(&setRules, "rule", nil, "правило, можно несколько; без правил firewall не пропустит ничего")
	attach := func(add bool) *cobra.Command {
		use, short := "attach <firewall> <сервер>", "Применить firewall к серверу"
		if !add {
			use, short = "detach <firewall> <сервер>", "Снять firewall с сервера"
		}
		return &cobra.Command{
			Use: use, Short: short, Args: cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				ctx := cmd.Context()
				f, err := s.ResolveFirewall(ctx, args[0])
				if err != nil {
					return err
				}
				srv, err := s.ResolveServer(ctx, args[1])
				if err != nil {
					return err
				}
				ids := []string{}
				for _, id := range srv.FirewallIDs {
					if id != f.ID {
						ids = append(ids, id)
					}
				}
				if add {
					ids = append(ids, f.ID)
				}
				if err := s.API.SetServerFirewalls(ctx, srv.ID, ids); err != nil {
					return core.Explain(err)
				}
				info("Firewall на %s: %d шт.", srv.Name, len(ids))
				return nil
			},
		}
	}
	c.AddCommand(create, set, attach(true), attach(false), &cobra.Command{
		Use: "rm <firewall>", Aliases: []string{"delete", "remove"}, Short: "Удалить firewall",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			f, err := s.ResolveFirewall(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := s.API.DeleteFirewall(cmd.Context(), f.ID); err != nil {
				return core.Explain(err)
			}
			info("Firewall %s удалён.", f.Name)
			return nil
		},
	})
	return c
}

// ── VPC ─────────────────────────────────────────────────────────────────────

func vpcCmd() *cobra.Command {
	c := &cobra.Command{
		Use: "vpc", Aliases: []string{"vpcs", "network"},
		Short: "Частные сети VPC между серверами",
		Long:  "VPC — частная сеть между серверами одного региона: у каждого сервера появляется второй интерфейс с адресом из сети.",
	}
	c.AddCommand(lsCmd("Список сетей", func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.VPCs(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{"ИМЯ", "СЕТЬ", "РЕГИОН", "СТАТУС", "СЕРВЕРЫ", "ID"}}
		for _, v := range all {
			var members []string
			for _, m := range v.Servers {
				members = append(members, m.Name+" "+deref(m.VPCIP))
			}
			rows = append(rows, []string{v.Name, v.CIDR, v.RegionID, v.Status, orDash(strings.Join(members, ", ")), v.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var region, cidr string
	create := &cobra.Command{
		Use: "create <имя>", Short: "Создать сеть", Args: cobra.ExactArgs(1),
		Example: "  exodus vpc create backend --region ams --cidr 10.20.0.0/24",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if region == "" {
				cat, err := s.API.Catalog(ctx)
				if err != nil {
					return core.Explain(err)
				}
				for _, r := range cat.Regions {
					if r.Available {
						region = r.ID
						break
					}
				}
			}
			var cidrP *string
			if cidr != "" {
				cidrP = &cidr
			}
			v, err := s.API.CreateVPC(ctx, args[0], region, cidrP)
			if err != nil {
				return core.Explain(err)
			}
			info("Создаю сеть %s…", v.Name)
			if v, err = s.API.WaitVPC(ctx, v.ID, false); err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), v)
			}
			info("Сеть %s (%s) готова. Подключить сервер: exodus vpc attach %s <сервер>", v.Name, v.CIDR, v.Name)
			return nil
		},
	}
	create.Flags().StringVar(&region, "region", "", "регион; по умолчанию первый доступный")
	create.Flags().StringVar(&cidr, "cidr", "", "адреса сети, например 10.20.0.0/24; по умолчанию выбираются сами")
	c.AddCommand(create,
		&cobra.Command{
			Use: "attach <сеть> <сервер>", Short: "Подключить сервер к сети", Args: cobra.ExactArgs(2),
			Long: "Подключение меняет сетевые настройки cloud-init: на работающем сервере адрес появится после перезагрузки.",
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				ctx := cmd.Context()
				v, err := s.ResolveVPC(ctx, args[0])
				if err != nil {
					return err
				}
				srv, err := s.ResolveServer(ctx, args[1])
				if err != nil {
					return err
				}
				if err := s.API.SetServerVPC(ctx, srv.ID, &v.ID); err != nil {
					return core.Explain(err)
				}
				out, err := s.API.WaitServer(ctx, srv.ID, "")
				if err != nil {
					return err
				}
				info("%s подключён к %s, адрес %s", out.Name, v.Name, deref(out.VPCIP))
				return nil
			},
		},
		&cobra.Command{
			Use: "detach <сервер>", Short: "Отключить сервер от сети", Args: cobra.ExactArgs(1),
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
				if err := s.API.SetServerVPC(ctx, srv.ID, nil); err != nil {
					return core.Explain(err)
				}
				info("%s отключён от сети.", srv.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: "rm <сеть>", Aliases: []string{"delete", "remove"}, Short: "Удалить сеть (сначала отключите серверы)",
			Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				ctx := cmd.Context()
				v, err := s.ResolveVPC(ctx, args[0])
				if err != nil {
					return err
				}
				if err := s.API.DeleteVPC(ctx, v.ID); err != nil {
					return core.Explain(err)
				}
				if _, err := s.API.WaitVPC(ctx, v.ID, true); err != nil {
					return err
				}
				info("Сеть %s удалена.", v.Name)
				return nil
			},
		})
	return c
}

// ── Snapshots ───────────────────────────────────────────────────────────────

func waitSnapshot(cmd *cobra.Command, s *core.Session, id string) (*api.Snapshot, error) {
	for {
		all, err := s.API.Snapshots(cmd.Context())
		if err != nil {
			return nil, core.Explain(err)
		}
		var snap *api.Snapshot
		for i := range all {
			if all[i].ID == id {
				snap = &all[i]
			}
		}
		if snap == nil {
			return nil, nil
		}
		switch snap.Status {
		case "ready":
			return snap, nil
		case "error":
			return snap, fmt.Errorf("снапшот %s: %s", snap.Name, deref(snap.LastError))
		}
		select {
		case <-cmd.Context().Done():
			return snap, cmd.Context().Err()
		case <-time.After(api.PollInterval):
		}
	}
}

func snapshotCmd() *cobra.Command {
	c := &cobra.Command{Use: "snapshot", Aliases: []string{"snapshots", "snap"}, Short: "Снапшоты дисков серверов"}
	c.AddCommand(lsCmd("Список снапшотов", func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Snapshots(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{"ИМЯ", "СЕРВЕР", "СТАТУС", "СОЗДАН", "ID"}}
		for _, sn := range all {
			rows = append(rows, []string{sn.Name, sn.ServerName, sn.Status, sn.CreatedAt.Local().Format("02.01.2006 15:04"), sn.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var name string
	create := &cobra.Command{
		Use: "create <сервер>", Short: "Снять снапшот диска сервера", Args: cobra.ExactArgs(1),
		Example: "  exodus snapshot create web --name before-deploy",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			srv, err := s.ResolveServer(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if name == "" {
				name = srv.Name + "-" + time.Now().Format("2006-01-02-1504")
			}
			sn, err := s.API.CreateSnapshot(cmd.Context(), srv.ID, name)
			if err != nil {
				return core.Explain(err)
			}
			info("Снимаю снапшот %s…", sn.Name)
			if sn, err = waitSnapshot(cmd, s, sn.ID); err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), sn)
			}
			info("Снапшот %s готов. Откатить: exodus snapshot rollback %s", sn.Name, sn.Name)
			return nil
		},
	}
	create.Flags().StringVar(&name, "name", "", "название; по умолчанию сервер-дата")
	c.AddCommand(create,
		&cobra.Command{
			Use: "rollback <снапшот>", Short: "Вернуть диск сервера к снапшоту (текущие данные пропадут)",
			Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				ctx := cmd.Context()
				sn, err := s.ResolveSnapshot(ctx, args[0])
				if err != nil {
					return err
				}
				if err := confirm(fmt.Sprintf("Откатить диск %s к снапшоту %s? Всё, что изменилось после него, пропадёт.", sn.ServerName, sn.Name)); err != nil {
					return err
				}
				if err := s.API.RollbackSnapshot(ctx, sn.ID); err != nil {
					return core.Explain(err)
				}
				info("Откатываю %s…", sn.ServerName)
				if _, err := s.API.WaitServer(ctx, sn.ServerID, ""); err != nil {
					return err
				}
				info("%s откачен к %s.", sn.ServerName, sn.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: "rm <снапшот>", Aliases: []string{"delete", "remove"}, Short: "Удалить снапшот",
			Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				sn, err := s.ResolveSnapshot(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if err := s.API.DeleteSnapshot(cmd.Context(), sn.ID); err != nil {
					return core.Explain(err)
				}
				info("Снапшот %s удаляется.", sn.Name)
				return nil
			},
		})
	return c
}

// ── Volumes ─────────────────────────────────────────────────────────────────

func volumeCmd() *cobra.Command {
	c := &cobra.Command{Use: "volume", Aliases: []string{"volumes", "vol"}, Short: "Дополнительные диски"}
	c.AddCommand(lsCmd("Список дисков", func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Volumes(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{"ИМЯ", "РАЗМЕР", "РЕГИОН", "СЕРВЕР", "СТАТУС", "ID"}}
		for _, v := range all {
			rows = append(rows, []string{v.Name, fmt.Sprintf("%d ГБ", v.SizeGB), v.RegionID, orDash(deref(v.ServerName)), v.Status, v.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var size int64
	var server, region string
	create := &cobra.Command{
		Use: "create <имя> --size ГБ", Short: "Создать диск (и сразу подключить с --server)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			req := api.CreateVolumeRequest{Name: args[0], SizeGB: size}
			if server != "" {
				srv, err := s.ResolveServer(cmd.Context(), server)
				if err != nil {
					return err
				}
				req.ServerID = &srv.ID
			} else if region != "" {
				req.RegionID = &region
			}
			v, err := s.API.CreateVolume(cmd.Context(), req)
			if err != nil {
				return core.Explain(err)
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), v)
			}
			info("Диск %s (%d ГБ) создаётся.", v.Name, v.SizeGB)
			return nil
		},
	}
	create.Flags().Int64Var(&size, "size", 10, "размер, ГБ")
	create.Flags().StringVar(&server, "server", "", "сразу подключить к серверу")
	create.Flags().StringVar(&region, "region", "", "регион, если не указан сервер")
	var newSize int64
	resize := &cobra.Command{
		Use: "resize <диск> --size ГБ", Short: "Увеличить диск", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			v, err := s.ResolveVolume(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := s.API.ResizeVolume(cmd.Context(), v.ID, newSize); err != nil {
				return core.Explain(err)
			}
			info("Диск %s: %d ГБ.", v.Name, newSize)
			return nil
		},
	}
	resize.Flags().Int64Var(&newSize, "size", 0, "новый размер, ГБ")
	_ = resize.MarkFlagRequired("size")
	c.AddCommand(create, resize,
		&cobra.Command{
			Use: "attach <диск> <сервер>", Short: "Подключить диск к серверу", Args: cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				v, err := s.ResolveVolume(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				srv, err := s.ResolveServer(cmd.Context(), args[1])
				if err != nil {
					return err
				}
				if err := s.API.AttachVolume(cmd.Context(), v.ID, srv.ID); err != nil {
					return core.Explain(err)
				}
				info("Диск %s подключается к %s.", v.Name, srv.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: "detach <диск>", Short: "Отключить диск от сервера", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				v, err := s.ResolveVolume(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if err := s.API.DetachVolume(cmd.Context(), v.ID); err != nil {
					return core.Explain(err)
				}
				info("Диск %s отключается.", v.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: "rm <диск>", Aliases: []string{"delete", "remove"}, Short: "Удалить диск со всеми данными", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				v, err := s.ResolveVolume(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if err := confirm(fmt.Sprintf("Удалить диск %s (%d ГБ) со всеми данными?", v.Name, v.SizeGB)); err != nil {
					return err
				}
				if err := s.API.DeleteVolume(cmd.Context(), v.ID); err != nil {
					return core.Explain(err)
				}
				info("Диск %s удаляется.", v.Name)
				return nil
			},
		})
	return c
}
