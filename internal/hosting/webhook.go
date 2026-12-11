package hosting

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Webhook events.
const (
	EventServerProvisioning  = "server.provisioning"
	EventServerProvisioned   = "server.provisioned"
	EventServerProvisionFail = "server.provision_failed"
	EventServerStarted       = "server.started"
	EventServerStopped       = "server.stopped"
	EventServerRestarted     = "server.restarted"
	EventServerSuspended     = "server.suspended"
	EventServerResumed       = "server.resumed"
	EventServerResized       = "server.resized"
	EventServerResizeFailed  = "server.resize_failed"
	EventServerReinstalled   = "server.reinstalled"
	EventServerConfigChanged = "server.config_changed"
	EventServerBackupDone    = "server.backup_completed"
	EventServerBackupFailed  = "server.backup_failed"
	EventServerRestored      = "server.restored"
	EventServerDestroyed     = "server.destroyed"
	EventServerFailed        = "server.failed"
	EventServerMissing       = "server.missing"
	EventResizeAwaiting      = "resize.awaiting_approval"
	EventResizeRejected      = "resize.rejected"
	EventTaskSucceeded       = "task.succeeded"
	EventTaskFailed          = "task.failed"
	EventCapacityLow         = "pool.capacity_low"
	EventCredentialRevoked   = "credential.revoked"
	EventTest                = "webhook.test"
)

// AllEvents is every event a webhook can subscribe to.
var AllEvents = []string{
	EventServerProvisioning, EventServerProvisioned, EventServerProvisionFail, EventServerStarted, EventServerStopped,
	EventServerRestarted, EventServerSuspended, EventServerResumed, EventServerResized, EventServerResizeFailed,
	EventServerReinstalled, EventServerConfigChanged, EventServerBackupDone, EventServerBackupFailed, EventServerRestored,
	EventServerDestroyed, EventServerFailed, EventServerMissing, EventResizeAwaiting, EventResizeRejected,
	EventTaskSucceeded, EventTaskFailed, EventCapacityLow, EventCredentialRevoked,
}

// NormalizeEvents validates a subscription list; empty means every event.
func NormalizeEvents(in []string) ([]string, error) {
	out := []string{}
	for _, e := range in {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !slices.Contains(AllEvents, e) {
			return nil, fmt.Errorf("event %q does not exist", e)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Subscribed reports whether a webhook with this list gets event.
func Subscribed(list []string, event string) bool {
	return event == EventTest || len(list) == 0 || slices.Contains(list, event)
}

// Signature headers. The signature covers "<timestamp>.<body>", so a
// receiver can reject old timestamps and a replayed body cannot be re-dated.
const (
	HeaderSignature = "X-NDL-Signature"
	HeaderEvent     = "X-NDL-Event"
	HeaderEventID   = "X-NDL-Event-Id"
	HeaderDelivery  = "X-NDL-Delivery"
	HeaderTimestamp = "X-NDL-Timestamp"
	// ReplayWindow is how old a delivery may be before receivers should
	// refuse it.
	ReplayWindow = 5 * time.Minute
)

// Sign returns the signature header value for body at t.
func Sign(secret string, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks a signature header the way a receiver should: the MAC must
// match and the timestamp must be within ReplayWindow of now.
func Verify(secret, header string, body []byte, now time.Time) error {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return errors.New("signature header is malformed")
	}
	at := time.Unix(sec, 0)
	if now.Sub(at) > ReplayWindow || at.Sub(now) > ReplayWindow {
		return errors.New("signature timestamp is outside the replay window")
	}
	want := Sign(secret, at, body)
	if !hmac.Equal([]byte(want), []byte("t="+ts+",v1="+sig)) {
		return errors.New("signature does not match")
	}
	return nil
}

// RetryDelay is the wait before attempt n+1 (n starts at 1): 30s, 2m, 8m,
// 32m, then every 2h, up to MaxAttempts.
func RetryDelay(n int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < n && d < 2*time.Hour; i++ {
		d *= 4
	}
	return min(d, 2*time.Hour)
}

// MaxAttempts bounds retries of one delivery (about a day).
const MaxAttempts = 15

var blockedNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
		"224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
		"::/128", "::1/128", "64:ff9b::/96", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
	} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// PrivateIP reports whether ip is loopback, private, link-local, reserved
// or otherwise not a public internet address.
func PrivateIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidateWebhookURL refuses URLs that are not http(s), carry credentials,
// or (unless allowPrivate) point at a private address. The address is
// checked again on every connection (SafeClient), so DNS that changes
// after this check cannot reach an internal service.
func ValidateWebhookURL(raw string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, errors.New("the webhook URL is not valid")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && allowPrivate) {
		return nil, errors.New("the webhook URL must use https")
	}
	if u.User != nil {
		return nil, errors.New("the webhook URL cannot contain a user name or password")
	}
	if u.Fragment != "" {
		return nil, errors.New("the webhook URL cannot contain a fragment")
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		if !allowPrivate {
			return nil, errors.New("the webhook URL points at this machine")
		}
	}
	if ip := net.ParseIP(host); ip != nil && PrivateIP(ip) && !allowPrivate {
		return nil, errors.New("the webhook URL points at a private or reserved address")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("the webhook URL port is not valid")
		}
	}
	return u, nil
}

// SafeClient is an HTTP client for webhooks: it never follows redirects,
// ignores proxy settings, times out, and (unless allowPrivate) refuses to
// connect to private addresses whatever DNS returns.
func SafeClient(allowPrivate bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || PrivateIP(ip) {
				return fmt.Errorf("refusing to connect to private address %s", host)
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
