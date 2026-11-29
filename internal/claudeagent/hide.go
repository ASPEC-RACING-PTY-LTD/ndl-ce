package claudeagent

import (
	"regexp"
	"strings"
)

// Secret files a connection's container folders hide. The filter
// filesystem (hidefs) applies HiddenName to every name it is asked to look
// up, list, create, link or rename to, so a hidden file is never reachable
// through it, including ones that appear later.

// envTemplates are .env files kept visible: they describe the settings
// without holding values.
var envTemplates = map[string]bool{".env.example": true, ".env.sample": true, ".env.template": true}

// credentialNames are credential stores hidden wherever they are: SSH keys,
// Git's stored passwords and Docker's registry logins.
var credentialNames = map[string]bool{".ssh": true, ".git-credentials": true, ".docker": true}

// HiddenName reports whether a file or folder name is hidden: every name
// starting with .env (.env, .env.local, .env.bak.123, .envrc) except the
// templates, and the credential stores.
func HiddenName(name string) bool {
	n := strings.ToLower(name)
	return (strings.HasPrefix(n, ".env") && !envTemplates[n]) || credentialNames[n]
}

// HiddenRule describes HiddenName for CLAUDE.md and the UI.
const HiddenRule = "files and folders whose name starts with .env (except .env.example, .env.sample and .env.template), and .ssh, .git-credentials and .docker"

var (
	// A .env name as a word of a command: after a start, space, slash,
	// quote, = or glob, so process.env and $env are not caught.
	cmdEnvFileRe = regexp.MustCompile(`(?i)(^|[\s/'"=*<>|;&(])(\.env[A-Za-z0-9._-]*)`)
	cmdSecretRes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(^|[\s/'"=*<>|;&(~])\.(ssh|git-credentials|docker)([\s/'"*<>|;&)]|$)`),
		regexp.MustCompile(`(?i)\bgit\s+credential\b|\bcredential\.helper\b`),
		regexp.MustCompile(`(?i)environ\b`),
		regexp.MustCompile(`(?i)\bprintenv\b`),
		regexp.MustCompile(`(?i)(^|[\s;&|(])env\s*($|[;&|)])`),
		regexp.MustCompile(`(?i)\bdocker(\s+(container|compose|-\S+|--\S+(\s+\S+)?))*\s+inspect\b`),
		regexp.MustCompile(`(?i)\b(docker\s+compose|docker-compose)\b.*\sconfig\b`),
	}
)

// SecretCommand reports why a shell command looks like it reads a secret,
// or "" when it does not. It is a best-effort check on the command's text:
// a shell can always reach a file some other way, which is why folders are
// filtered by hidefs and not by this.
func SecretCommand(cmd string) string {
	for _, m := range cmdEnvFileRe.FindAllStringSubmatch(cmd, -1) {
		if HiddenName(strings.TrimRight(m[2], ".")) {
			return "it names a .env file (" + m[2] + ")"
		}
	}
	for _, re := range cmdSecretRes {
		if re.MatchString(cmd) {
			return "it reads stored credentials or a process or container environment"
		}
	}
	return ""
}
