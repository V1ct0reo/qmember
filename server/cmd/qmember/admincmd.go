package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/admin"
	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
)

const adminUsage = `usage:
  qmember admin set-password --data <dir>   (the password comes from standard input)
  qmember admin pairing-code --data <dir> [--member <handle>]
  qmember admin invite <handle> --data <dir> [--display-name <name>] [--days <n>] [--admin-listen <addr>]
  qmember admin members --data <dir>
`

// cmdAdmin runs the admin subcommands. They write the same tables the admin
// page uses, so a running server honours the result at once.
func cmdAdmin(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, adminUsage)
		return 2
	}
	switch args[0] {
	case "set-password":
		return cmdSetPassword(ctx, args[1:], stdin, stdout, stderr)
	case "pairing-code":
		return cmdPairingCode(ctx, args[1:], stdout, stderr)
	case "invite":
		return cmdInvite(ctx, args[1:], stdout, stderr)
	case "members":
		return cmdMembers(ctx, args[1:], stdout, stderr)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, adminUsage)
		return 0
	}
	fmt.Fprintf(stderr, "qmember admin: unknown command %q\n%s", args[0], adminUsage)
	return 2
}

func dataFlag(name string, args []string, stderr io.Writer) (string, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	pos, err := parseInterleaved(fs, args)
	if err != nil || len(pos) != 0 || *data == "" {
		if err == nil {
			fmt.Fprintf(stderr, "usage: qmember %s --data <dir>\n", name)
		}
		return "", false
	}
	return *data, true
}

// openAdminDB opens the data root's database the way `serve --plane=admin`
// does: a missing one is first rebuilt from the sidecars.
func openAdminDB(ctx context.Context, data string, stderr io.Writer) (*dataroot.Root, *index.Index, error) {
	root, err := dataroot.Init(data)
	if err != nil {
		return nil, nil, err
	}
	ix, err := openAdminIndex(ctx, root, slog.New(slog.NewTextHandler(stderr, nil)))
	if err != nil {
		return nil, nil, err
	}
	return root, ix, nil
}

// cmdSetPassword sets the admin password (ADR 0007) and signs out every
// admin session. From a terminal it asks twice without echo; otherwise it
// reads the first line of standard input (a pipe, for scripts and tests).
func cmdSetPassword(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	data, ok := dataFlag("admin set-password", args, stderr)
	if !ok {
		return 2
	}
	pw, err := readNewPassword(stdin, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin set-password: %v\n", err)
		return 1
	}
	if err := auth.CheckNewPassword(pw); err != nil {
		fmt.Fprintf(stderr, "qmember admin set-password: %v\n", err)
		return 1
	}
	phc, err := auth.HashPassword(pw)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin set-password: %v\n", err)
		return 1
	}
	root, ix, err := openAdminDB(ctx, data, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin set-password: %v\n", err)
		return 1
	}
	defer ix.Close()
	if err := auth.NewStore(ix.DB()).SetPassword(ctx, phc, time.Now()); err != nil {
		fmt.Fprintf(stderr, "qmember admin set-password: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "admin password set for the data root %s; every admin session was signed out\n", root.Abs("."))
	return 0
}

// readNewPassword reads the new password: twice, without echo, from a
// terminal; or the first line of a pipe, with only the line ending removed.
func readNewPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && isTerminal(f) {
		fmt.Fprintf(stderr, "New admin password (at least %d characters): ", auth.MinPasswordLen)
		first, err := readPasswordNoEcho(f)
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stderr, "The same password again: ")
		second, err := readPasswordNoEcho(f)
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		if first != second {
			return "", errors.New("the two passwords differ; nothing was changed")
		}
		return first, nil
	}
	line, err := bufio.NewReader(io.LimitReader(stdin, auth.MaxPasswordBytes+3)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if line == "" {
		return "", errors.New("no password on standard input")
	}
	return line, nil
}

// cmdPairingCode mints the active pairing code (ADR 0015) for a member
// (default: the owner, ADR 0023 §2) and prints it. Any earlier code stops
// working. The code goes to standard output only.
func cmdPairingCode(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("admin pairing-code", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	member := fs.String("member", auth.OwnerHandle, "handle of the member the phone will belong to")
	pos, err := parseInterleaved(fs, args)
	if err != nil || len(pos) != 0 || *data == "" {
		if err == nil {
			fmt.Fprintln(stderr, "usage: qmember admin pairing-code --data <dir> [--member <handle>]")
		}
		return 2
	}
	_, ix, err := openAdminDB(ctx, *data, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin pairing-code: %v\n", err)
		return 1
	}
	defer ix.Close()
	code, expires, err := auth.NewStore(ix.DB()).MintPairingCodeFor(ctx, *member, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin pairing-code: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "pairing code: %s\n", auth.FormatPairingCode(code))
	if *member != auth.OwnerHandle {
		fmt.Fprintf(stdout, "for a phone of %s\n", *member)
	}
	fmt.Fprintf(stdout, "valid until %s (%d minutes) for one phone; %d wrong tries end it. Any earlier code no longer works.\n",
		expires.Local().Format("15:04:05"), int(auth.PairingTTL/time.Minute), auth.PairingAttempts)
	return 0
}

// cmdInvite invites a person (ADR 0023 §2): it creates the member if the
// handle is new, mints an invite and prints its link (and a QR code for a
// terminal), which work once. The address comes from the config
// (admin_base_url, else admin_listen or --admin-listen) and is checked
// before anything is created. The token goes to standard output only.
func cmdInvite(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("admin invite", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	displayName := fs.String("display-name", "", "display name of a new member (default: the handle)")
	days := fs.Int("days", auth.InviteDefaultDays, fmt.Sprintf("days the invite is valid, 1 to %d", auth.InviteMaxDays))
	noQR := fs.Bool("no-qr", false, "print the link only, no QR code")
	var adminListen listFlag
	fs.Var(&adminListen, "admin-listen", "the admin listen address(es) the server runs with, if not in the config")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || *data == "" {
		fmt.Fprintln(stderr, "usage: qmember admin invite <handle> --data <dir> [--display-name <name>] [--days <n>] [--admin-listen <addr>]")
		return 2
	}
	handle := pos[0]
	fail := func(err error) int {
		fmt.Fprintf(stderr, "qmember admin invite: %v\n", err)
		return 1
	}
	if !auth.ValidHandle(handle) {
		return fail(auth.ErrInvalidHandle)
	}
	if *days < 1 || *days > auth.InviteMaxDays {
		return fail(fmt.Errorf("--days must be 1 to %d", auth.InviteMaxDays))
	}
	root, ix, err := openAdminDB(ctx, *data, stderr)
	if err != nil {
		return fail(err)
	}
	defer ix.Close()
	cfg, err := dataroot.LoadConfig(root)
	if err != nil {
		return fail(err)
	}
	if adminListen.set {
		cfg.AdminListen = adminListen.vals
	}
	base, problem := admin.InviteBase(cfg, nil)
	if problem != "" {
		return fail(errors.New(problem))
	}
	store := auth.NewStore(ix.DB())
	now := time.Now()
	m, found, err := store.Member(ctx, handle)
	if err != nil {
		return fail(err)
	}
	switch {
	case !found:
		name := strings.TrimSpace(*displayName)
		if name == "" {
			name = handle
		}
		if len([]rune(name)) > auth.MaxDisplayNameLen {
			return fail(fmt.Errorf("--display-name has more than %d characters", auth.MaxDisplayNameLen))
		}
		if m, err = store.CreateMember(ctx, handle, name, now); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "new member %s (%s)\n", m.Handle, m.DisplayName)
	case m.Revoked():
		return fail(fmt.Errorf("the member %s was revoked; handles are never reused, so invite them under a new handle", handle))
	}
	token, inv, err := store.MintInvite(ctx, handle, *days, now)
	if err != nil {
		return fail(err)
	}
	link := admin.InviteLink(base, token)
	fmt.Fprintf(stdout, "invite for %s (%s), valid until %s, works once:\n%s\n", m.DisplayName, m.Handle,
		inv.ExpiresAt.Local().Format("2006-01-02 15:04"), link)
	if !*noQR {
		if q, err := admin.QRTerminal(link); err == nil {
			fmt.Fprintf(stdout, "\n%s(for a terminal with a dark background)\n", q)
		}
	}
	return 0
}

// cmdMembers lists the members with their phones and open invites.
func cmdMembers(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	data, ok := dataFlag("admin members", args, stderr)
	if !ok {
		return 2
	}
	_, ix, err := openAdminDB(ctx, data, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin members: %v\n", err)
		return 1
	}
	defer ix.Close()
	store := auth.NewStore(ix.DB())
	members, err := store.Members(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin members: %v\n", err)
		return 1
	}
	devs, err := store.Devices(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin members: %v\n", err)
		return 1
	}
	invs, err := store.OpenInvites(ctx, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin members: %v\n", err)
		return 1
	}
	phones, open := map[string]int{}, map[string]int{}
	for _, d := range devs {
		if !d.Revoked() {
			phones[d.Member]++
		}
	}
	for _, inv := range invs {
		open[inv.Member]++
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "HANDLE\tNAME\tROLE\tPHONES\tOPEN INVITES\tSTATUS")
	for _, m := range members {
		status := "active"
		if m.RevokedAt != nil {
			status = "revoked " + m.RevokedAt.Local().Format("2006-01-02")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\n", m.Handle, m.DisplayName, m.Role, phones[m.Handle], open[m.Handle], status)
	}
	if err := tw.Flush(); err != nil {
		return 1
	}
	return 0
}
