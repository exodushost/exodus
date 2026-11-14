package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/sshx"
)

// keyPath is the CLI key's file, or "" if it hasn't been created.
func keyPath(s *core.Session) string {
	k, err := s.Key()
	if err != nil || k == nil {
		return ""
	}
	return k.Path
}

// retryAfterAuth handles a failed system ssh/scp (exit 255): if the reason
// is that no key was accepted, add the CLI key through the API and say so.
func retryAfterAuth(cmd *cobra.Command, s *core.Session, srv *api.Server) bool {
	c, err := s.Dial(cmd.Context(), srv) // adds the CLI key on an auth failure
	if err != nil {
		return false
	}
	c.Close()
	info("Ключ CLI добавлен на %s, подключаюсь снова…", srv.Name)
	return true
}

func sshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ssh <сервер> [-- команда…]",
		Short: "Подключиться по SSH (или выполнить команду)",
		Long: `Открывает SSH-сессию root на сервере через системный ssh, с ключом CLI.
После «--» можно передать команду. Для скриптов и агентов удобнее «exodus exec»:
он не требует установленного ssh и возвращает код выхода команды.`,
		Example: `  exodus ssh web
  exodus ssh web -- docker ps
  exodus ssh web -- -L 8080:localhost:80   # флаги ssh тоже можно`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			srv, err := s.ResolveServer(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			t, err := core.Target(srv)
			if err != nil {
				return err
			}
			var extra, command []string
			rest := args[1:]
			for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
				extra = append(extra, rest[0])
				rest = rest[1:]
				// flags with a value: -L x, -R x, -D x, -o x, -i x, -p x
				if len(extra) > 0 && len(extra[len(extra)-1]) == 2 && strings.Contains("LRDoiJW", extra[len(extra)-1][1:]) && len(rest) > 0 {
					extra = append(extra, rest[0])
					rest = rest[1:]
				}
			}
			command = rest
			sshArgs := sshx.SSHArgs(s.Dir, t, keyPath(s), extra, command)
			code, err := sshx.Run("ssh", sshArgs)
			if err != nil {
				return err
			}
			if code == 255 && retryAfterAuth(cmd, s, srv) {
				code, err = sshx.Run("ssh", sshx.SSHArgs(s.Dir, t, keyPath(s), extra, command))
				if err != nil {
					return err
				}
			}
			if code != 0 {
				return exitCode(code)
			}
			return nil
		},
	}
}

func execCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "exec <сервер> -- <команда…>",
		Short: "Выполнить команду на сервере (без интерактива, код выхода сохраняется)",
		Long: `Выполняет команду через встроенный SSH-клиент: системный ssh не нужен.
Вывод идёт в stdout/stderr, код выхода — как у команды. Если stdin не терминал,
он передаётся команде. Если ключ CLI не подошёл, он добавляется на сервер сам.`,
		Example: `  exodus exec web -- uptime
  exodus exec web -- 'apt-get update && apt-get install -y nginx'
  cat dump.sql | exodus exec db -- 'psql app'`,
		Args: cobra.MinimumNArgs(2),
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
			c, err := s.Dial(ctx, srv)
			if err != nil {
				return err
			}
			defer c.Close()
			command := strings.Join(args[1:], " ")
			var stdin *os.File
			if !isTerminal() {
				stdin = os.Stdin
			}
			var code int
			if stdin != nil {
				code, err = sshx.Stream(ctx, c, command, stdin, os.Stdout, os.Stderr)
			} else {
				code, err = sshx.Stream(ctx, c, command, nil, os.Stdout, os.Stderr)
			}
			if err != nil {
				return err
			}
			if code != 0 {
				return exitCode(code)
			}
			return nil
		},
	}
}

// splitRemote parses "server:path"; a Windows drive letter is not a server.
func splitRemote(arg string) (server, path string, ok bool) {
	i := strings.Index(arg, ":")
	if i <= 0 {
		return "", "", false
	}
	if runtime.GOOS == "windows" && i == 1 {
		return "", "", false
	}
	if strings.ContainsAny(arg[:i], `/\`) {
		return "", "", false
	}
	return arg[:i], arg[i+1:], true
}

func cpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cp <откуда> <куда>",
		Short: "Скопировать файлы через scp (сервер:путь с одной стороны)",
		Long: `Копирует файл или каталог (рекурсивно) системным scp. Удалённая сторона
пишется как сервер:путь. Чтобы залить проект, удобнее «exodus upload»: он
учитывает .gitignore и не тащит .git и node_modules.`,
		Example: `  exodus cp ./nginx.conf web:/etc/nginx/conf.d/app.conf
  exodus cp web:/var/log/syslog ./syslog`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			srcSrv, srcPath, srcRemote := splitRemote(args[0])
			dstSrv, dstPath, dstRemote := splitRemote(args[1])
			if srcRemote == dstRemote {
				return errors.New("одна сторона должна быть сервер:путь, другая — локальный путь")
			}
			ref := srcSrv
			if dstRemote {
				ref = dstSrv
			}
			srv, err := s.ResolveServer(cmd.Context(), ref)
			if err != nil {
				return err
			}
			t, err := core.Target(srv)
			if err != nil {
				return err
			}
			build := func() []string {
				a := append([]string{"-r", "-P", strconv.FormatInt(t.Port, 10)}, sshx.Options(s.Dir, t, keyPath(s))...)
				if srcRemote {
					return append(a, t.Remote(srcPath), args[1])
				}
				return append(a, args[0], t.Remote(dstPath))
			}
			code, err := sshx.Run("scp", build())
			if err != nil {
				return err
			}
			if code == 255 && retryAfterAuth(cmd, s, srv) {
				if code, err = sshx.Run("scp", build()); err != nil {
					return err
				}
			}
			if code != 0 {
				return exitCode(code)
			}
			return nil
		},
	}
}

func uploadCmd() *cobra.Command {
	var clean bool
	c := &cobra.Command{
		Use:   "upload <локальный путь> <сервер>:<путь>",
		Short: "Залить проект на сервер (с учётом .gitignore)",
		Long: `Упаковывает локальный каталог и распаковывает его в путь на сервере.
В git-репозитории берутся файлы, которые git отслеживает, и новые, которые он
не игнорирует; .git не копируется. Вне git пропускаются .git, node_modules,
.venv, __pycache__, target, dist, .next, .terraform.

С --clean каталог на сервере сначала очищается, чтобы удалённые локально
файлы исчезли и там. Один файл можно залить под новым именем.`,
		Example: `  exodus upload . web:/opt/app
  exodus upload . web:/opt/app --clean
  exodus upload .env.production web:/opt/app/.env`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, dest, ok := splitRemote(args[1])
			if !ok || dest == "" {
				return errors.New("второй аргумент: сервер:/путь, например web:/opt/app")
			}
			if !strings.HasPrefix(dest, "/") {
				dest = "/root/" + dest
			}
			s, err := session(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			srv, err := s.ResolveServer(ctx, ref)
			if err != nil {
				return err
			}
			local, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			c, err := s.Dial(ctx, srv)
			if err != nil {
				return err
			}
			defer c.Close()
			stats, err := sshx.Upload(ctx, c, local, dest, clean)
			if err != nil {
				return err
			}
			if jsonOut() {
				return printJSON(cmd.OutOrStdout(), stats)
			}
			how := ""
			if stats.ViaGit {
				how = " (по git, с учётом .gitignore)"
			}
			info("Залито %s, %s, в %s:%s%s", files(stats.Files), humanBytes(stats.Bytes), srv.Name, dest, how)
			return nil
		},
	}
	c.Flags().BoolVar(&clean, "clean", false, "сначала очистить каталог на сервере")
	return c
}

// files is "1 файл", "3 файла", "5 файлов".
func files(n int) string {
	word := "файлов"
	switch {
	case n%10 == 1 && n%100 != 11:
		word = "файл"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		word = "файла"
	}
	return fmt.Sprintf("%d %s", n, word)
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f КБ", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d Б", n)
}

func tunnelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tunnel <сервер> <порт> | <локальный>:<удалённый>",
		Short: "Пробросить порт сервера на этот компьютер (ssh -L)",
		Long: `Делает порт сервера доступным на localhost, пока команда работает.
Снаружи у серверов открыт только SSH, так что проверить веб-приложение
до публикации можно так.`,
		Example: `  exodus tunnel web 3000          # http://localhost:3000
  exodus tunnel db 15432:5432     # localhost:15432 → postgres на сервере`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			localS, remoteS, found := strings.Cut(args[1], ":")
			if !found {
				remoteS = localS
			}
			local, err := parsePort(localS)
			if err != nil {
				return err
			}
			remote, err := parsePort(remoteS)
			if err != nil {
				return err
			}
			srv, err := s.ResolveServer(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			t, err := core.Target(srv)
			if err != nil {
				return err
			}
			fwd := fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", local, remote)
			info("http://127.0.0.1:%d → %s:%d. Остановить: Ctrl+C", local, srv.Name, remote)
			code, err := sshx.Run("ssh", sshx.SSHArgs(s.Dir, t, keyPath(s), []string{"-N", "-L", fwd, "-o", "ExitOnForwardFailure=yes"}, nil))
			if err != nil {
				return err
			}
			if code != 0 && cmd.Context().Err() == nil {
				return exitCode(code)
			}
			return nil
		},
	}
}

func sshConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ssh-config",
		Short: "Блоки Host для ~/.ssh/config (VS Code Remote, обычный ssh)",
		Long: `Печатает блоки «Host exodus-<имя>» для всех запущенных серверов.
Добавьте их в ~/.ssh/config, и сработает «ssh exodus-web» или Remote-SSH в
VS Code и Cursor:

  exodus ssh-config >> ~/.ssh/config`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := session(cmd)
			if err != nil {
				return err
			}
			all, err := s.API.Servers(cmd.Context())
			if err != nil {
				return core.Explain(err)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "# exodus.host, проект «%s»; обновить: exodus ssh-config\n", s.Project)
			kp := keyPath(s)
			for i := range all {
				srv := &all[i]
				host, port, ok := srv.SSHAddress()
				if !ok {
					continue
				}
				t := sshx.Target{ServerID: srv.ID}
				fmt.Fprintf(w, "\nHost exodus-%s\n  HostName %s\n  Port %d\n  User root\n  HostKeyAlias %s\n  UserKnownHostsFile %s\n",
					srv.Name, host, port, t.Alias(), sshx.KnownHosts(s.Dir))
				if kp != "" {
					fmt.Fprintf(w, "  IdentityFile %s\n", kp)
				}
			}
			return nil
		},
	}
}
