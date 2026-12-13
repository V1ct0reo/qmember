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
	"time"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
)

const adminUsage = `usage:
  qmember admin set-password --data <dir>   (the password comes from standard input)
  qmember admin pairing-code --data <dir>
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

// cmdPairingCode mints the active pairing code (ADR 0015) and prints it. Any
// earlier code stops working. The code goes to standard output only.
func cmdPairingCode(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	data, ok := dataFlag("admin pairing-code", args, stderr)
	if !ok {
		return 2
	}
	_, ix, err := openAdminDB(ctx, data, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin pairing-code: %v\n", err)
		return 1
	}
	defer ix.Close()
	code, expires, err := auth.NewStore(ix.DB()).MintPairingCode(ctx, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "qmember admin pairing-code: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "pairing code: %s\n", auth.FormatPairingCode(code))
	fmt.Fprintf(stdout, "valid until %s (%d minutes) for one phone; %d wrong tries end it. Any earlier code no longer works.\n",
		expires.Local().Format("15:04:05"), int(auth.PairingTTL/time.Minute), auth.PairingAttempts)
	return 0
}
