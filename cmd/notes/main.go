// Command notes is the whole application: server, health check, backup and recovery tools.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // the container has no time zone files

	"notes/internal/auth"
	"notes/internal/backup"
	"notes/internal/config"
	"notes/internal/media"
	"notes/internal/server"
	"notes/internal/store"
	"notes/web"
)

const usage = `Usage: notes <command>

  serve                          run the application (default)
  backup                         make a backup now
  restore [--replace] [snapshot] restore a backup; the key is read from standard input
  reset-password <user>          print a link that sets a new password and turns off the second factor
  healthcheck                    exit with 0 when the server answers
`

const trashDays = 30

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	syscall.Umask(0o077)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"serve"}
	}
	cfg, err := config.Load()
	if err == nil {
		err = run(ctx, cfg, args[0], args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "notes:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg *config.Config, cmd string, args []string) error {
	switch cmd {
	case "serve":
		return serve(ctx, cfg)
	case "healthcheck":
		return healthcheck(ctx, cfg)
	case "backup":
		st, _, bk, err := open(ctx, cfg, filepath.Join(cfg.DataDir, "tmp-cli"))
		if err != nil {
			return err
		}
		defer st.Close()
		return bk.Run(ctx)
	case "restore":
		return restore(ctx, cfg, args)
	case "reset-password":
		return resetPassword(ctx, cfg, args)
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", cmd)
}

func open(ctx context.Context, cfg *config.Config, tmp string) (*store.Store, *media.Files, *backup.Manager, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, nil, err
	}
	files, err := media.NewFiles(cfg.FilesDir(), tmp)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("data directory: %w (it must belong to uid %d)", err, os.Getuid())
	}
	st, err := store.Open(ctx, cfg.DBPath())
	if err != nil {
		return nil, nil, nil, err
	}
	bk, err := backup.New(cfg.BackupDir, tmp, cfg.DataDir, cfg.IdentityPath(), cfg.BackupRecipient, st, files)
	if err != nil {
		st.Close()
		return nil, nil, nil, err
	}
	return st, files, bk, nil
}

func serve(ctx context.Context, cfg *config.Config) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	unlock, err := backup.Lock(filepath.Join(cfg.DataDir, "lock"))
	if err != nil {
		return fmt.Errorf("cannot lock %s, is another instance running, and does the directory belong to uid %d? %w", cfg.DataDir, os.Getuid(), err)
	}
	defer unlock()
	st, files, bk, err := open(ctx, cfg, cfg.TmpDir())
	if err != nil {
		return err
	}
	defer st.Close()
	srv, err := server.New(ctx, cfg, st, files, bk, web.Files())
	if err != nil {
		return err
	}
	if code := srv.SetupCode(); code != "" {
		slog.Info("no account yet, open the application and use this code to create the administrator", "url", cfg.PublicURL.String(), "setup_code", code)
	}
	if !cfg.Secure() {
		slog.Warn("NOTES_PUBLIC_URL is not HTTPS: use this only for a test on localhost; installation and recording need HTTPS elsewhere")
	}
	go bk.Loop(ctx, cfg.BackupAt)
	go housekeeping(ctx, st, files)

	h := srv.HTTPServer()
	done := make(chan error, 1)
	go func() { done <- h.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.Addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := h.Shutdown(stop); err != nil {
		h.Close()
	}
	return nil
}

func housekeeping(ctx context.Context, st *store.Store, files *media.Files) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := clean(ctx, st, files); err != nil && ctx.Err() == nil {
			slog.Error("housekeeping", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func clean(ctx context.Context, st *store.Store, files *media.Files) error {
	old, err := st.PurgeTrash(ctx, time.Now().AddDate(0, 0, -trashDays).UnixMilli())
	files.RemoveAll(old)
	known, err2 := st.AllFiles(ctx)
	if err2 == nil {
		err2 = files.Sweep(known)
	}
	return errors.Join(err, err2, st.PurgeAuth(ctx))
}

func healthcheck(ctx context.Context, cfg *config.Config) error {
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return nil
}

func restore(ctx context.Context, cfg *config.Config, args []string) error {
	replace, name := false, ""
	for _, a := range args {
		if a == "--replace" {
			replace = true
		} else {
			name = a
		}
	}
	unlock, err := backup.Lock(filepath.Join(cfg.DataDir, "lock"))
	if err != nil {
		return errors.New("stop the application first")
	}
	defer unlock()
	key, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return err
	}
	if replace {
		if _, err := backup.ParseKey(string(key)); err != nil {
			return err
		}
		undo, dir, err := setAside(cfg)
		if err != nil {
			return err
		}
		fmt.Println("current data moved to", dir)
		defer func() { undo() }()
		res, err := backup.Restore(ctx, cfg.BackupDir, string(key), name, cfg.DBPath(), cfg.FilesDir(), cfg.IdentityPath())
		if err != nil {
			return fmt.Errorf("%w; the current data was put back", err)
		}
		undo = func() {}
		return report(res)
	}
	res, err := backup.Restore(ctx, cfg.BackupDir, string(key), name, cfg.DBPath(), cfg.FilesDir(), cfg.IdentityPath())
	if err != nil {
		return err
	}
	return report(res)
}

// setAside moves the present data out of the way instead of deleting it.
func setAside(cfg *config.Config) (undo func(), dir string, err error) {
	dir = filepath.Join(cfg.DataDir, "before-restore-"+time.Now().UTC().Format("20060102T150405Z"))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, "", err
	}
	var moved [][2]string
	undo = func() {
		for _, m := range moved {
			os.RemoveAll(m[0]) // what a failed restore may have left
			os.Rename(m[1], m[0])
		}
		os.Remove(dir)
	}
	for _, p := range []string{cfg.DBPath(), cfg.DBPath() + "-wal", cfg.DBPath() + "-shm", cfg.FilesDir(), cfg.IdentityPath()} {
		to := filepath.Join(dir, filepath.Base(p))
		if err := os.Rename(p, to); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			undo()
			return nil, "", err
		}
		moved = append(moved, [2]string{p, to})
	}
	return undo, dir, nil
}

func report(res *backup.Restored) error {
	fmt.Printf("restored snapshot %s with %d attachments\n", res.Snapshot, res.Files)
	for _, m := range res.Missing {
		fmt.Println("missing attachment:", m)
	}
	return nil
}

func resetPassword(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: notes reset-password <user>")
	}
	st, err := store.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	u, err := st.UserByName(ctx, args[0])
	if err != nil {
		return err
	}
	token := auth.NewToken()
	if err := st.CreateLink(ctx, auth.HashToken(token), &store.Link{ID: auth.NewID(), UserID: u.ID}, time.Hour); err != nil {
		return err
	}
	fmt.Printf("Open this link within one hour:\n%s/#/reset/%s\n", cfg.PublicURL, token)
	return nil
}
