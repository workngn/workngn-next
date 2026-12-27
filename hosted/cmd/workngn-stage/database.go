package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	hosteddb "github.com/workngn/workngn-next/hosted"
)

type cluster struct {
	bin, dir          string // dir is always an ephemeral private socket directory
	local             string // durable root, never removed
	accounts          map[string]string
	started           bool
	runtime, identity *pgxpool.Pool
}

func (c *cluster) tool(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, filepath.Join(c.bin, name), args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "HOME=" + c.dir, "PGPASSFILE=" + os.DevNull}
	cmd.Dir = c.dir
	return cmd.Run()
}

func (c *cluster) pool(ctx context.Context, db, user string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig("host=" + c.dir + " port=5432 dbname=" + db + " user=" + user + " sslmode=disable")
	if err != nil || cfg.ConnConfig.Host != c.dir || len(cfg.ConnConfig.Fallbacks) != 0 || cfg.ConnConfig.TLSConfig != nil {
		return nil, errors.New("unexpected database configuration")
	}
	cfg.MaxConns = 8
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	return pgxpool.NewWithConfig(ctx, cfg)
}

func (c *cluster) init(ctx context.Context) error {
	if err := c.start(ctx, true); err != nil {
		return err
	}
	return c.clients(ctx)
}

func (c *cluster) data() string {
	if c.local != "" {
		return filepath.Join(c.local, "data")
	}
	return filepath.Join(c.dir, "data")
}

func (c *cluster) start(ctx context.Context, create bool) error {
	if os.Geteuid() == 0 || !filepath.IsAbs(c.bin) {
		return errors.New("use a non-root user and an absolute PostgreSQL binary directory")
	}
	for _, name := range []string{"initdb", "pg_ctl", "postgres"} {
		info, err := os.Stat(filepath.Join(c.bin, name))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return errors.New("missing PostgreSQL executable")
		}
	}
	dir, err := os.MkdirTemp("/tmp", "workngn-stage-")
	if err != nil {
		return err
	}
	c.dir = dir
	// This standalone process never inherits libpq configuration or a home
	// containing credentials. The PostgreSQL server uses a private socket only.
	os.Clearenv()
	os.Setenv("HOME", dir)
	os.Setenv("PGPASSFILE", os.DevNull)
	data := c.data()
	if create {
		if err = c.tool(ctx, "initdb", "-D", data, "-U", "bootstrap", "--auth-local=trust", "--auth-host=reject", "--encoding=UTF8", "--no-locale"); err != nil {
			return err
		}
	}
	options := "-h '' -k " + dir + " -c unix_socket_permissions=0700 -c log_statement=none -c log_min_error_statement=panic -c log_parameter_max_length_on_error=0"
	if err = ctx.Err(); err != nil {
		return err
	}
	// Let pg_ctl finish starting its child on cancellation so cleanup
	// cannot race a PostgreSQL process about to create postmaster.pid.
	startup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 70*time.Second)
	defer cancel()
	if err = c.tool(startup, "pg_ctl", "-D", data, "-l", filepath.Join(dir, "server.log"), "-o", options, "-w", "start"); err != nil {
		return err
	}
	c.started = true
	if !create {
		return nil
	}
	admin, err := c.pool(ctx, "postgres", "bootstrap")
	if err != nil {
		return err
	}
	defer admin.Close()
	for _, sql := range []string{
		"CREATE ROLE migrator LOGIN",
		"CREATE ROLE workngn_runtime NOLOGIN",
		"CREATE ROLE workngn_identity NOLOGIN",
		"CREATE ROLE app LOGIN IN ROLE workngn_runtime",
		"CREATE ROLE auth LOGIN IN ROLE workngn_identity",
		"CREATE DATABASE staging OWNER migrator",
	} {
		if _, err = admin.Exec(ctx, sql); err != nil {
			return err
		}
	}
	owner, err := c.pool(ctx, "staging", "migrator")
	if err != nil {
		return err
	}
	defer owner.Close()
	if err = hosteddb.Migrate(ctx, owner); err != nil {
		return err
	}
	return nil
}

func (c *cluster) clients(ctx context.Context) error {
	var err error
	c.runtime, err = c.pool(ctx, "staging", "app")
	if err != nil {
		return err
	}
	c.identity, err = c.pool(ctx, "staging", "auth")
	if err != nil {
		return err
	}
	if err = c.runtime.Ping(ctx); err != nil {
		return err
	}
	return c.identity.Ping(ctx)
}

func (c *cluster) close() error {
	if c.runtime != nil {
		c.runtime.Close()
	}
	if c.identity != nil {
		c.identity.Close()
	}
	if c.dir == "" {
		return nil
	}
	data := c.data()
	if _, err := os.Stat(filepath.Join(data, "postmaster.pid")); c.started || (c.local == "" && !os.IsNotExist(err)) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := c.tool(ctx, "pg_ctl", "-D", data, "-m", "fast", "-w", "stop"); err != nil {
			return err
		}
	}
	// Retain diagnostics when startup may still be in progress.
	if c.local != "" && !c.started {
		return nil
	}
	if !strings.HasPrefix(c.dir, "/tmp/workngn-stage-") {
		return errors.New("unexpected storage location")
	}
	return os.RemoveAll(c.dir)
}
