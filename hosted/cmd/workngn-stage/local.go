package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

const localIssuer = "operator.local.v1"
const localVersion = "workngn-local-1-pg19-schema19"

var errUnsafe = errors.New("unsafe private directory or unexpected local storage")

type localOptions struct{ mode, dir, accounts, archive, grants, closed string }

func (o localOptions) valid() bool {
	if o.mode == "" {
		return o == (localOptions{})
	}
	if runtime.GOOS != "darwin" || o.dir == "" || o.dir == o.archive {
		return false
	}
	if (o.mode == "restore") != (o.closed != "") {
		return false
	}
	switch o.mode {
	case "init", "disable", "enable":
		if o.grants != "" || o.archive != "" {
			return false
		}
		names := strings.Split(o.accounts, ",")
		if len(names) > 32 || (o.mode != "init" && len(names) != 1) {
			return false
		}
		seen := map[string]bool{}
		for _, name := range names {
			if !validAlias.MatchString(name) || seen[name] {
				return false
			}
			seen[name] = true
		}
		return true
	case "open":
		return o.accounts == "" && o.archive == "" && o.grants == ""
	case "backup":
		return o.accounts == "" && o.archive != "" && o.grants == ""
	case "restore":
		return o.accounts == "" && o.archive != "" && o.grants != ""
	}
	return false
}

func private(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && info.Mode().Perm()&0077 == 0 &&
		(info.IsDir() || info.Mode().IsRegular() && st.Nlink == 1)
}

// Check every component within the cluster, including pg_wal. No
// tablespaces, socket files or links to existing application data.
func privateTree(dir string) error {
	return filepath.Walk(dir, func(_ string, info fs.FileInfo, err error) error {
		if err != nil || !private(info) {
			return errUnsafe
		}
		return nil
	})
}

func lockLocal(dir string, create bool) (*os.File, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" || strings.ContainsAny(dir, "\r\n") {
		return nil, errUnsafe
	}
	parent := filepath.Dir(dir)
	real, err := filepath.EvalSymlinks(parent)
	if err != nil || real != parent {
		return nil, errUnsafe
	}
	info, err := os.Stat(parent)
	if err != nil || !private(info) || !info.IsDir() {
		return nil, errUnsafe
	}
	if create {
		if err := os.Mkdir(dir, 0700); err != nil {
			return nil, errUnsafe
		}
	}
	info, err = os.Lstat(dir)
	if err != nil || !private(info) || !info.IsDir() {
		return nil, errUnsafe
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, errUnsafe
	}
	check, err := f.Stat()
	if err != nil || !os.SameFile(info, check) || syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, errUnsafe
	}
	return f, nil
}

func writeNew(path string, body string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	return errors.Join(err, f.Sync(), f.Close())
}

// Bind a local folder to the generated server configuration. Never boot
// changed PostgreSQL configuration or silently upgrade a data directory.
func settings(data string) (string, error) {
	h := sha256.New()
	for _, file := range []string{"postgresql.conf", "postgresql.auto.conf", "pg_ident.conf", "pg_hba.conf"} {
		b, e := os.ReadFile(filepath.Join(data, file))
		if e != nil {
			return "", errUnsafe
		}
		fmt.Fprintf(h, "%d:", len(b))
		h.Write(b)
	}
	return fmt.Sprintf("%s\n%x\n", localVersion, h.Sum(nil)), nil
}

func runLocal(ctx context.Context, bin string, o localOptions) (err error) {
	if !o.valid() || o.mode == "" || os.Geteuid() == 0 {
		return errUnsafe
	}
	create := o.mode == "init" || o.mode == "restore"
	var archive *os.File
	if o.archive != "" {
		if strings.HasPrefix(o.archive+"/", o.dir+"/") || strings.HasPrefix(o.dir+"/", o.archive+"/") {
			return errUnsafe
		}
		var e error
		archive, e = lockLocal(o.archive, o.mode == "backup")
		if e != nil {
			return errors.New("use a separate private archive folder, new for backup and existing for restore")
		}
		defer archive.Close()
		if o.mode == "restore" && verifyArchive(o.archive) != nil {
			return errors.New("backup is incomplete, changed or incompatible")
		}
	}
	root, e := lockLocal(o.dir, create)
	if e != nil {
		return errors.New("cannot lock local folder. Check private parent, folder location and running instances. Init and restore require a new folder")
	}
	defer root.Close()
	c := &cluster{bin: bin, local: o.dir}
	marker := filepath.Join(o.dir, "ready")
	var expected string
	if !create {
		if privateTree(o.dir) != nil {
			return errUnsafe
		}
		for _, name := range []string{"postmaster.pid", "standby.signal", "recovery.signal", "backup_label"} {
			if _, err := os.Lstat(filepath.Join(c.data(), name)); !errors.Is(err, os.ErrNotExist) {
				return errors.New("PostgreSQL is running or needs operator recovery. Do not remove lock files")
			}
		}
		version, e := os.ReadFile(filepath.Join(c.data(), "PG_VERSION"))
		if e != nil || string(version) != "19\n" {
			return errUnsafe
		}
		raw, e := os.ReadFile(marker)
		header, problem := settings(c.data())
		if e != nil || problem != nil || !strings.HasPrefix(string(raw), header) {
			return errors.New("missing or incompatible local format. Do not initialize an existing workspace")
		}
		expected = strings.TrimPrefix(string(raw), header)
	}
	setup, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	// Guard startup even if pg_ctl or this process dies before PostgreSQL
	// creates postmaster.pid. A failed start needs manual inspection.
	active := filepath.Join(o.dir, "in-use")
	if writeNew(active, localVersion) != nil {
		return errors.New("previous startup interrupted. Check for a running cluster before recovery")
	}
	if root.Sync() != nil {
		return errUnsafe
	}
	defer func() {
		if e := c.close(); e != nil || !c.started {
			err = errors.New("PostgreSQL startup or shutdown incomplete. Check the private cluster and process before recovery")
			return
		}
		if os.Remove(active) != nil || root.Sync() != nil {
			err = errUnsafe
		} else if err == nil && o.mode != "open" {
			fmt.Println("Completed local", o.mode)
		}
	}()
	if e = c.start(setup, create); e != nil {
		return errUnsafe
	}
	owner, e := c.pool(setup, "staging", "migrator")
	if e != nil {
		return errUnsafe
	}
	defer owner.Close()
	id, e := c.inspect(setup)
	if e != nil || (!create && expected != id) {
		return errors.New("cluster, PostgreSQL version or role isolation check failed")
	}
	if e = pgx.BeginFunc(setup, owner, func(tx pgx.Tx) error {
		if create {
			if _, err := tx.Exec(setup, localSchema); err != nil {
				return err
			}
		}
		if e := validateSchema(setup, tx); e != nil {
			return e
		}
		if _, err := tx.Exec(setup, "UPDATE hosted.sessions SET active=false WHERE active"); err != nil {
			return err
		}
		switch o.mode {
		case "init":
			for _, name := range strings.Split(o.accounts, ",") {
				if _, err := tx.Exec(setup, "INSERT INTO operator.accounts(alias,enabled) VALUES ($1,true)", name); err != nil {
					return err
				}
			}
		case "disable", "enable":
			return changeAccess(setup, tx, o.accounts, o.mode == "enable")
		case "backup":
			return backup(setup, tx, o.archive)
		case "restore":
			return restore(setup, tx, o.archive, o.grants, o.closed)
		case "open":
			rows, err := tx.Query(setup, `SELECT alias,subject::text FROM operator.accounts a WHERE enabled
 AND NOT EXISTS(SELECT FROM hosted.identities i JOIN hosted.users u ON i.user_id=u.id
 WHERE i.issuer=$1 AND i.subject=a.subject::text AND u.closed_at IS NOT NULL)`, localIssuer)
			if err != nil {
				return err
			}
			c.accounts = map[string]string{}
			for rows.Next() {
				var name, sub string
				if err := rows.Scan(&name, &sub); err != nil {
					return err
				}
				c.accounts[name] = sub
			}
			if len(c.accounts) == 0 {
				return errUnsafe
			}
			return rows.Err()
		}
		return nil
	}); e != nil {
		return errors.New("local operation refused. Check schema, roster, independent grants and backup integrity. No workspace was opened")
	}
	owner.Close()
	if create {
		header, problem := settings(c.data())
		if problem != nil || writeNew(marker, header+id) != nil || root.Sync() != nil {
			return errUnsafe
		}
	}
	if o.mode == "backup" && archive.Sync() != nil {
		return errUnsafe
	}
	if o.mode != "open" {
		return nil
	}
	if c.clients(setup) != nil {
		return errors.New("cannot connect isolated service roles")
	}
	cancel()
	if serve(ctx, c) != nil {
		return errors.New("could not serve local staging")
	}
	return nil
}

const localSchema = `
 CREATE SCHEMA operator;
 CREATE TABLE operator.accounts (
 alias text PRIMARY KEY CHECK (alias ~ '^[a-z][a-z0-9-]{0,23}$'),
 subject uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
 enabled boolean NOT NULL DEFAULT false
 );`

func (c *cluster) inspect(ctx context.Context) (string, error) {
	admin, err := c.pool(ctx, "staging", "bootstrap")
	if err != nil {
		return "", err
	}
	defer admin.Close()
	var id string
	err = admin.QueryRow(ctx, `SELECT system_identifier::text FROM pg_control_system()
 WHERE current_setting('listen_addresses')='' AND current_setting('server_version_num')::int/10000=19
 AND current_setting('data_directory')=$1 AND current_setting('fsync')='on' AND current_setting('full_page_writes')='on'
 AND current_setting('synchronous_commit')='on' AND NOT pg_is_in_recovery()
 AND (SELECT count(*) FROM pg_roles WHERE rolname IN ('app','auth','migrator','workngn_identity','workngn_runtime')
   AND rolcanlogin=(rolname IN ('app','auth','migrator')) AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))=5
 AND NOT EXISTS (SELECT FROM pg_roles r,pg_roles m
    WHERE r.rolname IN ('app','auth','migrator','workngn_identity','workngn_runtime')
    AND r.oid<>m.oid AND pg_has_role(r.oid,m.oid,'MEMBER')
    AND (r.rolname,m.rolname) NOT IN (('migrator','pg_database_owner'),('app','workngn_runtime'),('auth','workngn_identity')))
 AND pg_has_role('app','workngn_runtime','USAGE') AND pg_has_role('auth','workngn_identity','USAGE')`, c.data()).Scan(&id)
	return id + "\n", err
}

func validateSchema(ctx context.Context, tx pgx.Tx) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT (SELECT array_agg(version ORDER BY version) FROM hosted.schema_version)=ARRAY(SELECT generate_series(1,19))
 AND to_regnamespace('sandbox') IS NULL AND to_regprocedure('hosted.baseline_usage(text)') IS NULL
 AND NOT EXISTS (SELECT FROM hosted.users u WHERE u.closed_at IS NOT NULL AND (
     EXISTS (SELECT FROM hosted.memberships m WHERE m.user_id=u.id AND m.active)
     OR EXISTS (SELECT FROM hosted.sessions s WHERE s.user_id=u.id AND s.active)))
 AND (SELECT count(*) FROM pg_trigger WHERE tgenabled='O' AND
     (tgrelid,tgname) IN (('hosted.memberships'::regclass,'ownership_membership'),
                          ('hosted.assignment_refs'::regclass,'ownership_name')))=2
 AND (SELECT count(*) FROM pg_trigger WHERE tgenabled='O' AND
     (tgrelid,tgname) IN (('hosted.sessions'::regclass,'require_open_session'),
                          ('hosted.memberships'::regclass,'require_open_member')))=2
 AND NOT EXISTS(SELECT FROM pg_roles WHERE rolname IN ('app','auth') AND (
   has_schema_privilege(oid,'operator','USAGE') OR has_table_privilege(oid,'hosted.sessions','SELECT,INSERT,UPDATE,DELETE')
   OR has_table_privilege(oid,'hosted.identities','SELECT,INSERT,UPDATE,DELETE')
   OR has_table_privilege(oid,'hosted.message_reactions','INSERT,UPDATE,DELETE,TRUNCATE')
   OR has_table_privilege(oid,'hosted.message_reactions','SELECT')<>(rolname='app')
   OR has_table_privilege(oid,'hosted.ownership_offers','SELECT,INSERT,UPDATE,DELETE')
   OR has_function_privilege(oid,'hosted.ownership(text,text,uuid,uuid)','EXECUTE')<>(rolname='app')
   OR has_function_privilege(oid,'hosted.post_mentioned_message(text,text,text,text,uuid[])','EXECUTE')<>(rolname='app')
   OR has_function_privilege(oid,'hosted.set_reaction(text,text,text,text,boolean)','EXECUTE')<>(rolname='app')
   OR has_function_privilege(oid,'hosted.prepare_closure()','EXECUTE')<>(rolname='app')
   OR has_function_privilege(oid,'hosted.close_account(uuid)','EXECUTE')<>(rolname='app')
   OR has_function_privilege(oid,'hosted.issue(text,text,text)','EXECUTE')<>(rolname='auth')
   OR has_table_privilege(oid,'hosted.tickets','SELECT')<>(rolname='app')))
 AND NOT EXISTS(SELECT FROM pg_roles r WHERE r.rolname IN ('app','auth') AND (
   has_table_privilege(r.oid,'operator.accounts','SELECT,INSERT,UPDATE,DELETE')
   OR has_function_privilege(r.oid,'hosted.resolve_session()','EXECUTE')<>(r.rolname='app')))
 AND (SELECT relrowsecurity FROM pg_class WHERE oid='hosted.message_reactions'::regclass)
 AND (SELECT relrowsecurity FROM pg_class WHERE oid='hosted.tickets'::regclass)`).Scan(&ok)
	if err != nil || !ok {
		return errUnsafe
	}
	return nil
}

func changeAccess(ctx context.Context, tx pgx.Tx, name string, enable bool) error {
	var sub string
	if err := tx.QueryRow(ctx, `UPDATE operator.accounts a SET enabled=$2 WHERE alias=$1 AND enabled<>$2
 AND (NOT $2 OR NOT EXISTS(SELECT FROM hosted.identities i JOIN hosted.users u ON i.user_id=u.id
 WHERE i.issuer=$3 AND i.subject=a.subject::text AND u.closed_at IS NOT NULL))
 RETURNING subject::text`, name, enable, localIssuer).Scan(&sub); err != nil {
		return err
	}
	if enable {
		return nil
	}
	// Suspension preserves membership roles, including the only workspace
	// owner. End DM continuity and outstanding invitations independently.
	if _, err := tx.Exec(ctx, `UPDATE hosted.memberships SET direct_period=gen_random_uuid()
 WHERE user_id=(SELECT user_id FROM hosted.identities WHERE issuer=$1 AND subject=$2)`, localIssuer, sub); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE hosted.invitations SET status='revoked' WHERE status='pending' AND
 ((issuer=$1 AND subject=$2) OR invited_by=(SELECT user_id FROM hosted.identities WHERE issuer=$1 AND subject=$2))`, localIssuer, sub)
	return err
}
