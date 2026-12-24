package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// cmdReindex rebuilds db/qmember.db and INDEX.csv from the sidecars alone
// (ADR 0005). Exit status 1 if a sidecar could not be read.
func cmdReindex(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reindex", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 0 || *data == "" {
		fmt.Fprintln(stderr, "usage: qmember reindex --data <dir>")
		return 2
	}
	root, err := dataroot.Open(*data)
	if err != nil {
		fmt.Fprintf(stderr, "qmember reindex: %v\n", err)
		return 1
	}
	res, err := index.Reindex(ctx, root)
	if err != nil {
		fmt.Fprintf(stderr, "qmember reindex: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "reindexed %d memories, %d groups and %d prints from their sidecars\n", res.Memories, res.Groups, res.Prints)
	if res.SetAside != "" {
		// The auth tables are not rebuildable (ADR 0005); they went with the old file.
		fmt.Fprintf(stderr, "the old database was written by a newer qmember, or is corrupt, and was moved to %s.\n"+
			"It holds the admin password, the members, the invites and the paired devices: set\n"+
			"the password again (qmember admin set-password), create the members again and pair\n"+
			"every phone again. Who uploaded what is in the sidecars and is not lost.\n", res.SetAside)
	}
	status := 0
	for _, p := range res.Problems {
		fmt.Fprintf(stderr, "%s\n", p)
		if p.Kind == sidecar.ProblemUnreadable {
			status = 1
		}
	}
	return status
}
