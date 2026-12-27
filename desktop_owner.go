package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

var errLoginRequired = errors.New("desktop sign-in required")
var errNativeUnavailable = errors.New("desktop Codex setup unavailable")

// Only the native parent initiates owner mode. It supplies a freshly generated
// 256-bit key through an inherited pipe and keeps that pipe open for the
// lifetime of this process. No key travels through a URL, command line, file,
// cookie or server response.
func desktopOwner(ctx context.Context, stop context.CancelFunc, pipe *os.File) ([32]byte, error) {
	info, err := pipe.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return [32]byte{}, errNativeUnavailable
	}
	digest := make(chan [32]byte, 1)
	go func() {
		var line [65]byte
		defer clear(line[:])
		for i := range line {
			if _, err := io.ReadFull(pipe, line[i:i+1]); err != nil {
				stop()
				return
			}
			ch := line[i]
			if i == 64 {
				if ch != '\n' {
					stop()
					return
				}
			} else if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
				stop()
				return
			}
		}
		digest <- sha256.Sum256(line[:64])
		clear(line[:])
		// The handoff is one-shot. Further input or EOF disconnects the owner.
		_, _ = pipe.Read(line[:1])
		stop()
	}()
	select {
	case key := <-digest:
		return key, nil
	case <-ctx.Done():
		return [32]byte{}, errNativeUnavailable
	case <-time.After(8 * time.Second):
		return [32]byte{}, errNativeUnavailable
	}
}

// Keep the external sign-in URL out of process arguments and helper output.
// The provider already restricts it to the HTTPS ChatGPT authorization endpoint.
func desktopBrowser(ctx context.Context, url string) error {
	if runtime.GOOS != "darwin" {
		return errNativeUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	const openURL = `ObjC.import("AppKit");
 const data = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
 const text = $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding);
 if (!$.NSWorkspace.sharedWorkspace.openURL($.NSURL.URLWithString(text))) throw Error("Cannot open browser");`
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", openURL)
	cmd.Stdin = strings.NewReader(url)
	return cmd.Run()
}

func (a *app) connectDesktop(ctx context.Context, key [32]byte, signIn bool, browser func(context.Context, string) error) error {
	if key == [32]byte{} || ctx.Err() != nil || !a.codex.unchanged() {
		return errNativeUnavailable
	}
	var status providers.Status
	var err error
	if signIn {
		status, err = a.codex.cli.Login(ctx, func(url string) error { return browser(ctx, url) })
	} else {
		status, err = a.codex.cli.Check(ctx)
	}
	if err != nil || ctx.Err() != nil || !a.codex.unchanged() {
		return errNativeUnavailable
	}
	if !status.Ready {
		return errLoginRequired
	}
	a.codex.status = readiness{Enabled: true, Unlocked: true, Ready: true}
	a.codex.owner = key
	return nil
}
