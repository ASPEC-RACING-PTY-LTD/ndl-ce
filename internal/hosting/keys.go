package hosting

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"strings"
)

// KeyPrefix starts every integration key, so a leaked one is easy to spot
// and secret scanners can match it.
const KeyPrefix = "ndlh_"

var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(keyEncoding.EncodeToString(b)), nil
}

// NewKey makes a key: ndlh_<id>_<secret>. Only id and the secret's hash
// are stored; the full key is shown once.
func NewKey() (full, prefix, hash string, err error) {
	prefix, err = randomToken(8)
	if err != nil {
		return "", "", "", err
	}
	secret, err := randomToken(32)
	if err != nil {
		return "", "", "", err
	}
	return KeyPrefix + prefix + "_" + secret, prefix, HashSecret(secret), nil
}

// HashSecret is the stored form of a key's secret half. The secret is 256
// random bits, so a plain SHA-256 cannot be brute forced.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// SplitKey returns a key's prefix and secret halves.
func SplitKey(full string) (prefix, secret string, ok bool) {
	full = strings.TrimSpace(full)
	if !strings.HasPrefix(full, KeyPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(full, KeyPrefix)
	i := strings.IndexByte(rest, '_')
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

// SecretMatches compares a presented secret with a stored hash in
// constant time.
func SecretMatches(secret, storedHash string) bool {
	got := HashSecret(secret)
	return subtle.ConstantTimeCompare([]byte(got), []byte(storedHash)) == 1
}

// MaskKey is the only form of a key ever shown after creation.
func MaskKey(prefix string) string { return KeyPrefix + prefix + "_••••" }

// Scopes an integration or key can hold.
const (
	ScopeServersRead    = "servers.read"
	ScopeServersCreate  = "servers.create"
	ScopeServersPower   = "servers.power"
	ScopeServersSuspend = "servers.suspend"
	ScopeServersResize  = "servers.resize"
	ScopeServersConfig  = "servers.config"
	ScopeServersInstall = "servers.reinstall"
	ScopeServersConsole = "servers.console"
	ScopeServersFiles   = "servers.files"
	ScopeServersBackup  = "servers.backups"
	ScopeServersDestroy = "servers.destroy"
	ScopeCatalogRead    = "catalog.read"
)

// AllScopes is every scope, in display order.
var AllScopes = []string{
	ScopeCatalogRead, ScopeServersRead, ScopeServersCreate, ScopeServersPower, ScopeServersSuspend, ScopeServersResize,
	ScopeServersConfig, ScopeServersInstall, ScopeServersConsole, ScopeServersFiles, ScopeServersBackup, ScopeServersDestroy,
}

// ScopeLabels describe scopes for people.
var ScopeLabels = map[string]string{
	ScopeCatalogRead:    "Read pools, templates and capacity",
	ScopeServersRead:    "Read its servers, status, usage, logs and tasks",
	ScopeServersCreate:  "Create servers",
	ScopeServersPower:   "Start, stop and restart servers",
	ScopeServersSuspend: "Suspend and resume servers",
	ScopeServersResize:  "Resize servers",
	ScopeServersConfig:  "Change allowed configuration values",
	ScopeServersInstall: "Reinstall servers",
	ScopeServersConsole: "Send allowed console commands",
	ScopeServersFiles:   "Read and write files inside the server folder",
	ScopeServersBackup:  "Create, restore and delete backups",
	ScopeServersDestroy: "Destroy servers",
}

// NormalizeScopes keeps known scopes, in catalog order, without repeats.
func NormalizeScopes(in []string) ([]string, error) {
	out := []string{}
	for _, s := range AllScopes {
		if slices.Contains(in, s) {
			out = append(out, s)
		}
	}
	for _, s := range in {
		if !slices.Contains(AllScopes, s) {
			return nil, fmt.Errorf("scope %q does not exist", s)
		}
	}
	return out, nil
}

// EffectiveScopes is what a key can really do: its scopes, limited by the
// integration's permissions. A key with no scopes inherits them all.
func EffectiveScopes(integration, key []string) []string {
	if len(key) == 0 {
		return slices.Clone(integration)
	}
	var out []string
	for _, s := range key {
		if slices.Contains(integration, s) {
			out = append(out, s)
		}
	}
	return out
}

// NormalizeIPs validates an allow list of addresses and CIDRs.
func NormalizeIPs(in []string) ([]string, error) {
	out := []string{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if strings.Contains(v, "/") {
			_, n, err := net.ParseCIDR(v)
			if err != nil {
				return nil, fmt.Errorf("%q is not a valid CIDR", v)
			}
			v = n.String()
		} else if ip := net.ParseIP(v); ip == nil {
			return nil, fmt.Errorf("%q is not a valid IP address", v)
		} else {
			v = ip.String()
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// IPAllowed reports whether ip is on the allow list; an empty list allows
// every address.
func IPAllowed(list []string, ip string) bool {
	if len(list) == 0 {
		return true
	}
	addr := net.ParseIP(strings.TrimSpace(ip))
	if addr == nil {
		return false
	}
	for _, entry := range list {
		if strings.Contains(entry, "/") {
			if _, n, err := net.ParseCIDR(entry); err == nil && n.Contains(addr) {
				return true
			}
		} else if e := net.ParseIP(entry); e != nil && e.Equal(addr) {
			return true
		}
	}
	return false
}
