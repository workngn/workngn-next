package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Only data is portable. Never execute SQL from the archive or copy
// postmaster files, sessions, invitations, memberships or enabled flags.
var portable = []string{
	"operator.accounts(alias,subject)",
	"hosted.users", "hosted.identities", "hosted.workspaces", "hosted.assignment_refs",
	"hosted.channels", "hosted.messages", "hosted.tickets", "hosted.ticket_activity",
	"hosted.direct_pairs", "hosted.direct_posts", "hosted.ticket_checklists",
	"hosted.message_reactions",
}

func backup(ctx context.Context, tx pgx.Tx, dir string) error {
	var manifest strings.Builder
	fmt.Fprintln(&manifest, localVersion)
	for i, table := range portable {
		path := filepath.Join(dir, fmt.Sprintf("%02d.bin", i))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = tx.Conn().PgConn().CopyTo(ctx, io.MultiWriter(f, h), "COPY "+table+" TO STDOUT (FORMAT binary)")
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "%s %x\n", table, h.Sum(nil))
	}
	return writeNew(filepath.Join(dir, "contents"), manifest.String())
}

func verifyArchive(dir string) error {
	if privateTree(dir) != nil {
		return errUnsafe
	}
	return readArchive(context.Background(), nil, dir)
}

// Check the original before creating a destination, then hash the exact
// bytes consumed by COPY inside the restore transaction.
func readArchive(ctx context.Context, tx pgx.Tx, dir string) error {
	var manifest strings.Builder
	raw, err := os.ReadFile(filepath.Join(dir, "contents"))
	if err != nil {
		return err
	}
	version, _, _ := strings.Cut(string(raw), "\n")
	const mentions = "workngn-local-1-pg19-schema18"
	const previous = "workngn-local-1-pg19-schema15"
	if version != localVersion && version != mentions && version != previous && version != "workngn-local-1-pg19-schema17" && version != "workngn-local-1-pg19-schema16" {
		return errUnsafe
	}
	tables := portable
	if version != localVersion {
		tables = tables[:len(tables)-1]
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(tables)+1 {
		return errUnsafe
	}
	fmt.Fprintln(&manifest, version)
	for i, table := range tables {
		f, err := os.Open(filepath.Join(dir, fmt.Sprintf("%02d.bin", i)))
		if err != nil {
			return err
		}
		h := sha256.New()
		if tx == nil {
			_, err = io.Copy(h, f)
		} else {
			target := table
			if version != localVersion && version != mentions && table == "hosted.messages" {
				target = "hosted.messages(workspace_id,channel_id,id,position,parent_id,body,created_at,author_id)"
			}
			if version == previous && table == "hosted.users" {
				target = "hosted.users(id)"
			}
			_, err = tx.Conn().PgConn().CopyFrom(ctx, io.TeeReader(f, h), "COPY "+target+" FROM STDIN (FORMAT binary)")
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "%s %x\n", table, h.Sum(nil))
	}
	if string(raw) != manifest.String() {
		return errUnsafe
	}
	return nil
}

func restore(ctx context.Context, tx pgx.Tx, dir, grants, closed string) error {
	// Ticket creation normally generates a position and a first history
	// record. Retain the originals. Keep FK, uniqueness and content checks.
	if _, err := tx.Exec(ctx, "ALTER TABLE hosted.tickets DISABLE TRIGGER ticket_position, DISABLE TRIGGER record_activity"); err != nil {
		return err
	}
	if err := readArchive(ctx, tx, dir); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "ALTER TABLE hosted.tickets ENABLE TRIGGER ticket_position, ENABLE TRIGGER record_activity"); err != nil {
		return err
	}
	// Reconcile closures after the snapshot before granting any access.
	if closed != "-" {
		for _, alias := range strings.Split(closed, ",") {
			tag, err := tx.Exec(ctx, `UPDATE hosted.users SET closed_at=coalesce(closed_at,clock_timestamp())
 WHERE id=(SELECT user_id FROM hosted.identities i JOIN operator.accounts a ON i.subject=a.subject::text
 WHERE i.issuer=$1 AND a.alias=$2)`, localIssuer, alias)
			if err != nil || tag.RowsAffected() != 1 {
				return errUnsafe
			}
		}
	}
	// No period from the archive is eligible for a new membership. Old
	// direct conversations remain sealed, even between returning members.
	if grants != "none" {
		for _, grant := range strings.Split(grants, ",") {
			parts := strings.Split(grant, ":")
			if len(parts) != 3 || !validAlias.MatchString(parts[1]) {
				return errUnsafe
			}
			tag, err := tx.Exec(ctx, `INSERT INTO hosted.memberships(workspace_id,user_id,role,active)
 SELECT $1,i.user_id,$3,true FROM hosted.identities i
 JOIN operator.accounts a ON i.issuer=$4 AND i.subject=a.subject::text
 WHERE a.alias=$2`, parts[0], parts[1], parts[2], localIssuer)
			if err != nil || tag.RowsAffected() != 1 {
				return errUnsafe
			}
			if _, err = tx.Exec(ctx, "UPDATE operator.accounts SET enabled=true WHERE alias=$1", parts[1]); err != nil {
				return err
			}
		}
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
 SELECT FROM hosted.workspaces w WHERE NOT EXISTS (SELECT FROM hosted.memberships m
 WHERE w.id=m.workspace_id AND m.active AND m.role='owner')
 OR w.seat_limit<(SELECT count(*) FROM hosted.memberships m WHERE m.workspace_id=w.id AND m.active))
 AND (SELECT count(*) FROM operator.accounts) BETWEEN 1 AND 32
 AND NOT EXISTS (SELECT FROM hosted.identities i WHERE issuer<>$1 OR
 NOT EXISTS (SELECT FROM operator.accounts a WHERE a.subject::text=i.subject))`, localIssuer).Scan(&ok)
	if err != nil || !ok {
		return errUnsafe
	}
	return nil
}
