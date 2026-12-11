package gameserver

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"
)

// The hosted servers' firewall. Traffic from the hosted bridge may not
// reach the host itself (its web UI, SSH, agent) or any private, shared or
// link-local network (LXC and VM networks, the LAN, cloud metadata). Replies
// to connections made to the servers' published ports still flow, and the
// internet is reachable. Traffic between hosted servers is off at the bridge
// (enable_icc=false). The rules live in two chains of their own and are
// re-asserted on a timer, so a firewall reload cannot leave them out.
const (
	hostedInChain  = "NDL-HOSTED-IN"
	hostedFwdChain = "NDL-HOSTED-FWD"
)

// HostedBlocked are the destinations hosted servers can never reach.
var HostedBlocked = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", // private
	"100.64.0.0/10",  // shared address space (CGNAT, Tailscale)
	"169.254.0.0/16", // link-local, cloud metadata
	"127.0.0.0/8",    // loopback
	"224.0.0.0/4",    // multicast
	"0.0.0.0/8", "198.18.0.0/15",
}

// HostedFirewall applies the rules with iptables.
type HostedFirewall struct {
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (f HostedFirewall) ipt(ctx context.Context, args ...string) ([]byte, error) {
	if f.Run != nil {
		return f.Run(ctx, "iptables", args...)
	}
	return exec.CommandContext(ctx, "iptables", append([]string{"-w", "5"}, args...)...).CombinedOutput()
}

// HostedRules are the chains' rules, in order.
func HostedRules() (in, fwd [][]string) {
	in = [][]string{
		{"-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT"},
		{"-j", "DROP"},
	}
	fwd = [][]string{{"-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "RETURN"}}
	for _, cidr := range HostedBlocked {
		fwd = append(fwd, []string{"-d", cidr, "-j", "DROP"})
	}
	fwd = append(fwd, []string{"-j", "RETURN"})
	return in, fwd
}

// Ensure makes the chains hold exactly the rules and makes sure traffic
// from the hosted bridge goes through them first. Rules already in place
// are left alone, so re-asserting never opens a gap.
func (f HostedFirewall) Ensure(ctx context.Context) error {
	in, fwd := HostedRules()
	for _, c := range []struct {
		chain string
		rules [][]string
		from  string
	}{{hostedInChain, in, "INPUT"}, {hostedFwdChain, fwd, "DOCKER-USER"}} {
		if err := f.ensureChain(ctx, c.chain, c.rules); err != nil {
			return err
		}
		if c.from == "DOCKER-USER" {
			_, _ = f.ipt(ctx, "-N", "DOCKER-USER") // Docker normally makes it
		}
		if _, err := f.ipt(ctx, "-C", c.from, "-i", HostedBridge, "-j", c.chain); err != nil {
			if out, err := f.ipt(ctx, "-I", c.from, "1", "-i", HostedBridge, "-j", c.chain); err != nil {
				return fmt.Errorf("iptables -I %s: %v: %s", c.from, err, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

// ensureChain makes chain hold exactly rules. A chain that differs gets
// the right rules put in front first and the rest removed after, so it is
// never empty or missing a rule.
func (f HostedFirewall) ensureChain(ctx context.Context, chain string, rules [][]string) error {
	want := []string{"-N " + chain}
	for _, r := range rules {
		want = append(want, "-A "+chain+" "+strings.Join(r, " "))
	}
	if out, err := f.ipt(ctx, "-S", chain); err == nil && normRules(string(out)) == strings.Join(want, "\n") {
		return nil
	}
	if _, err := f.ipt(ctx, "-S", chain); err != nil {
		if out, err := f.ipt(ctx, "-N", chain); err != nil {
			return fmt.Errorf("iptables -N %s: %v: %s", chain, err, strings.TrimSpace(string(out)))
		}
		for _, r := range rules {
			if out, err := f.ipt(ctx, append([]string{"-A", chain}, r...)...); err != nil {
				return fmt.Errorf("iptables -A %s: %v: %s", chain, err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	// Differs: put the right rules in front, then drop what follows them.
	for i := len(rules) - 1; i >= 0; i-- {
		if out, err := f.ipt(ctx, append([]string{"-I", chain, "1"}, rules[i]...)...); err != nil {
			return fmt.Errorf("iptables -I %s: %v: %s", chain, err, strings.TrimSpace(string(out)))
		}
	}
	for {
		out, err := f.ipt(ctx, "-S", chain)
		if err != nil {
			return err
		}
		lines := strings.Split(normRules(string(out)), "\n")
		if len(lines) <= len(rules)+1 {
			return nil
		}
		if out, err := f.ipt(ctx, "-D", chain, fmt.Sprint(len(rules)+1)); err != nil {
			return fmt.Errorf("iptables -D %s: %v: %s", chain, err, strings.TrimSpace(string(out)))
		}
	}
}

func normRules(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// RunHostedFirewall keeps the hosted servers' firewall in place while the
// hosted network exists, re-asserting it every interval.
func (h *LocalHost) RunHostedFirewall(ctx context.Context, interval time.Duration) {
	for {
		if _, err := h.RT.run(ctx, h.RT.dockerBin(), "network", "inspect", HostedNetwork); err == nil {
			if err := h.Firewall.Ensure(ctx); err != nil {
				log.Printf("hosted servers' firewall: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
