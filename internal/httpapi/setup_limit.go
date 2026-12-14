package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Failed setup claims are limited. The setup token is long and random, so
// guessing it is hopeless, but an unclaimed host left on the internet
// should not take guesses at line rate either.
const (
	claimWindow       = 15 * time.Minute
	claimFailsPerIP   = 10
	claimFailsOverall = 50
)

// claimLimiter counts failed setup claims per client and overall.
type claimLimiter struct {
	mu   sync.Mutex
	byIP map[string][]time.Time
	all  []time.Time
}

func recent(ts []time.Time, now time.Time) []time.Time {
	keep := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < claimWindow {
			keep = append(keep, t)
		}
	}
	return keep
}

// blocked reports whether ip has failed too often, or everyone together
// has, and for how long.
func (l *claimLimiter) blocked(ip string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = recent(l.all, now)
	if l.byIP != nil {
		if mine := recent(l.byIP[ip], now); len(mine) == 0 {
			delete(l.byIP, ip)
		} else {
			l.byIP[ip] = mine
			if len(mine) >= claimFailsPerIP {
				return true, claimWindow - now.Sub(mine[0])
			}
		}
	}
	if len(l.all) >= claimFailsOverall {
		return true, claimWindow - now.Sub(l.all[0])
	}
	return false, 0
}

func (l *claimLimiter) fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byIP == nil {
		l.byIP = map[string][]time.Time{}
	}
	// Bound memory: a flood from many addresses still counts overall.
	if _, ok := l.byIP[ip]; ok || len(l.byIP) < 10000 {
		l.byIP[ip] = append(l.byIP[ip], now)
	}
	l.all = append(l.all, now)
}

// localDirect is a request from this host itself, not relayed by a proxy
// (nodalctl setup). It is never limited, so the owner can always claim.
func localDirect(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "Forwarded", "True-Client-IP"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}
