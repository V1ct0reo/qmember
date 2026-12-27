package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/admin"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/version"
	"github.com/V1ct0reo/qmember/server/internal/viewer"
)

// serveFeatures are the api.md §2.5 features this build actually serves:
// pairing (§3.2), tus uploads with finalise (§3.3, §3.4) and the memory list
// (§3.5), a complete M1 server; plus M1b's members (§3.8), albums with the
// visibility rule (§3.9, §3.10) and invites (§3.11); and photos and
// documents (ADR 0024); and ADR 0025: editing (§3.12),
// shelf albums (§3.10), posters (§3.13), and labels and prints (§3.14–§3.16);
// and albums that carry the ID the app gave them (§3.10, ADR 0026).
var serveFeatures = []string{"pairing", "uploads", "memories", "invites", "members", "albums", "images", "documents",
	"memory_edit", "shelves", "posters", "labels", "album_ids"}

type boundListener struct {
	plane string
	ln    net.Listener
	srv   *http.Server
}

// cmdServe runs one plane, or both in development (ADR 0009, ADR 0022 §3).
// Each plane has its own listeners and its own mux; they never share a route.
func cmdServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	plane := fs.String("plane", "", "viewer | admin | all (all is for development only)")
	viewerOnly := fs.Bool("viewer-only", false, "resurrection mode: viewer plane from the sidecars alone, no database, no config needed")
	var viewerListen, adminListen listFlag
	fs.Var(&viewerListen, "viewer-listen", "viewer listen address(es), host:port, comma-separated; overrides viewer_listen")
	fs.Var(&adminListen, "admin-listen", "admin listen address(es), explicit private IP:port, comma-separated; overrides admin_listen")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	fail := func(format string, a ...any) int {
		log.Error(fmt.Sprintf(format, a...))
		return 1
	}
	if len(pos) != 0 || *data == "" {
		fmt.Fprintln(stderr, "usage: qmember serve --plane=viewer|admin|all --data <dir>  |  qmember serve --viewer-only --data <dir>")
		return 2
	}
	if *viewerOnly {
		if *plane != "" && *plane != "viewer" {
			fmt.Fprintln(stderr, "qmember serve: --viewer-only runs the viewer plane only")
			return 2
		}
		*plane = "viewer"
	}
	runViewer, runAdmin := false, false
	switch *plane {
	case "viewer":
		runViewer = true
	case "admin":
		runAdmin = true
	case "all":
		runViewer, runAdmin = true, true
	default:
		fmt.Fprintln(stderr, "qmember serve: --plane must be viewer, admin or all")
		return 2
	}

	// The viewer never writes to the data root, except SQLite's -wal/-shm
	// files under db/ when it opens the index read-only (ADR 0009); with
	// --viewer-only it opens no database and writes nothing. Only the admin
	// plane creates the layout and a default config.
	var root *dataroot.Root
	if runAdmin {
		root, err = dataroot.Init(*data)
	} else {
		root, err = dataroot.Open(*data)
	}
	if err != nil {
		return fail("%v", err)
	}
	cfg, err := dataroot.LoadConfig(root)
	if err != nil {
		if !*viewerOnly {
			return fail("%v", err)
		}
		log.Warn("config unreadable; --viewer-only continues with defaults", "err", err)
		cfg = dataroot.DefaultConfig()
	}
	if viewerListen.set {
		cfg.ViewerListen = viewerListen.vals
	}
	if adminListen.set {
		cfg.AdminListen = adminListen.vals
	}

	// Fail closed before anything binds (ADR 0009).
	if runAdmin {
		if err := admin.CheckListen(cfg.AdminListen); err != nil {
			return fail("%v", err)
		}
	}
	if runViewer && len(cfg.ViewerListen) == 0 {
		return fail("viewer plane: no listen address (viewer_listen or --viewer-listen)")
	}
	if *plane == "all" {
		log.Warn("--plane=all runs both planes in one process: development only (ADR 0022 §3)")
	}

	var listeners []*boundListener
	closeAll := func() {
		for _, l := range listeners {
			l.ln.Close()
		}
	}
	bind := func(planeName string, addrs []string) error {
		for _, a := range addrs {
			ln, err := net.Listen("tcp", a)
			if err != nil {
				return fmt.Errorf("%s plane: cannot bind %s: %w (no fallback address is tried)", planeName, a, err)
			}
			listeners = append(listeners, &boundListener{plane: planeName, ln: ln})
		}
		return nil
	}
	if runViewer {
		if err := bind("viewer", cfg.ViewerListen); err != nil {
			closeAll()
			return fail("%v", err)
		}
	}
	if runAdmin {
		if err := bind("admin", cfg.AdminListen); err != nil {
			closeAll()
			return fail("%v", err)
		}
	}

	var cleanups []func()
	defer func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}()

	// Background work of the admin plane (the sweep of expired uploads, the
	// posters) ends with this function, before the index closes under it.
	// It stops on the signal itself, not after the last open request: a
	// service manager signals a running ffmpeg too, and that must not look
	// like a file it can't read.
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	bgCtx, stopBackground := context.WithCancel(sigCtx)
	var workers sync.WaitGroup
	defer func() {
		stopBackground()
		workers.Wait()
	}()

	var adminHandler, viewerHandler http.Handler
	if runAdmin {
		ix, err := openAdminIndex(ctx, root, log)
		if err != nil {
			closeAll()
			return fail("%v", err)
		}
		cleanups = append(cleanups, func() { ix.Close() })
		if err := index.WriteCSV(root); err != nil {
			log.Warn("INDEX.csv not rewritten at start", "err", err)
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			log.Warn("ffprobe not found on PATH: finalise refuses every upload until it is installed (apt install ffmpeg)")
		}
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			log.Warn("ffmpeg not found on PATH: photos and videos get no still pictures until it is installed")
		}
		features := serveFeatures
		if cfg.AIURL != "" {
			features = append(slices.Clone(features), "ai") // §3.17, ADR 0027
		}
		adminHandler, err = admin.New(admin.Options{
			Root:       root,
			Config:     cfg,
			Index:      ix,
			ViewerPort: viewerPort(cfg.ViewerListen, listeners),
			Features:   features,
			Log:        log,
			Background: bgCtx,
			Workers:    &workers,
			AdminAddrs: boundAddrs(listeners, "admin"),
		})
		if err != nil {
			closeAll()
			return fail("%v", err)
		}
	}
	if runViewer {
		loc, closeLoc, err := viewerLocator(ctx, root, *viewerOnly, log)
		if err != nil {
			closeAll()
			return fail("%v", err)
		}
		cleanups = append(cleanups, closeLoc)
		viewerHandler, err = viewer.New(viewer.Options{Root: root, Locator: loc, Log: log})
		if err != nil {
			closeAll()
			return fail("%v", err)
		}
	}

	errc := make(chan error, len(listeners))
	for _, l := range listeners {
		h := viewerHandler
		if l.plane == "admin" {
			h = adminHandler
		}
		l.srv = &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			// No WriteTimeout: media streams and finalise run long (api.md
			// §3.4). tusd bounds its own requests with read and write
			// deadlines, which the admin plane clears for every other request.
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		}
		log.Info("listening", "plane", l.plane, "addr", l.ln.Addr().String(), "version", version.Version)
		go func(l *boundListener) {
			if err := l.srv.Serve(l.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("%s plane on %s: %w", l.plane, l.ln.Addr(), err)
			}
		}(l)
	}

	status := 0
	select {
	case <-sigCtx.Done():
		log.Info("shutting down")
	case err := <-errc:
		log.Error("serve failed", "err", err)
		status = 1
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, l := range listeners {
		l.srv.Shutdown(shutdownCtx)
	}
	return status
}

// openAdminIndex opens the index read-write. A missing database is rebuilt
// from the sidecars (ADR 0022 §1: copy the data root, start, done). The admin
// subcommands open it the same way, so running one of them first never
// leaves the server an empty memories table.
func openAdminIndex(ctx context.Context, root *dataroot.Root, log *slog.Logger) (*index.Index, error) {
	_, statErr := os.Stat(root.Abs(dataroot.DBFile))
	if errors.Is(statErr, os.ErrNotExist) {
		res, err := index.Reindex(ctx, root)
		if err != nil {
			return nil, fmt.Errorf("building the index from the sidecars: %w", err)
		}
		log.Info("index built from the sidecars", "memories", res.Memories, "problems", len(res.Problems))
	}
	ix, err := index.Open(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("%w (run `qmember reindex --data <dir>` to rebuild it)", err)
	}
	return ix, nil
}

// viewerLocator picks how the viewer finds a slug's directory: the read-only
// index with the sidecar map as fallback, or (--viewer-only, or no usable
// index) the sidecar map alone. Link state always comes from the sidecar.
func viewerLocator(ctx context.Context, root *dataroot.Root, viewerOnly bool, log *slog.Logger) (linkstate.Locator, func(), error) {
	scan, err := linkstate.NewScanLocator(root)
	if err != nil {
		return nil, nil, fmt.Errorf("scanning the sidecars: %w", err)
	}
	scan.Log = log
	if viewerOnly {
		log.Info("viewer-only: slug map built from the sidecars", "memories", scan.Len())
		return scan, func() {}, nil
	}
	ro, err := index.OpenReadOnly(ctx, root)
	if err != nil {
		log.Warn("index unavailable to the viewer; serving from the sidecar map", "err", err, "memories", scan.Len())
		return scan, func() {}, nil
	}
	return linkstate.Chain{Locators: []linkstate.Locator{linkstate.IndexLocator{Index: ro}, scan}, Log: log},
		func() { ro.Close() }, nil
}

// boundAddrs are the addresses a plane actually bound (a :0 port resolved).
func boundAddrs(bound []*boundListener, plane string) []string {
	var out []string
	for _, l := range bound {
		if l.plane == plane {
			out = append(out, l.ln.Addr().String())
		}
	}
	return out
}

// viewerPort is the viewer's port for viewer_base_url: the first configured
// viewer address, or the port it actually bound when that was 0.
func viewerPort(addrs []string, bound []*boundListener) int {
	for _, l := range bound {
		if l.plane == "viewer" {
			if a, ok := l.ln.Addr().(*net.TCPAddr); ok {
				return a.Port
			}
		}
	}
	for _, a := range addrs {
		if _, p, err := net.SplitHostPort(a); err == nil {
			if n, err := strconv.Atoi(p); err == nil && n > 0 {
				return n
			}
		}
	}
	return dataroot.DefaultViewerPort
}
