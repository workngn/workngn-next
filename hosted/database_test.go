package hosteddb

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Never use a caller's connection string, home, cluster or service files.
func cluster(t *testing.T) string {
	t.Helper()
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "PG") {
			t.Setenv(key, "")
		}
	}
	dir, err := os.MkdirTemp("/tmp", "wng-db-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	t.Setenv("HOME", dir)
	t.Setenv("PGPASSFILE", os.DevNull)
	data := filepath.Join(dir, "cluster")
	tool(t, "initdb", "-D", data, "-U", "fixture", "--auth-local=trust", "--auth-host=reject", "--encoding=UTF8", "--no-locale")
	tool(t, "pg_ctl", "-D", data, "-l", filepath.Join(dir, "server.log"), "-o", "-h '' -k "+dir+" -c unix_socket_permissions=0700", "-w", "start")
	t.Cleanup(func() { tool(t, "pg_ctl", "-D", data, "-m", "immediate", "-w", "stop") })
	return dir
}

func tool(t *testing.T, name string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LC_ALL=C", "PGPASSFILE=" + os.DevNull}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s failed: %v %s", name, err, out)
	}
}

func pool(t *testing.T, dir, db, role string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig("host=" + dir + " port=5432 dbname=" + db + " user=" + role + " sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.Host != dir || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("unexpected socket")
	}
	cfg.MaxConns = 10
	p, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}
