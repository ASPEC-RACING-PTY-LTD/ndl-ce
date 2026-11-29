package claudeagent

import (
	"strings"
	"testing"
)

func TestHiddenName(t *testing.T) {
	for _, n := range []string{".env", ".env.local", ".ENV", ".env.bak.123", ".envrc", ".env.production.local.bak", ".ssh", ".git-credentials", ".docker"} {
		if !HiddenName(n) {
			t.Errorf("%s must be hidden", n)
		}
	}
	for _, n := range []string{".env.example", ".env.sample", ".env.template", "env", "main.env.js", ".gitignore"} {
		if HiddenName(n) {
			t.Errorf("%s must be visible", n)
		}
	}
}

func TestSecretCommand(t *testing.T) {
	for _, c := range []string{"cat .env", "cat zigzag-backend/.env.local", "grep KEY /root/x/.env", "cat /proc/1/environ", "printenv", "docker inspect api", "docker container inspect api", "docker compose config", "docker exec api env", "env", "cat ~/.ssh/id_rsa", "cat /root/.git-credentials", "cat .docker/config.json", "git credential fill", "git config credential.helper"} {
		if SecretCommand(c) == "" {
			t.Errorf("%q must be refused", c)
		}
	}
	for _, c := range []string{"ls -la", "grep -r process.env src", "cat .env.example", "docker ps", "npm run build", "git status", "environment=1 make", "docker compose up -d", "ssh-keygen -l -f key.pub", "git push"} {
		if why := SecretCommand(c); why != "" {
			t.Errorf("%q refused: %s", c, why)
		}
	}
}

func TestConnPaths(t *testing.T) {
	cts, err := NormalizeContainerGrants([]ContainerGrant{{ID: "ct1", Name: "ZZL", Folders: []string{"/root/", "srv/app"}, Shell: true}})
	if err != nil {
		t.Fatal(err)
	}
	g := cts[0]
	if g.Slug != "zzl" || StagePath("zzl", g, "root", "zigzag-r2") != "/var/lib/ndl-claude/src/zzl/zzl/root/zigzag-r2" || ViewPath("zzl", g, "root") != "/conn/zzl/zzl/root" {
		t.Fatalf("%+v", g)
	}
	if p, ok := ContainerPath("zzl", g, "/conn/zzl/zzl/root/zigzag-backend"); !ok || p != "/root/zigzag-backend" {
		t.Fatalf("%s %v", p, ok)
	}
	if _, ok := ContainerPath("zzl", g, "/conn/zzl"); ok {
		t.Fatal("outside a folder must not map")
	}
	if _, err := NormalizeContainerGrants([]ContainerGrant{{ID: "a", Folders: []string{"/", "root"}}}); err == nil {
		t.Fatal("whole filesystem plus a folder must be refused")
	}
	if _, err := NormalizeContainerGrants([]ContainerGrant{{ID: "a", Folders: []string{"../etc"}}}); err == nil {
		t.Fatal(".. must be refused")
	}
	whole, _ := NormalizeContainerGrants([]ContainerGrant{{ID: "a", Name: "X", Folders: []string{"/"}}})
	if p, ok := ContainerPath("c", whole[0], "/conn/c/x/etc"); !ok || p != "/etc" {
		t.Fatalf("whole fs %s", p)
	}
	if md := ConnClaudeMD(Connection{ID: "zzl", Name: "ZZL", Containers: cts}); !strings.Contains(md, "ndl exec zzl") || !strings.Contains(md, ".env") {
		t.Fatal(md)
	}
}
