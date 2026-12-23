package health

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/redact"
)

// Heartbeat calls an uptime service's address every minute, so the owner
// hears when the server itself is down. address is read each time.
func Heartbeat(ctx context.Context, address func() string) {
	client := netguard.Client(10 * time.Second)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if a := address(); a != "" {
			if err := Ping(ctx, client, a); err != nil && ctx.Err() == nil {
				slog.Warn("heartbeat address didn't answer", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Ping fetches address once. Its errors never hold the address, which
// usually carries a key.
func Ping(ctx context.Context, client *http.Client, address string) error {
	u, err := netguard.CheckURL(address)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return redact.URL(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return redact.URL(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("answered %s", resp.Status)
	}
	return nil
}

const marker = "running"

// MarkRunning leaves a file that MarkStopped removes. unclean says the last
// run left one behind: it was killed, crashed or lost power.
func MarkRunning(dataDir string) (unclean bool, err error) {
	path := filepath.Join(dataDir, marker)
	_, statErr := os.Stat(path)
	return statErr == nil, os.WriteFile(path, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600)
}

// MarkStopped records that the server stopped on purpose.
func MarkStopped(dataDir string) { _ = os.Remove(filepath.Join(dataDir, marker)) }
