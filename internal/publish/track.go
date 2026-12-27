package publish

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"syscall"
)

// Tracking binds the native disclosure to a local snapshot. It confers no
// authority to write a receipt or to publish a draft.
type Tracking struct {
	Receipt  Receipt `json:"receipt"`
	Snapshot string  `json:"snapshot"`
}

func (o Owner) StatusWhileOpen(ctx context.Context) (Tracking, error) {
	return o.track(ctx, "")
}

func (o Owner) RefreshWhileOpen(ctx context.Context, expected string) (Receipt, error) {
	if !sha256Hex(expected) {
		return Receipt{}, errReceipt
	}
	result, err := o.track(ctx, expected)
	return result.Receipt, err
}

// Neither the offline lookup nor its explicit remote check takes a writer
// lock. Hold the original files open and reject concurrent replacements.
func (o Owner) track(ctx context.Context, expected string) (Tracking, error) {
	var empty Tracking
	v, err := o.ticketSnapshot()
	if err != nil {
		return empty, err
	}
	defer v.close()
	// Resolve the accepted commit privately for a locked edit. The browser
	// supplies only the ticket ID. A remote read always requires the SHA.
	var original os.FileInfo
	var digest [32]byte
	if expected == "" && v.Commit == "" {
		raw, info, f, err := readPinned(v.root, "state.json", 64<<20)
		if err != nil {
			return empty, errStore
		}
		v.stateFile, original, digest = f, info, sha256.Sum256(raw)
		var history struct {
			Tickets []struct{ ID, Commit, Status string }
		}
		if json.Unmarshal(raw, &history) != nil {
			return empty, errStore
		}
		for _, t := range history.Tickets {
			if t.ID == v.TicketID && t.Status == "accepted" {
				v.Commit = t.Commit
			}
		}
	}
	if !sha.MatchString(v.Commit) {
		return empty, errStore
	}
	if err := v.verify(ctx, false); err != nil || v.accepted.codexFiles != nil ||
		original != nil && (!os.SameFile(original, v.state) || v.digest != digest) {
		return empty, errStore
	}
	raw, info, file, err := readPinned(v.root, receiptFile(v.Commit), 16<<10)
	if err != nil {
		return empty, errReceipt
	}
	defer file.Close()
	var r Receipt
	if json.Unmarshal(raw, &r) != nil || !r.valid(v.TicketID, v.Commit) {
		return empty, errReceipt
	}
	stamp, err := v.trackingStamp(raw, info)
	if err != nil || ctx.Err() != nil {
		return empty, errStore
	}
	if expected == "" {
		return Tracking{r, stamp}, nil
	}
	if expected != stamp || r.Repository != o.Repository || r.Base != o.Base {
		return empty, errReceipt
	}
	if err := v.Publisher.validate(v.accepted); err != nil {
		return empty, err
	}
	latest, err := v.Publisher.readStatus(ctx, r)
	if err != nil {
		return empty, err
	}
	if v.verify(ctx, false) != nil {
		return empty, errStore
	}
	after, err := v.trackingStamp(raw, info)
	if err != nil || stamp != after || ctx.Err() != nil {
		return empty, errStore
	}
	return Tracking{latest, stamp}, nil
}

func (v *snapshot) trackingStamp(receipt []byte, pinned os.FileInfo) (string, error) {
	dir, err := v.dir.Stat()
	if err != nil || !private(dir) || !same(v.Data, dir) || !same(v.Checkout, v.repo) || !same(v.Checkout+"/.git", v.git) {
		return "", errStore
	}
	raw, state, err := readPrivate(v.root, "state.json", 64<<20)
	if err != nil || !os.SameFile(state, v.state) || sha256.Sum256(raw) != v.digest {
		return "", errStore
	}
	current, info, err := readPrivate(v.root, receiptFile(v.Commit), 16<<10)
	if err != nil || !os.SameFile(info, pinned) || sha256.Sum256(current) != sha256.Sum256(receipt) {
		return "", errReceipt
	}
	h := sha256.New()
	fmt.Fprintf(h, "workngn-tracking-v1 %x %x", v.digest, sha256.Sum256(receipt))
	for _, f := range []os.FileInfo{dir, v.repo, v.git, state, info} {
		st := f.Sys().(*syscall.Stat_t)
		fmt.Fprintf(h, " %d:%d", st.Dev, st.Ino)
		if !f.IsDir() {
			fmt.Fprintf(h, ":%d", f.ModTime().UnixNano())
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
