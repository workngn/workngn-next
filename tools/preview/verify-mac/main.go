// Command verify-mac checks one saved preview or compares two using local Git history.
// Never run a program from the preview or use its checksums as a file list.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json/v2"
	"fmt"
	"go/version"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	app      = "Workngn Next.app"
	contents = app + "/Contents/"
	module   = "github.com/workngn/workngn-next"
	maxSize  = 128 << 20 // Both compressed and expanded.
)

// The order and permissions are part of the format produced by mac.sh.
// SHA256SUMS follows these files and covers exactly these names.
var payload = []struct {
	name      string
	mode      os.FileMode
	goPackage string
}{
	{"workngn-next", 0700, module},
	{"workngn-handoff", 0700, module + "/cmd/workngn-handoff"},
	{"workngn-publish", 0700, module + "/cmd/workngn-publish"},
	{"LICENSE", 0600, ""},
	{"QUICKSTART.md", 0600, ""},
	{contents + "Info.plist", 0600, ""},
	{contents + "MacOS/Workngn", 0700, ""},
	{contents + "Helpers/workngn", 0700, module},
	{contents + "Helpers/workngn-publish", 0700, module + "/cmd/workngn-publish"},
	{contents + "Helpers/workngn-team-bridge", 0700, module + "/cmd/workngn-team-bridge"},
	{contents + "Resources/Team.html", 0600, ""},
	{contents + "Resources/Workngn.icns", 0600, ""},
	{contents + "Resources/LICENSE", 0600, ""},
	{contents + "_CodeSignature/CodeResources", 0600, ""},
	{"manifest.json", 0600, ""},
}

type preview struct {
	commit, dir, pin string
}

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 7 && args[0] == "evidence":
		err = evidence(os.Stdout, preview{args[1], args[2], args[3]}, preview{args[4], args[5], args[6]})
	case len(args) == 7 && args[0] == "upgrade":
		err = upgrade(preview{args[1], args[2], args[3]}, preview{args[4], args[5], args[6]})
	case (len(args) == 2 || len(args) == 3 && args[2] != "") && args[0] != "upgrade" && args[0] != "evidence":
		p := preview{commit: args[0], dir: args[1]}
		if len(args) == 3 {
			p.pin = args[2]
		}
		var result verification
		result, err = verify(p, false)
		if err == nil {
			fmt.Println("Verified local Mac preview", p.commit)
			fmt.Println("ZIP SHA-256", result.digest)
			if p.pin == "" {
				fmt.Println("No independent ZIP digest supplied. Record this digest separately for later checks.")
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "Usage: verify-mac FULL_COMMIT PREVIEW_DIRECTORY [ZIP_SHA256]")
		fmt.Fprintln(os.Stderr, "       verify-mac {upgrade|evidence} OLD_COMMIT OLD_DIRECTORY OLD_SHA256 NEW_COMMIT NEW_DIRECTORY NEW_SHA256")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify-mac:", err)
		os.Exit(1)
	}
}

func verify(p preview, forUpgrade bool) (verification, error) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return verification{}, fmt.Errorf("requires native macOS on Apple silicon")
	}
	dest, err := os.MkdirTemp("", "workngn-verify-")
	if err != nil {
		return verification{}, err
	}
	defer os.RemoveAll(dest)
	result, err := unpack(p.commit, p.dir, p.pin, dest)
	if err != nil {
		return verification{}, err
	}
	if err := checkBinaries(dest, result.goVersion); err != nil {
		return verification{}, err
	}
	if forUpgrade {
		data, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", filepath.Join(dest, contents, "Info.plist")).Output()
		if err != nil {
			return verification{}, fmt.Errorf("read signed Info.plist: %w", err)
		}
		result.bundle, err = parseBundle(data)
		if err != nil {
			return verification{}, err
		}
	}
	return result, nil
}

func parseManifest(data []byte, commit string) (string, error) {
	var m struct {
		Commit    string `json:"applicationCommit"`
		Target    string `json:"target"`
		Go        string `json:"goVersion"`
		Swift     string `json:"swiftVersion"`
		SDK       string `json:"macOSSDK"`
		Signing   string `json:"signing"`
		Notarized *bool  `json:"notarized"`
	}
	// JSON v2 also rejects duplicate names and case variants.
	if err := json.Unmarshal(data, &m, json.RejectUnknownMembers(true)); err != nil {
		return "", fmt.Errorf("manifest.json: %w", err)
	}
	if m.Commit != commit || m.Target != "darwin/arm64" {
		return "", fmt.Errorf("manifest.json: expected commit %s and target darwin/arm64", commit)
	}
	if m.Signing != "local ad hoc" || m.Notarized == nil || *m.Notarized {
		return "", fmt.Errorf("manifest.json: expected local ad hoc signing and notarized=false")
	}
	swift := regexp.MustCompile(`^Apple Swift version [0-9]+(\.[0-9]+)+( [^\r\n]+)?\nTarget: arm64-apple-macosx[0-9]+(\.[0-9]+)*$`)
	sdk := regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,2}$`)
	if !version.IsValid(m.Go) || !swift.MatchString(m.Swift) || !sdk.MatchString(m.SDK) {
		return "", fmt.Errorf("manifest.json: invalid Go, Swift or macOS SDK version")
	}
	return m.Go, nil
}

type verification struct {
	digest, goVersion string
	bundle            bundleInfo
	hashes            map[string][sha256.Size]byte
}

func unpack(commit, dir, pin, dest string) (verification, error) {
	var result verification
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit) {
		return result, fmt.Errorf("expected a full lowercase Git commit ID")
	}
	folder := "workngn-next-" + commit[:12] + "-darwin-arm64-mac"
	archive := folder + ".zip"
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return result, err
	}
	if !info.IsDir() {
		return result, fmt.Errorf("expected a preview directory, links are unsupported")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return result, err
	}
	limits := map[string]int64{archive: maxSize, "manifest.json": 16 << 10, "SHA256SUMS": 16 << 10}
	if len(entries) != len(limits) {
		return result, fmt.Errorf("expected only %s, manifest.json and SHA256SUMS", archive)
	}
	files := make(map[string][]byte)
	for _, entry := range entries {
		name := entry.Name()
		info, err := entry.Info()
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limits[name] {
			return result, fmt.Errorf("unexpected file, type or size for %q", name)
		}
		files[name], err = os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return result, err
		}
	}
	data, manifest := files[archive], files["manifest.json"]
	result.digest = fmt.Sprintf("%x", sha256.Sum256(data))
	if pin != "" && result.digest != pin {
		return result, fmt.Errorf("ZIP SHA-256 differs from the expected digest")
	}
	sums := fmt.Sprintf("%s  %s\n%x  manifest.json\n", result.digest, archive, sha256.Sum256(manifest))
	if string(files["SHA256SUMS"]) != sums {
		return result, fmt.Errorf("outer SHA256SUMS does not match the ZIP and manifest.json")
	}
	result.goVersion, err = parseManifest(manifest, commit)
	if err != nil {
		return result, err
	}
	result.hashes = make(map[string][sha256.Size]byte)
	err = extract(data, manifest, folder, dest, result.hashes)
	return result, err
}

func extract(data, manifest []byte, folder, dest string, hashes map[string][sha256.Size]byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if len(z.File) != len(payload)+1 {
		return fmt.Errorf("unexpected ZIP file count")
	}
	budget := uint64(maxSize)
	var sums strings.Builder
	for i, f := range z.File {
		name, mode := "SHA256SUMS", os.FileMode(0600)
		if i < len(payload) {
			name, mode = payload[i].name, payload[i].mode
		}
		if f.Name != folder+"/"+name || f.Mode() != mode {
			return fmt.Errorf("expected ZIP entry %q with mode %o", name, mode)
		}
		if f.UncompressedSize64 == 0 || f.UncompressedSize64 > budget {
			return fmt.Errorf("invalid ZIP size for %s", name)
		}
		budget -= f.UncompressedSize64
		r, err := f.Open()
		if err != nil {
			return err
		}
		body, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if name == "SHA256SUMS" {
			if string(body) != sums.String() {
				return fmt.Errorf("inner SHA256SUMS does not match the payload")
			}
			continue
		}
		if name == "manifest.json" && !bytes.Equal(manifest, body) {
			return fmt.Errorf("inner and outer manifest.json differ")
		}
		hashes[name] = sha256.Sum256(body)
		fmt.Fprintf(&sums, "%x  %s\n", hashes[name], name)
		// Only write fixed names from the inventory into our private directory.
		path := filepath.Join(dest, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, body, mode); err != nil {
			return err
		}
	}
	return nil
}

func checkBinaries(dest, goVersion string) error {
	for _, file := range payload {
		if file.mode&0100 == 0 {
			continue
		}
		path := filepath.Join(dest, file.name)
		arch, err := exec.Command("/usr/bin/lipo", "-archs", path).Output()
		if err != nil || strings.TrimSpace(string(arch)) != "arm64" {
			return fmt.Errorf("expected an arm64 executable for %s", file.name)
		}
		if file.goPackage != "" {
			info, err := buildinfo.ReadFile(path)
			if err != nil || info.Path != file.goPackage || info.GoVersion != goVersion {
				return fmt.Errorf("expected %s built with %s in %s", file.goPackage, goVersion, file.name)
			}
		}
		args := []string{"--verify", "--strict"}
		if file.name == contents+"MacOS/Workngn" {
			path = filepath.Join(dest, app)
			args = append(args, "--deep")
		}
		if out, err := exec.Command("/usr/bin/codesign", append(args, path)...).CombinedOutput(); err != nil {
			return fmt.Errorf("verify %s: %w: %s", file.name, err, out)
		}
		out, err := exec.Command("/usr/bin/codesign", "-dv", path).CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("\nSignature=adhoc\n")) {
			return fmt.Errorf("expected ad hoc signing for %s", file.name)
		}
	}
	return nil
}
