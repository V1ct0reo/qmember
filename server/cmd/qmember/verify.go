package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/verify"
)

// cmdVerify scrubs the archive (ADR 0005, sidecar-schema §6): every
// original hashed against its sidecar, every memory directory checked. It
// only reads; it neither creates nor changes anything in the data root.
// Exit 0: no problem. Exit 1: problems (listed, loud ones first). Exit 2:
// usage, or the data root could not be walked.
func cmdVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 0 || *data == "" {
		fmt.Fprintln(stderr, "usage: qmember verify --data <dir>")
		return 2
	}
	root, err := dataroot.Open(*data)
	if err != nil {
		fmt.Fprintf(stderr, "qmember verify: %v\n", err)
		return 2
	}
	rep, err := verify.Run(root)
	if err != nil {
		fmt.Fprintf(stderr, "qmember verify: %v\n", err)
		return 2
	}

	for _, f := range rep.Loud() {
		fmt.Fprintf(stdout, "LOUD %s\n", f)
	}
	for _, f := range rep.Problems {
		if !f.Loud() {
			fmt.Fprintf(stdout, "problem %s\n", f)
		}
	}
	for _, f := range rep.Notes {
		fmt.Fprintf(stdout, "note %s\n", f)
	}
	fmt.Fprintf(stdout, "%d memories, %d originals hashed (%d bytes); %d problems (%d loud), %d notes\n",
		rep.Memories, rep.Hashed, rep.HashedBytes, len(rep.Problems), len(rep.Loud()), len(rep.Notes))
	if len(rep.Loud()) > 0 {
		fmt.Fprintln(stdout, "LOUD: an original does not match its sidecar. Suspect the disk; restore that file from a backup leg before anything overwrites the backups.")
	}
	if !rep.OK() {
		return 1
	}
	return 0
}
