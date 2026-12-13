// Command qmember is the Qmember server and its ops subcommands (ADR 0004):
// one static binary.
//
//	qmember serve --plane=viewer|admin|all --data <dir>
//	qmember serve --viewer-only --data <dir>
//	qmember import <file> --data <dir> [--recorded-at <RFC 3339>] [--precision <p>] [--title <t>] [--note <n>]
//	qmember reindex --data <dir>
//	qmember verify --data <dir>
//	qmember admin set-password --data <dir>
//	qmember admin pairing-code --data <dir> [--member <handle>]
//	qmember admin invite <handle> --data <dir> [--display-name <name>] [--days <n>]
//	qmember admin members --data <dir>
//	qmember version
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

const usage = `usage:
  qmember serve --plane=viewer|admin|all --data <dir> [--viewer-listen <addr>] [--admin-listen <addr>]
  qmember serve --viewer-only --data <dir> [--viewer-listen <addr>]
  qmember import <file> --data <dir> [--recorded-at <time>] [--precision <p>] [--title <t>] [--note <n>]
  qmember reindex --data <dir>
  qmember verify --data <dir>
  qmember admin set-password --data <dir>   (the password comes from standard input)
  qmember admin pairing-code --data <dir> [--member <handle>]
  qmember admin invite <handle> --data <dir> [--display-name <name>] [--days <n>] [--admin-listen <addr>]
  qmember admin members --data <dir>
  qmember version
`

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return cmdServe(ctx, args[1:], stdout, stderr)
	case "import":
		return cmdImport(ctx, args[1:], stdout, stderr)
	case "reindex":
		return cmdReindex(ctx, args[1:], stdout, stderr)
	case "verify":
		return cmdVerify(args[1:], stdout, stderr)
	case "admin":
		return cmdAdmin(ctx, args[1:], stdin, stdout, stderr)
	case "version", "--version", "-version":
		return cmdVersion(stdout)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "qmember: unknown command %q\n%s", args[0], usage)
	return 2
}

// parseInterleaved parses flags that may come before or after positional
// arguments (`import clip.mp4 --data dir` as well as `import --data dir clip.mp4`).
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		if rest[0] == "--" {
			return append(positional, rest[1:]...), nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

// listFlag is a repeatable, comma-separated string list flag.
type listFlag struct {
	vals []string
	set  bool
}

func (l *listFlag) String() string { return strings.Join(l.vals, ",") }

func (l *listFlag) Set(s string) error {
	if !l.set {
		l.vals, l.set = nil, true
	}
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			l.vals = append(l.vals, v)
		}
	}
	return nil
}
