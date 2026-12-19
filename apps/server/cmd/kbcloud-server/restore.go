package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/backup"
	"golang.org/x/term"
)

type mapFlag map[string]string

func (m mapFlag) String() string { return fmt.Sprint(map[string]string(m)) }
func (m mapFlag) Set(v string) error {
	k, p, ok := strings.Cut(v, "=")
	if !ok || k == "" || p == "" {
		return errors.New("use --map AREA=FOLDER (area name or ID)")
	}
	m[k] = p
	return nil
}

// readBackupPassword reads the backup password from stdin or the terminal,
// never from the command line.
func readBackupPassword(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("no terminal available: use --password-stdin")
	}
	fmt.Fprint(os.Stderr, "Backup password (empty: do not restore the server identity): ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

// cmdRestore rebuilds a server from a backup snapshot: disaster recovery or
// moving KB-CLOUD to another computer (ADR-0034). Run it before installing
// the service, or with the service stopped, into a data folder without a server.
func cmdRestore(args []string) error {
	fs, dd := newFlags("restore")
	from := fs.String("from", "", "snapshot folder (…\\KB-CLOUD-Backup\\server-XXXXXXXX\\YYYY-MM-DD_HHMMSS)")
	copyFiles := fs.Bool("copy-files", false, "copy each area's files from the backup into its (mapped) folder, which must exist and be empty")
	keep := fs.Bool("keep-sessions", false, "keep signed-in devices (only when the identity is restored)")
	stdin := fs.Bool("password-stdin", false, "read the backup password from standard input")
	noID := fs.Bool("no-identity", false, "do not restore the server identity (devices must pair again)")
	asJSON := fs.Bool("json", false, "machine-readable report")
	m := mapFlag{}
	fs.Var(m, "map", "AREA=FOLDER: new folder of an area (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *from == "" {
		return errors.New("--from is required")
	}
	dir, err := absDir(*dd)
	if err != nil {
		return err
	}
	pw := ""
	if !*noID {
		if pw, err = readBackupPassword(*stdin); err != nil {
			return err
		}
	}
	rep, err := backup.Restore(context.Background(), backup.RestoreOptions{
		Snapshot: *from, DataDir: dir, Password: pw, Map: m, CopyFiles: *copyFiles, KeepSessions: *keep,
		Progress: func(p backup.Progress) { fmt.Fprintf(os.Stderr, "\r%d files…", p.Files) },
	})
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("\nRestored %s (%s) into %s\n", rep.Snapshot, rep.ServerName, dir)
	fmt.Printf("Identity: %s · devices signed in: %v\n", rep.Identity, rep.SessionsKept)
	for _, a := range rep.Areas {
		fmt.Printf("  area %-20s %-9s %s (%d files)\n", a.Name, a.Status, a.Path, a.Files)
	}
	for _, n := range rep.Notes {
		fmt.Println("  !", n)
	}
	fmt.Println("Next: 'kbcloud-server service install' and 'service start' (as Administrator), then check the panel.")
	return nil
}

func cmdBackup(args []string) error {
	if len(args) == 0 || args[0] != "verify" {
		return errors.New("usage: backup verify --snapshot DIR")
	}
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	snap := fs.String("snapshot", "", "snapshot folder to re-read")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	res, err := backup.Verify(context.Background(), *snap, backup.CheckDBFile, nil)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d files, %d bytes re-read · damaged %d · missing %d · database %s\n", res.Snapshot, res.Files, res.Bytes, res.Damaged, res.Missing, res.Database)
	for _, n := range res.Notes {
		fmt.Println("  !", n)
	}
	if !res.OK() {
		return errors.New("the backup has problems")
	}
	return nil
}
