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
	"github.com/exodushost/exodus/internal/i18n"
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
	info(i18n.T("Ключ CLI добавлен на %s, подключаюсь снова…", "The CLI key was added to %s, connecting again…"), srv.Name)
	return true
}

func sshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   i18n.T("ssh <сервер> [-- команда…]", "ssh <server> [-- command…]"),
		Short: i18n.T("Подключиться по SSH (или выполнить команду)", "Connect over SSH (or run a command)"),
		Long: i18n.T(`Открывает SSH-сессию root на сервере через системный ssh, с ключом CLI.
После «--» можно передать команду. Для скриптов и агентов удобнее «exodus exec»:
он не требует установленного ssh и возвращает код выхода команды.`, `Opens a root SSH session on the server through the system ssh, with the CLI's key.
A command can follow "--". For scripts and agents "exodus exec" is handier:
it needs no installed ssh and returns the command's exit code.`),
		Example: i18n.T(`  exodus ssh web
  exodus ssh web -- docker ps
  exodus ssh web -- -L 8080:localhost:80   # флаги ssh тоже можно`, `  exodus ssh web
  exodus ssh web -- docker ps
  exodus ssh web -- -L 8080:localhost:80   # ssh flags work too`),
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
		Use:   i18n.T("exec <сервер> -- <команда…>", "exec <server> -- <command…>"),
		Short: i18n.T("Выполнить команду на сервере (без интерактива, код выхода сохраняется)", "Run a command on the server (non-interactive, keeps the exit code)"),
		Long: i18n.T(`Выполняет команду через встроенный SSH-клиент: системный ssh не нужен.
Вывод идёт в stdout/stderr, код выхода — как у команды. Если stdin не терминал,
он передаётся команде. Если ключ CLI не подошёл, он добавляется на сервер сам.`, `Runs the command through the built-in SSH client: the system ssh is not needed.
Output goes to stdout/stderr and the exit code is the command's. If stdin is not
a terminal, it is passed to the command. If the CLI's key is rejected, it is
added to the server automatically.`),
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
		Use:   i18n.T("cp <откуда> <куда>", "cp <from> <to>"),
		Short: i18n.T("Скопировать файлы через scp (сервер:путь с одной стороны)", "Copy files with scp (server:path on one side)"),
		Long: i18n.T(`Копирует файл или каталог (рекурсивно) системным scp. Удалённая сторона
пишется как сервер:путь. Чтобы залить проект, удобнее «exodus upload»: он
учитывает .gitignore и не тащит .git и node_modules.`, `Copies a file or a directory (recursively) with the system scp. The remote side
is written as server:path. To upload a project "exodus upload" is handier: it
respects .gitignore and leaves out .git and node_modules.`),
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
				return errors.New(i18n.T("одна сторона должна быть сервер:путь, другая — локальный путь", "one side must be server:path and the other a local path"))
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
		Use:   i18n.T("upload <локальный путь> <сервер>:<путь>", "upload <local path> <server>:<path>"),
		Short: i18n.T("Залить проект на сервер (с учётом .gitignore)", "Upload a project to the server (respecting .gitignore)"),
		Long: i18n.T(`Упаковывает локальный каталог и распаковывает его в путь на сервере.
В git-репозитории берутся файлы, которые git отслеживает, и новые, которые он
не игнорирует; .git не копируется. Вне git пропускаются .git, node_modules,
.venv, __pycache__, target, dist, .next, .terraform.

С --clean каталог на сервере сначала очищается, чтобы удалённые локально
файлы исчезли и там. Один файл можно залить под новым именем.`, `Packs a local directory and unpacks it into a path on the server.
In a git repository it takes the files git tracks and the new ones it does not
ignore; .git is not copied. Outside git it skips .git, node_modules,
.venv, __pycache__, target, dist, .next, .terraform.

With --clean the directory on the server is emptied first, so files deleted
locally disappear there too. A single file can be uploaded under a new name.`),
		Example: `  exodus upload . web:/opt/app
  exodus upload . web:/opt/app --clean
  exodus upload .env.production web:/opt/app/.env`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, dest, ok := splitRemote(args[1])
			if !ok || dest == "" {
				return errors.New(i18n.T("второй аргумент: сервер:/путь, например web:/opt/app", "the second argument is server:/path, for example web:/opt/app"))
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
				how = i18n.T(" (по git, с учётом .gitignore)", " (by git, respecting .gitignore)")
			}
			info(i18n.T("Залито %s, %s, в %s:%s%s", "Uploaded %s, %s, to %s:%s%s"), files(stats.Files), humanBytes(stats.Bytes), srv.Name, dest, how)
			return nil
		},
	}
	c.Flags().BoolVar(&clean, "clean", false, i18n.T("сначала очистить каталог на сервере", "empty the directory on the server first"))
	return c
}

// files is "1 файл", "3 файла", "5 файлов" or "1 file", "3 files".
func files(n int) string {
	return fmt.Sprintf("%d %s", n, i18n.Plural(int64(n), "файл", "файла", "файлов", "file", "files"))
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf(i18n.T("%.1f ГБ", "%.1f GB"), float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf(i18n.T("%.1f МБ", "%.1f MB"), float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf(i18n.T("%.0f КБ", "%.0f KB"), float64(n)/(1<<10))
	}
	return fmt.Sprintf(i18n.T("%d Б", "%d B"), n)
}

func tunnelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   i18n.T("tunnel <сервер> <порт> | <локальный>:<удалённый>", "tunnel <server> <port> | <local>:<remote>"),
		Short: i18n.T("Пробросить порт сервера на этот компьютер (ssh -L)", "Forward a server port to this computer (ssh -L)"),
		Long: i18n.T(`Делает порт сервера доступным на localhost, пока команда работает.
Снаружи у серверов открыт только SSH, так что проверить веб-приложение
до публикации можно так.`, `Makes a server port available on localhost while the command runs.
From outside only SSH is open on servers, so this is the way to check a web
app before publishing it.`),
		Example: i18n.T(`  exodus tunnel web 3000          # http://localhost:3000
  exodus tunnel db 15432:5432     # localhost:15432 → postgres на сервере`, `  exodus tunnel web 3000          # http://localhost:3000
  exodus tunnel db 15432:5432     # localhost:15432 → postgres on the server`),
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
			info(i18n.T("http://127.0.0.1:%d → %s:%d. Остановить: Ctrl+C", "http://127.0.0.1:%d → %s:%d. Stop: Ctrl+C"), local, srv.Name, remote)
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
		Short: i18n.T("Блоки Host для ~/.ssh/config (VS Code Remote, обычный ssh)", "Host blocks for ~/.ssh/config (VS Code Remote, plain ssh)"),
		Long: i18n.T(`Печатает блоки «Host exodus-<имя>» для всех запущенных серверов.
Добавьте их в ~/.ssh/config, и сработает «ssh exodus-web» или Remote-SSH в
VS Code и Cursor:

  exodus ssh-config >> ~/.ssh/config`, `Prints "Host exodus-<name>" blocks for all running servers.
Add them to ~/.ssh/config and "ssh exodus-web" or Remote-SSH in
VS Code and Cursor will work:

  exodus ssh-config >> ~/.ssh/config`),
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
			fmt.Fprintf(w, i18n.T("# exodus.host, проект «%s»; обновить: exodus ssh-config\n", "# exodus.host, project \"%s\"; refresh: exodus ssh-config\n"), s.Project)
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
