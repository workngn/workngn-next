package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettings(t *testing.T) {
	const valid = `{"host":"team.localhost:19893","socket":"/private/pg","port":"5432","database":"staging","runtime":"app","identity":"auth","issuer":"https://id.invalid","authorize":"https://id.invalid/login","token":"https://id.invalid/token","client":"team","roots":"system"}`
	c, err := parse([]byte(valid))
	if err != nil || c.host != "team.localhost:19893" {
		t.Fatal("valid settings")
	}
	for _, bad := range []string{"{}", valid + "{}", valid[:len(valid)-1] + `,"host":"other.invalid"}`, valid[:len(valid)-1] + `,"password":"never"}`} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	for _, host := range []string{"localhost:8080", "0.0.0.0:443", "127.0.0.1:8443", "*.invalid:8443", "team.invalid:0", "team.invalid", "team.invalid:99999", "TEAM.invalid:8080"} {
		if validHost(host) {
			t.Fatal("unsafe host accepted")
		}
	}
}
func TestPrivateFiles(t *testing.T) {
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if os.Chmod(path, 0700) != nil {
		t.Fatal("private root")
	}
	file := filepath.Join(path, "sample")
	if os.WriteFile(file, []byte("synthetic"), 0600) != nil {
		t.Fatal("fixture")
	}
	d, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := readPrivate(d, "sample"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(path, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivate(d, "link"); err == nil {
		t.Fatal("followed link")
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrivate(d, "sample"); err == nil {
		t.Fatal("read public file")
	}
}
