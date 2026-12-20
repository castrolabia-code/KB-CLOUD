// Command kbcloud-server is the KB-CLOUD VALHALLA storage engine.
//
// Usage: kbcloud-server <command> [flags]. Run "kbcloud-server help".
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/auth"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/diag"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/server"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/winsvc"
	"golang.org/x/term"
)

const usage = `KB-CLOUD VALHALLA Server — by Castro Labs

Usage: kbcloud-server <command> [flags]

Commands:
  version                       Print version information
  diagnose [--json] [--port N]  Run compatibility and troubleshooting checks
  init [flags]                  Initialize a new data directory (non-interactive)
  run                           Run the server in the foreground (Ctrl+C to stop)
  service install|uninstall|start|stop|status   Manage the Windows service
  firewall add|remove --yes [--port N] [--vpn|--internet]  Add/remove a Private-profile, local-subnet-only firewall rule;
                       --vpn adds instead the rule for remote access through Tailscale (its addresses only)
  identity show                 Show the server ID and certificate fingerprint
  identity export-cert --out F  Write the public certificate (PEM) for a tunnel connector's caPool
  storage list|add|relocate|remove|check        Manage storage areas
  user list|add|passwd|disable|enable|remove|totp-reset   Manage user accounts
  db check|backup --out FILE    Verify or back up the metadata database
  backup verify --snapshot DIR  Re-read a server backup and check every file against its manifest
  restore --from DIR [--map AREA=FOLDER]... [--copy-files] [--keep-sessions] [--no-identity] [--password-stdin]
                                Rebuild a server from a backup (disaster recovery, moving to another PC);
                                only into a data directory without a server
  release keygen --out FILE     Create an update signing key (private key outside any Git repository)
  release sign --key FILE --version V [--notes FILE] [--base-url URL] --out kbcloud-update.json PACKAGE...
                                Sign an update manifest with the packages' sizes and SHA-256 (ADR-0038)
  release verify --trust KEY kbcloud-update.json   Check a manifest and the packages next to it

Common flags:
  --data-dir DIR   Data directory (default: ` + "%s" + `)
`

func main() {
	// When started by the Windows Service Control Manager.
	if winsvc.IsService() {
		dataDir := config.DefaultDataDir()
		for i, a := range os.Args {
			if a == "--data-dir" && i+1 < len(os.Args) {
				dataDir = os.Args[i+1]
			}
		}
		err := winsvc.RunService(func(ctx context.Context) error {
			return server.Run(ctx, server.Options{DataDir: dataDir})
		})
		if err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Printf(usage, config.DefaultDataDir())
		return 0
	}
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "version":
		b, _ := json.MarshalIndent(buildinfo.Get(), "", "  ")
		fmt.Println(string(b))
	case "diagnose":
		return cmdDiagnose(rest)
	case "init":
		err = cmdInit(rest)
	case "run", "service-run":
		err = cmdRun(rest)
	case "service":
		err = cmdService(rest)
	case "firewall":
		err = cmdFirewall(rest)
	case "identity":
		err = cmdIdentity(rest)
	case "storage":
		err = cmdStorage(rest)
	case "user":
		err = cmdUser(rest)
	case "db":
		err = cmdDB(rest)
	case "backup":
		err = cmdBackup(rest)
	case "restore":
		err = cmdRestore(rest)
	case "release":
		err = cmdRelease(rest)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Fprintf(os.Stderr, usage, config.DefaultDataDir())
		return 2
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func newFlags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	dd := fs.String("data-dir", config.DefaultDataDir(), "data directory")
	return fs, dd
}

func absDir(d string) (string, error) {
	a, err := filepath.Abs(d)
	if err != nil {
		return "", err
	}
	return a, nil
}

func cmdDiagnose(args []string) int {
	fs, dd := newFlags("diagnose")
	asJSON := fs.Bool("json", false, "machine-readable output")
	port := fs.Int("port", 0, "port to probe (default: configured port or 8443)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	p, skip := *port, false
	if p == 0 {
		p = 8443
		if c, err := config.Load(*dd); err == nil {
			p = c.Port
			// If our own service is running it legitimately holds the port.
			if st, _ := winsvc.Status(); st == "running" {
				skip = true
			}
		}
	}
	rep := diag.Run(diag.Options{DataDir: *dd, Port: p, SkipPort: skip})
	if *asJSON {
		b, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(b))
	} else {
		icon := map[diag.Status]string{diag.OK: "[ OK ]", diag.Info: "[INFO]", diag.Warn: "[WARN]", diag.Fail: "[FAIL]"}
		for _, r := range rep.Results {
			fmt.Printf("%s %-20s %s\n", icon[r.Status], r.ID, r.Message)
			if r.Hint != "" {
				fmt.Printf("       %-20s → %s\n", "", r.Hint)
			}
		}
	}
	if rep.Worst() == diag.Fail {
		return 1
	}
	return 0
}

func cmdInit(args []string) error {
	fs, dd := newFlags("init")
	c := config.Default()
	name := fs.String("name", c.ServerName, "server name")
	port := fs.Int("port", c.Port, "HTTPS port")
	listen := fs.String("listen", "", "IP address to bind (empty = all interfaces)")
	lang := fs.String("lang", c.Language, "language: es, en, pt")
	profile := fs.String("profile", string(c.Profile), "performance profile: eco, balanced, performance")
	adminUser := fs.String("admin-user", "", "create the initial administrator with this username (password is prompted)")
	pwStdin := fs.Bool("password-stdin", false, "read the administrator password from standard input")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := absDir(*dd)
	if err != nil {
		return err
	}
	c.ServerName, c.Port, c.ListenAddress, c.Language = strings.TrimSpace(*name), *port, *listen, *lang
	c.Profile = config.Profile(*profile)
	c.Limits = config.LimitsFor(c.Profile)
	if err := c.Validate(); err != nil {
		return err
	}
	var admin *auth.NewUser
	if *adminUser != "" {
		pw, err := readNewPassword(*pwStdin, *adminUser)
		if err != nil {
			return err
		}
		admin = &auth.NewUser{Username: *adminUser, Password: pw}
	} else {
		fmt.Fprintln(os.Stderr, "note: no administrator created; use --admin-user or 'kbcloud-server user add --role admin' later")
	}
	id, err := server.Initialize(context.Background(), dir, c, admin)
	if err != nil {
		return err
	}
	if err := winsvc.SecureDataDir(dir); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not restrict data directory permissions:", err)
	}
	fmt.Printf("Initialized %s\n  Server ID:   %s\n  Fingerprint: %s\n  Port:        %d\n", dir, id.ServerID, identity.FormatFingerprint(id.Fingerprint), c.Port)
	fmt.Println("Next (Windows): 'kbcloud-server service install', then 'kbcloud-server storage add' (the service account must exist before folders can be granted to it). Elsewhere: 'storage add', then 'run'.")
	return nil
}

func cmdRun(args []string) error {
	fs, dd := newFlags("run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := absDir(*dd)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, server.Options{DataDir: dir, MirrorStderr: true, Ready: func(addr string, id *identity.Identity) {
		fmt.Fprintf(os.Stderr, "KB-CLOUD listening on https://%s  (fingerprint %s)\n", addr, identity.FormatFingerprint(id.Fingerprint))
	}})
}

func cmdService(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: service install|uninstall|start|stop|status [--data-dir DIR]")
	}
	fs, dd := newFlags("service")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "install":
		dir, err := absDir(*dd)
		if err != nil {
			return err
		}
		if _, err := config.Load(dir); err != nil {
			return fmt.Errorf("%w (run 'kbcloud-server init' first)", err)
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := winsvc.Install(exe, dir); err != nil {
			return err
		}
		if err := winsvc.SecureDataDir(dir); err != nil {
			return fmt.Errorf("service installed but data directory permissions could not be set: %w", err)
		}
		fmt.Println("Service installed (account: LocalService, delayed automatic start, restart on failure).")
	case "uninstall":
		if err := winsvc.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Service removed. Data directory was not modified.")
	case "start":
		return winsvc.Start()
	case "stop":
		return winsvc.Stop()
	case "status":
		st, err := winsvc.Status()
		if err != nil {
			return err
		}
		fmt.Println(st)
	default:
		return fmt.Errorf("unknown service action %q", args[0])
	}
	return nil
}

func cmdFirewall(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: firewall add|remove --yes")
	}
	fs, dd := newFlags("firewall")
	yes := fs.Bool("yes", false, "confirm the change to the Windows firewall")
	port := fs.Int("port", 0, "server port (default: the port in config.json)")
	vpn := fs.Bool("vpn", false, "add the rule for remote access through Tailscale instead (sources 100.64.0.0/10 and fd7a:115c:a1e0::/48 only)")
	inet := fs.Bool("internet", false, "add (or remove) the rule for direct connections that your router forwards to this PC: any source, Private networks only (ADR-0039)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if !*yes {
		return errors.New("refusing to modify the firewall without --yes (the rule allows TCP on the server port from the local subnet, Private networks only)")
	}
	switch args[0] {
	case "add":
		p := *port
		if p == 0 {
			c, err := config.Load(*dd)
			if err != nil {
				return err
			}
			p = c.Port
		}
		if p < 1 || p > 65535 {
			return fmt.Errorf("invalid port %d", p)
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if *inet {
			if err := winsvc.AddInternetFirewallRule(exe, p); err != nil {
				return err
			}
			fmt.Printf("Firewall rule %q is in place: TCP %d from any address, only while this PC is on a Private (home) network.\n", winsvc.InternetRuleName, p)
			fmt.Println("KB-CLOUD does not touch the router: forward the port there yourself. Requests from the Internet need direct connections turned on in the panel, never reach administration and need two-factor sign-in.")
			return nil
		}
		if *vpn {
			if err := winsvc.AddVPNFirewallRule(exe, p); err != nil {
				return err
			}
			fmt.Printf("Firewall rule %q is in place: TCP %d, only from Tailscale addresses (%s).\n", winsvc.VPNRuleName, p, winsvc.VPNRemoteIPs)
			fmt.Println("Nothing is opened on the router: only devices signed in to your own Tailscale network can reach the server.")
			return nil
		}
		if err := winsvc.AddFirewallRule(exe, p); err != nil {
			return err
		}
		fmt.Printf("Firewall rule %q is in place: TCP %d, Private networks only, local subnet only.\n", winsvc.DisplayName, p)
		fmt.Println("If other PCs still cannot connect, check that this PC's network is set to Private (Get-NetConnectionProfile).")
		return nil
	case "remove":
		if *inet {
			if err := winsvc.RemoveInternetFirewallRule(); err != nil {
				return err
			}
			fmt.Println("Firewall rule for direct connections removed.")
			return nil
		}
		if err := winsvc.RemoveFirewallRule(); err != nil {
			return err
		}
		fmt.Println("Firewall rules removed (local network and Tailscale).")
		return nil
	}
	return fmt.Errorf("unknown firewall action %q", args[0])
}

func cmdIdentity(args []string) error {
	fs, dd := newFlags("identity")
	out := fs.String("out", "", "export-cert: file to write the certificate to (PEM)")
	if len(args) == 0 || (args[0] != "show" && args[0] != "export-cert") {
		return errors.New("usage: identity show | identity export-cert --out FILE")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	c, err := config.Load(*dd)
	if err != nil {
		return err
	}
	id, _, err := identity.LoadOrCreate(*dd, c.ServerName)
	if err != nil {
		return err
	}
	if args[0] == "export-cert" {
		// The public certificate only (never the key): lets a tunnel connector on
		// this PC (cloudflared caPool, ADR-0021) verify the server instead of
		// disabling TLS verification. Export again after the certificate renews.
		if *out == "" {
			return errors.New("identity export-cert needs --out FILE")
		}
		pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: id.Cert.Raw})
		if err := os.WriteFile(*out, pemBytes, 0o644); err != nil {
			return err
		}
		fmt.Printf("Certificate written to %s (valid until %s). Export it again after it renews.\n", *out, id.Cert.NotAfter.Format(time.RFC3339))
		return nil
	}
	fmt.Printf("Server ID:    %s\nSPKI SHA-256: %s\nCert expiry:  %s\n", id.ServerID, identity.FormatFingerprint(id.Fingerprint), id.Cert.NotAfter.Format(time.RFC3339))
	return nil
}

func openDB(dataDir string) (*db.DB, error) {
	dataDir, err := absDir(dataDir)
	if err != nil {
		return nil, err
	}
	if _, err := config.Load(dataDir); err != nil {
		return nil, err
	}
	return db.Open(context.Background(), filepath.Join(dataDir, config.DirDB, db.FileName))
}

func cmdStorage(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: storage list|add|relocate|remove|check")
	}
	fs, dd := newFlags("storage")
	name := fs.String("name", "", "area name")
	path := fs.String("path", "", "absolute folder path")
	kind := fs.String("kind", "folder", "kind: "+strings.Join(storage.Kinds, ", "))
	id := fs.String("id", "", "area id")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	d, err := openDB(*dd)
	if err != nil {
		return err
	}
	defer d.Close()
	ctx := context.Background()
	srvID := ""
	if ident, _, err := identity.LoadOrCreate(*dd, ""); err == nil {
		srvID = ident.ServerID
	}
	absData, err := absDir(*dd)
	if err != nil {
		return err
	}
	m := &storage.Manager{DB: d.DB, DataDir: absData, ServerID: srvID}
	switch args[0] {
	case "list", "check":
		if args[0] == "check" {
			if _, err := m.CheckAll(ctx); err != nil {
				return err
			}
		}
		areas, err := m.List(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tKIND\tFREE\tPATH")
		for _, a := range areas {
			free := "n/a"
			if a.Capacity != nil {
				free = fmt.Sprintf("%.1f GiB", float64(a.Capacity.FreeBytes)/(1<<30))
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, a.Name, a.Status, a.Kind, free, a.Path)
		}
		return tw.Flush()
	case "add":
		abs, err := absDir(*path)
		if err != nil || *path == "" {
			return errors.New("--path is required")
		}
		if err := winsvc.GrantStorageAccess(abs); err != nil {
			return fmt.Errorf("grant service access to %s (run as Administrator, after 'service install'): %w", abs, err)
		}
		a, err := m.Register(ctx, "cli-admin", *name, abs, *kind)
		if err != nil {
			return err
		}
		fmt.Printf("Registered %q (%s) at %s\n", a.Name, a.ID, a.Path)
	case "relocate":
		abs, err := absDir(*path)
		if err != nil || *path == "" || *id == "" {
			return errors.New("--id and --path are required")
		}
		a, err := m.Relocate(ctx, "cli-admin", *id, abs)
		if err != nil {
			return err
		}
		fmt.Printf("Area %q now at %s\n", a.Name, a.Path)
	case "remove":
		if *id == "" {
			return errors.New("--id is required")
		}
		if err := m.Unregister(ctx, "cli-admin", *id); err != nil {
			return err
		}
		fmt.Println("Area unregistered. Files on disk were not touched.")
	default:
		return fmt.Errorf("unknown storage action %q", args[0])
	}
	return nil
}

func cmdDB(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: db check | db backup --out FILE")
	}
	fs, dd := newFlags("db")
	out := fs.String("out", "", "backup destination file (must not exist)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	d, err := openDB(*dd)
	if err != nil {
		return err
	}
	defer d.Close()
	ctx := context.Background()
	switch args[0] {
	case "check":
		if err := d.QuickCheck(ctx); err != nil {
			return err
		}
		v, _ := d.SchemaVersion(ctx)
		fmt.Printf("Database OK (schema version %d, latest %d)\n", v, db.LatestVersion())
	case "backup":
		if *out == "" {
			*out = filepath.Join(*dd, config.DirBackups, "kbcloud-"+time.Now().UTC().Format("20060102T150405Z")+".db")
		}
		if err := d.BackupTo(ctx, *out); err != nil {
			return err
		}
		fmt.Println("Consistent backup written and verified:", *out)
	default:
		return fmt.Errorf("unknown db action %q", args[0])
	}
	return nil
}

// readNewPassword reads a password without echo (twice, to confirm) from the
// terminal, or one line from stdin with --password-stdin. Passwords are never
// accepted as command-line arguments (they would leak to shell history and
// process listings).
func readNewPassword(fromStdin bool, username string) (string, error) {
	var pw string
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		pw = strings.TrimRight(line, "\r\n")
	} else {
		fd := int(os.Stdin.Fd())
		if !term.IsTerminal(fd) {
			return "", errors.New("no terminal available: use --password-stdin")
		}
		fmt.Fprintf(os.Stderr, "New password for %s (min %d characters): ", username, auth.MinPasswordLen)
		a, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(os.Stderr, "Repeat password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("passwords do not match")
		}
		pw = string(a)
	}
	if err := auth.CheckPasswordPolicy(pw, username); err != nil {
		return "", fmt.Errorf("password rejected: %w", err)
	}
	return pw, nil
}

func cmdUser(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: user list|add|passwd|disable|enable|remove|totp-reset [--username NAME] [--role admin|standard|guest] [--password-stdin]")
	}
	fs, dd := newFlags("user")
	username := fs.String("username", "", "account username")
	display := fs.String("display-name", "", "display name")
	role := fs.String("role", auth.RoleStandard, "role: admin, standard, guest")
	pwStdin := fs.Bool("password-stdin", false, "read the password from standard input")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	d, err := openDB(*dd)
	if err != nil {
		return err
	}
	defer d.Close()
	ctx := context.Background()
	dir, err := absDir(*dd)
	if err != nil {
		return err
	}
	secret, err := auth.LoadOrCreateSecret(dir)
	if err != nil {
		return err
	}
	svc, err := auth.NewService(d.DB, secret, "KB-CLOUD")
	if err != nil {
		return err
	}
	const actor = "cli-admin"
	if args[0] == "list" {
		users, err := svc.ListUsers(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "USERNAME\tROLE\tSTATUS\t2FA\tFAILED\tID")
		for _, u := range users {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%v\t%d\t%s\n", u.Username, u.Role, u.Status, u.TOTPEnabled, u.FailedLogins, u.ID)
		}
		return tw.Flush()
	}
	if *username == "" {
		return errors.New("--username is required")
	}
	if args[0] == "add" {
		pw, err := readNewPassword(*pwStdin, *username)
		if err != nil {
			return err
		}
		u, err := svc.CreateUser(ctx, actor, auth.NewUser{Username: *username, DisplayName: *display, Role: *role, Password: pw})
		if err != nil {
			return err
		}
		fmt.Printf("Created %s (%s, %s)\n", u.Username, u.Role, u.ID)
		return nil
	}
	u, err := svc.GetUserByName(ctx, *username)
	if err != nil {
		return err
	}
	switch args[0] {
	case "passwd":
		pw, err := readNewPassword(*pwStdin, u.Username)
		if err != nil {
			return err
		}
		if err := svc.SetPassword(ctx, actor, u.ID, pw, ""); err != nil {
			return err
		}
		fmt.Println("Password changed; all sessions of this user were signed out.")
	case "disable", "enable":
		st := map[string]string{"disable": "disabled", "enable": "active"}[args[0]]
		if _, err := svc.UpdateUser(ctx, actor, u.ID, auth.UserPatch{Status: &st}); err != nil {
			return err
		}
		fmt.Printf("%s is now %s\n", u.Username, st)
	case "remove":
		if err := svc.DeleteUser(ctx, actor, u.ID); err != nil {
			return err
		}
		fmt.Println("Account removed. Files on disk were not touched.")
	case "totp-reset":
		if err := svc.DisableTOTP(ctx, actor, u.ID); err != nil {
			return err
		}
		fmt.Println("Two-factor authentication disabled for", u.Username)
	default:
		return fmt.Errorf("unknown user action %q", args[0])
	}
	return nil
}
