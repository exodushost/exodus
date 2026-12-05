package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/i18n"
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
	c := &cobra.Command{Use: "ssh-key", Aliases: []string{"ssh-keys", "key"}, Short: i18n.T("SSH-ключи проекта", "The project's SSH keys")}
	c.AddCommand(lsCmd(i18n.T("Список ключей", "List keys"), func(cmd *cobra.Command, s *core.Session) error {
		keys, err := s.API.SSHKeys(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), keys)
		}
		rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("ОТПЕЧАТОК", "FINGERPRINT"), "ID"}}
		for _, k := range keys {
			rows = append(rows, []string{k.Name, k.Fingerprint, k.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var name string
	add := &cobra.Command{
		Use:     i18n.T("add <файл.pub | ->", "add <file.pub | ->"),
		Short:   i18n.T("Добавить публичный ключ (из файла или stdin)", "Add a public key (from a file or stdin)"),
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
			info(i18n.T("Ключ %s добавлен (%s). Он попадёт на новые серверы с --ssh-key %q.", "Key %s added (%s). New servers get it with --ssh-key %q."), k.Name, k.Fingerprint, k.Name)
			return nil
		},
	}
	add.Flags().StringVar(&name, "name", "", i18n.T("название; по умолчанию комментарий ключа", "name; the key's comment by default"))
	c.AddCommand(add, &cobra.Command{
		Use: i18n.T("rm <ключ>", "rm <key>"), Aliases: []string{"delete", "remove"}, Short: i18n.T("Удалить ключ из проекта (с серверов он не пропадёт)", "Remove a key from the project (it stays on the servers)"),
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
					info(i18n.T("Ключ %s удалён из проекта.", "Key %s removed from the project."), k.Name)
					return nil
				}
			}
			return fmt.Errorf(i18n.T("ключ %q не найден", "key %q not found"), args[0])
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
		return api.Rule{}, errors.New(i18n.T("пустое правило", "empty rule"))
	}
	r := api.Rule{Protocol: strings.ToLower(f[0])}
	switch r.Protocol {
	case "tcp", "udp", "icmp", "any":
	default:
		return r, fmt.Errorf(i18n.T("правило %q: протокол tcp, udp, icmp или any", "rule %q: the protocol is tcp, udp, icmp or any"), spec)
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
		return r, fmt.Errorf(i18n.T("правило %q: формат «протокол [порты] [from адрес]», например «tcp 80,443» или «tcp 22 from 1.2.3.4»", "rule %q: the format is \"protocol [ports] [from address]\", for example \"tcp 80,443\" or \"tcp 22 from 1.2.3.4\""), spec)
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
		Short: i18n.T("Firewall: разрешённый входящий трафик", "Firewall: allowed inbound traffic"),
		Long: i18n.T(`Firewall — список правил, что разрешено принимать серверу. Правило:
«протокол [порты] [from адрес]»: tcp 22, tcp 80,443, udp 51820, tcp 5432 from
10.20.0.0/24, icmp. Без firewall сервер принимает всё; снаружи сейчас
доступен только SSH-порт, так что правила важны прежде всего внутри VPC.`, `A firewall is a list of rules for what a server may receive. A rule is
"protocol [ports] [from address]": tcp 22, tcp 80,443, udp 51820, tcp 5432 from
10.20.0.0/24, icmp. Without a firewall a server accepts everything; from outside
only the SSH port is reachable right now, so rules matter mostly inside a VPC.`),
	}
	c.AddCommand(lsCmd(i18n.T("Список firewall", "List firewalls"), func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Firewalls(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("ПРАВИЛА", "RULES"), i18n.T("СЕРВЕРЫ", "SERVERS"), "ID"}}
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
		Use: i18n.T("create <имя> --rule …", "create <name> --rule …"), Short: i18n.T("Создать firewall", "Create a firewall"),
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
			info(i18n.T("Firewall %s создан. Применить к серверу: exodus firewall attach %s <сервер>", "Firewall %s created. Apply it to a server: exodus firewall attach %s <server>"), f.Name, f.Name)
			return nil
		},
	}
	create.Flags().StringArrayVar(&createRules, "rule", nil, i18n.T("правило, можно несколько", "a rule, repeatable"))
	var setRules []string
	set := &cobra.Command{
		Use: "rules <firewall> --rule …", Short: i18n.T("Заменить правила firewall", "Replace a firewall's rules"),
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
			info(i18n.T("Правила %s обновлены: %d.", "Rules of %s updated: %d."), f.Name, len(out.Rules))
			return nil
		},
	}
	set.Flags().StringArrayVar(&setRules, "rule", nil, i18n.T("правило, можно несколько; без правил firewall не пропустит ничего", "a rule, repeatable; with no rules the firewall lets nothing through"))
	attach := func(add bool) *cobra.Command {
		use, short := i18n.T("attach <firewall> <сервер>", "attach <firewall> <server>"), i18n.T("Применить firewall к серверу", "Apply a firewall to a server")
		if !add {
			use, short = i18n.T("detach <firewall> <сервер>", "detach <firewall> <server>"), i18n.T("Снять firewall с сервера", "Remove a firewall from a server")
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
				info(i18n.T("Firewall на %s: %d шт.", "Firewalls on %s: %d."), srv.Name, len(ids))
				return nil
			},
		}
	}
	c.AddCommand(create, set, attach(true), attach(false), &cobra.Command{
		Use: "rm <firewall>", Aliases: []string{"delete", "remove"}, Short: i18n.T("Удалить firewall", "Delete a firewall"),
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
			info(i18n.T("Firewall %s удалён.", "Firewall %s deleted."), f.Name)
			return nil
		},
	})
	return c
}

// ── VPC ─────────────────────────────────────────────────────────────────────

func vpcCmd() *cobra.Command {
	c := &cobra.Command{
		Use: "vpc", Aliases: []string{"vpcs", "network"},
		Short: i18n.T("Частные сети VPC между серверами", "Private VPC networks between servers"),
		Long:  i18n.T("VPC — частная сеть между серверами одного региона: у каждого сервера появляется второй интерфейс с адресом из сети.", "A VPC is a private network between servers of one region: each server gets a second interface with an address from the network."),
	}
	c.AddCommand(lsCmd(i18n.T("Список сетей", "List networks"), func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.VPCs(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("СЕТЬ", "NETWORK"), i18n.T("РЕГИОН", "REGION"), i18n.T("СТАТУС", "STATUS"), i18n.T("СЕРВЕРЫ", "SERVERS"), "ID"}}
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
		Use: i18n.T("create <имя>", "create <name>"), Short: i18n.T("Создать сеть", "Create a network"), Args: cobra.ExactArgs(1),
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
			info(i18n.T("Создаю сеть %s…", "Creating network %s…"), v.Name)
			if v, err = s.API.WaitVPC(ctx, v.ID, false); err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), v)
			}
			info(i18n.T("Сеть %s (%s) готова. Подключить сервер: exodus vpc attach %s <сервер>", "Network %s (%s) is ready. Attach a server: exodus vpc attach %s <server>"), v.Name, v.CIDR, v.Name)
			return nil
		},
	}
	create.Flags().StringVar(&region, "region", "", i18n.T("регион; по умолчанию первый доступный", "region; the first available one by default"))
	create.Flags().StringVar(&cidr, "cidr", "", i18n.T("адреса сети, например 10.20.0.0/24; по умолчанию выбираются сами", "the network's addresses, for example 10.20.0.0/24; chosen automatically by default"))
	c.AddCommand(create,
		&cobra.Command{
			Use: i18n.T("attach <сеть> <сервер>", "attach <network> <server>"), Short: i18n.T("Подключить сервер к сети", "Attach a server to a network"), Args: cobra.ExactArgs(2),
			Long: i18n.T("Подключение меняет сетевые настройки cloud-init: на работающем сервере адрес появится после перезагрузки.", "Attaching changes the cloud-init network settings: on a running server the address appears after a reboot."),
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
				info(i18n.T("%s подключён к %s, адрес %s", "%s attached to %s, address %s"), out.Name, v.Name, deref(out.VPCIP))
				return nil
			},
		},
		&cobra.Command{
			Use: i18n.T("detach <сервер>", "detach <server>"), Short: i18n.T("Отключить сервер от сети", "Detach a server from its network"), Args: cobra.ExactArgs(1),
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
				info(i18n.T("%s отключён от сети.", "%s detached from the network."), srv.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: i18n.T("rm <сеть>", "rm <network>"), Aliases: []string{"delete", "remove"}, Short: i18n.T("Удалить сеть (сначала отключите серверы)", "Delete a network (detach its servers first)"),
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
				info(i18n.T("Сеть %s удалена.", "Network %s deleted."), v.Name)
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
			return snap, fmt.Errorf(i18n.T("снапшот %s: %s", "snapshot %s: %s"), snap.Name, deref(snap.LastError))
		}
		select {
		case <-cmd.Context().Done():
			return snap, cmd.Context().Err()
		case <-time.After(api.PollInterval):
		}
	}
}

func snapshotCmd() *cobra.Command {
	c := &cobra.Command{Use: "snapshot", Aliases: []string{"snapshots", "snap"}, Short: i18n.T("Снапшоты дисков серверов", "Snapshots of server disks")}
	c.AddCommand(lsCmd(i18n.T("Список снапшотов", "List snapshots"), func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Snapshots(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("СЕРВЕР", "SERVER"), i18n.T("СТАТУС", "STATUS"), i18n.T("СОЗДАН", "CREATED"), "ID"}}
		for _, sn := range all {
			rows = append(rows, []string{sn.Name, sn.ServerName, sn.Status, sn.CreatedAt.Local().Format("02.01.2006 15:04"), sn.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var name string
	create := &cobra.Command{
		Use: i18n.T("create <сервер>", "create <server>"), Short: i18n.T("Снять снапшот диска сервера", "Take a snapshot of a server's disk"), Args: cobra.ExactArgs(1),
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
			info(i18n.T("Снимаю снапшот %s…", "Taking snapshot %s…"), sn.Name)
			if sn, err = waitSnapshot(cmd, s, sn.ID); err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), sn)
			}
			info(i18n.T("Снапшот %s готов. Откатить: exodus snapshot rollback %s", "Snapshot %s is ready. Roll back: exodus snapshot rollback %s"), sn.Name, sn.Name)
			return nil
		},
	}
	create.Flags().StringVar(&name, "name", "", i18n.T("название; по умолчанию сервер-дата", "name; server-date by default"))
	c.AddCommand(create,
		&cobra.Command{
			Use: i18n.T("rollback <снапшот>", "rollback <snapshot>"), Short: i18n.T("Вернуть диск сервера к снапшоту (текущие данные пропадут)", "Return a server's disk to a snapshot (current data is lost)"),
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
				if err := confirm(fmt.Sprintf(i18n.T("Откатить диск %s к снапшоту %s? Всё, что изменилось после него, пропадёт.", "Roll the disk of %s back to snapshot %s? Everything changed since then will be lost."), sn.ServerName, sn.Name)); err != nil {
					return err
				}
				if err := s.API.RollbackSnapshot(ctx, sn.ID); err != nil {
					return core.Explain(err)
				}
				info(i18n.T("Откатываю %s…", "Rolling back %s…"), sn.ServerName)
				if _, err := s.API.WaitServer(ctx, sn.ServerID, ""); err != nil {
					return err
				}
				info(i18n.T("%s откачен к %s.", "%s rolled back to %s."), sn.ServerName, sn.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: i18n.T("rm <снапшот>", "rm <snapshot>"), Aliases: []string{"delete", "remove"}, Short: i18n.T("Удалить снапшот", "Delete a snapshot"),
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
				info(i18n.T("Снапшот %s удаляется.", "Snapshot %s is being deleted."), sn.Name)
				return nil
			},
		})
	return c
}

// ── Volumes ─────────────────────────────────────────────────────────────────

func volumeCmd() *cobra.Command {
	c := &cobra.Command{Use: "volume", Aliases: []string{"volumes", "vol"}, Short: i18n.T("Дополнительные диски", "Extra disks")}
	c.AddCommand(lsCmd(i18n.T("Список дисков", "List disks"), func(cmd *cobra.Command, s *core.Session) error {
		all, err := s.API.Volumes(cmd.Context())
		if err != nil {
			return core.Explain(err)
		}
		if jsonOut() {
			return printJSON(cmd.OutOrStdout(), all)
		}
		rows := [][]string{{i18n.T("ИМЯ", "NAME"), i18n.T("РАЗМЕР", "SIZE"), i18n.T("РЕГИОН", "REGION"), i18n.T("СЕРВЕР", "SERVER"), i18n.T("СТАТУС", "STATUS"), "ID"}}
		for _, v := range all {
			rows = append(rows, []string{v.Name, fmt.Sprintf(i18n.T("%d ГБ", "%d GB"), v.SizeGB), v.RegionID, orDash(deref(v.ServerName)), v.Status, v.ID})
		}
		table(cmd.OutOrStdout(), rows)
		return nil
	}))
	var size int64
	var server, region string
	create := &cobra.Command{
		Use: i18n.T("create <имя> --size ГБ", "create <name> --size GB"), Short: i18n.T("Создать диск (и сразу подключить с --server)", "Create a disk (and attach it at once with --server)"), Args: cobra.ExactArgs(1),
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
			info(i18n.T("Диск %s (%d ГБ) создаётся.", "Disk %s (%d GB) is being created."), v.Name, v.SizeGB)
			return nil
		},
	}
	create.Flags().Int64Var(&size, "size", 10, i18n.T("размер, ГБ", "size, GB"))
	create.Flags().StringVar(&server, "server", "", i18n.T("сразу подключить к серверу", "attach to a server at once"))
	create.Flags().StringVar(&region, "region", "", i18n.T("регион, если не указан сервер", "region, if no server is given"))
	var newSize int64
	resize := &cobra.Command{
		Use: i18n.T("resize <диск> --size ГБ", "resize <disk> --size GB"), Short: i18n.T("Увеличить диск", "Grow a disk"), Args: cobra.ExactArgs(1),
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
			info(i18n.T("Диск %s: %d ГБ.", "Disk %s: %d GB."), v.Name, newSize)
			return nil
		},
	}
	resize.Flags().Int64Var(&newSize, "size", 0, i18n.T("новый размер, ГБ", "new size, GB"))
	_ = resize.MarkFlagRequired("size")
	c.AddCommand(create, resize,
		&cobra.Command{
			Use: i18n.T("attach <диск> <сервер>", "attach <disk> <server>"), Short: i18n.T("Подключить диск к серверу", "Attach a disk to a server"), Args: cobra.ExactArgs(2),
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
				info(i18n.T("Диск %s подключается к %s.", "Disk %s is being attached to %s."), v.Name, srv.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: i18n.T("detach <диск>", "detach <disk>"), Short: i18n.T("Отключить диск от сервера", "Detach a disk from its server"), Args: cobra.ExactArgs(1),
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
				info(i18n.T("Диск %s отключается.", "Disk %s is being detached."), v.Name)
				return nil
			},
		},
		&cobra.Command{
			Use: i18n.T("rm <диск>", "rm <disk>"), Aliases: []string{"delete", "remove"}, Short: i18n.T("Удалить диск со всеми данными", "Delete a disk with all its data"), Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				s, err := session(cmd)
				if err != nil {
					return err
				}
				v, err := s.ResolveVolume(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if err := confirm(fmt.Sprintf(i18n.T("Удалить диск %s (%d ГБ) со всеми данными?", "Delete disk %s (%d GB) with all its data?"), v.Name, v.SizeGB)); err != nil {
					return err
				}
				if err := s.API.DeleteVolume(cmd.Context(), v.ID); err != nil {
					return core.Explain(err)
				}
				info(i18n.T("Диск %s удаляется.", "Disk %s is being deleted."), v.Name)
				return nil
			},
		})
	return c
}
