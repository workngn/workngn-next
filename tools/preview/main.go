// Command preview builds local test archives of the committed application.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed QUICKSTART.md
var guide []byte

var targets = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}
var programs = []string{"workngn-next", "workngn-handoff", "workngn-publish"}
var buildArgs = []string{"build", "-trimpath", "-buildvcs=false", "-ldflags=-buildid="}

type artifact struct {
	Target string `json:"target"`
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type manifest struct {
	Commit   string     `json:"applicationCommit"`
	Go       string     `json:"goVersion"`
	Build    []string   `json:"goCommand"`
	Cgo      bool       `json:"cgoEnabled"`
	Guide    string     `json:"quickstartSHA256"`
	Archives []artifact `json:"archives"`
}

func main() {
	out := flag.String("out", "", "new output directory (required)")
	target := flag.String("target", "", "one OS/architecture, or omit for all")
	flag.Parse()
	if *out == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*out, *target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func selectTargets(target string) ([]string, error) {
	if target == "" {
		return targets, nil
	}
	for _, v := range targets {
		if v == target {
			return []string{v}, nil
		}
	}
	return nil, fmt.Errorf("unsupported target %q, choose %s", target, strings.Join(targets, ", "))
}

func run(out, target string) error {
	selected, err := selectTargets(target)
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "workngn-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	src := filepath.Join(temp, "src")
	rev, err := export(src)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(src, "QUICKSTART.md"), guide, 0644); err != nil {
		return err
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return err
	}
	m := manifest{Commit: rev, Go: runtime.Version(), Build: buildArgs, Guide: fmt.Sprintf("%x", sha256.Sum256(guide))}
	var sums strings.Builder
	for _, t := range selected {
		fmt.Println("Building", t)
		a, err := build(src, out, t, rev)
		if err != nil {
			return err
		}
		m.Archives = append(m.Archives, a)
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.File)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err = os.WriteFile(filepath.Join(out, "manifest.json"), data, 0644); err != nil {
		return err
	}
	fmt.Fprintf(&sums, "%x  manifest.json\n", sha256.Sum256(data))
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(sums.String()), 0644)
}

// Export one immutable tree. Local changes and ignored files must never enter
// embedded assets or be attributed to the recorded application revision.
func export(dir string) (string, error) {
	raw, err := exec.Command("git", "--no-replace-objects", "rev-parse", "--verify", "HEAD^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("read Git revision: %w", err)
	}
	rev := strings.TrimSpace(string(raw))
	data, err := exec.Command("git", "--no-replace-objects", "archive", "--format=tar", rev).Output()
	if err != nil {
		return "", fmt.Errorf("export application: %w", err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return rev, nil
		}
		if err != nil {
			return "", err
		}
		switch h.Typeflag {
		case tar.TypeXGlobalHeader:
			continue
		case tar.TypeDir:
			err = root.MkdirAll(h.Name, 0700)
		case tar.TypeReg:
			var body []byte
			body, err = io.ReadAll(tr)
			if err == nil {
				err = root.WriteFile(h.Name, body, 0600)
			}
		default:
			return "", fmt.Errorf("unsupported source entry %q", h.Name)
		}
		if err != nil {
			return "", err
		}
	}
}

func build(dir, out, target, rev string) (artifact, error) {
	osName, arch, _ := strings.Cut(target, "/")
	name := "workngn-next-" + rev[:12] + "-" + osName + "-" + arch
	a := artifact{Target: target, File: name + ".tar.gz"}
	for _, binary := range programs {
		pkg := "./cmd/" + binary
		if binary == "workngn-next" {
			pkg = "."
		}
		cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), append(buildArgs, "-o", binary, pkg)...)
		cmd.Dir = dir
		cmd.Stderr = os.Stderr
		cmd.Env = []string{
			"GOOS=" + osName, "GOARCH=" + arch, "CGO_ENABLED=0",
			"GOENV=off", "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local",
			"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "GOCACHE=" + os.Getenv("GOCACHE"),
		}
		if err := cmd.Run(); err != nil {
			return a, fmt.Errorf("build %s: %w", binary, err)
		}
	}
	file, err := os.OpenFile(filepath.Join(out, a.File), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return a, err
	}
	hash := sha256.New()
	err = archive(io.MultiWriter(file, hash), dir, name)
	if closeErr := file.Close(); err != nil {
		return a, err
	} else if closeErr != nil {
		return a, closeErr
	}
	info, err := os.Stat(file.Name())
	if err != nil {
		return a, err
	}
	a.Bytes = info.Size()
	a.SHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	return a, nil
}

func archive(w io.Writer, dir, folder string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for i, name := range append(programs, "LICENSE", "QUICKSTART.md") {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		mode := int64(0755)
		if i >= len(programs) {
			mode = 0644
		}
		h := tar.Header{Name: folder + "/" + name, Size: int64(len(data)), Mode: mode, ModTime: time.Unix(0, 0)}
		if err = tw.WriteHeader(&h); err != nil {
			return err
		}
		if _, err = tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
