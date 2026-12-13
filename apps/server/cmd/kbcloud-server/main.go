// Command kbcloud-server is the KB-CLOUD VALHALLA storage engine.
//
// Usage: kbcloud-server <command> [flags]. Run "kbcloud-server help".
package main

import (
	"context"
	"encoding/json"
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

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/config"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/db"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/diag"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/identity"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/server"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/winsvc"
)

const usage = `KB-CLOUD VALHALLA Server — by Castro Labs

Usage: kbcloud-server <command> [flags]

Commands:
  version                       Print version information
  diagnose [--json] [--port N]  Run compatibility and troubleshooting checks
  init [flags]                  Initialize a new data directory (non-interactive)
  run                           Run the server in the foreground (Ctrl+C to stop)
  service install|uninstall|start|stop|status   Manage the Windows service
  firewall add|remove --yes     Add/remove a Private-profile, local-subnet-only firewall rule
  identity show                 Show the server ID and certificate fingerprint
  storage list|add|relocate|remove|check        Manage storage areas
  db check|backup --out FILE    Verify or back up the metadata database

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
	case "db":
		err = cmdDB(rest)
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
	id, err := server.Initialize(context.Background(), dir, c)
	if err != nil {
		return err
	}
	if err := winsvc.SecureDataDir(dir); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not restrict data directory permissions:", err)
	}
	fmt.Printf("Initialized %s\n  Server ID:   %s\n  Fingerprint: %s\n  Port:        %d\n", dir, id.ServerID, identity.FormatFingerprint(id.Fingerprint), c.Port)
	fmt.Println("Next: register storage with 'kbcloud-server storage add', then 'kbcloud-server service install' (Windows) or 'kbcloud-server run'.")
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
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if !*yes {
		return errors.New("refusing to modify the firewall without --yes (the rule allows TCP on the server port from the local subnet, Private networks only)")
	}
	switch args[0] {
	case "add":
		c, err := config.Load(*dd)
		if err != nil {
			return err
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return winsvc.AddFirewallRule(exe, c.Port)
	case "remove":
		return winsvc.RemoveFirewallRule()
	}
	return fmt.Errorf("unknown firewall action %q", args[0])
}

func cmdIdentity(args []string) error {
	fs, dd := newFlags("identity")
	if len(args) == 0 || args[0] != "show" {
		return errors.New("usage: identity show")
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
			return fmt.Errorf("grant service access to %s (run as Administrator): %w", abs, err)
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
