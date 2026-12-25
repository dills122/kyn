package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const semanticsSpec = "../../docs/design/v3/02-semantics.md"

func TestDedentExample(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "leading blank line and indented content, as written in command Example fields",
			in:   "\n  # comment\n  kyn check -c kyn.config.yaml\n",
			want: "  # comment\n  kyn check -c kyn.config.yaml",
		},
		{
			name: "no leading blank line",
			in:   "  # comment\n  kyn check\n",
			want: "  # comment\n  kyn check",
		},
		{
			name: "trailing blank lines trimmed",
			in:   "\n  kyn check\n\n\n",
			want: "  kyn check",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dedentExample(tt.in); got != tt.want {
				t.Fatalf("dedentExample(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// commandTree returns every command of the binary, cobra's own included.
func commandTree() []*cobra.Command {
	root := newRootCommand()
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	var out []*cobra.Command
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		out = append(out, cmd)
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return out
}

func command(t *testing.T, name string) *cobra.Command {
	t.Helper()
	for _, cmd := range newRootCommand().Commands() {
		if cmd.Name() == name {
			return cmd
		}
	}
	t.Fatalf("no command %q", name)
	return nil
}

// TestCommandExamplesAreUniformlyIndented guards dedentExample's use: a
// strings.TrimSpace on an Example block would leave its first line flush left.
func TestCommandExamplesAreUniformlyIndented(t *testing.T) {
	for _, cmd := range commandTree() {
		if cmd.Example == "" {
			continue
		}
		for _, line := range strings.Split(cmd.Example, "\n") {
			if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "  ") {
				t.Errorf("command %q: Example line is not indented: %q\nfull Example:\n%s",
					cmd.CommandPath(), line, cmd.Example)
			}
		}
	}
}

func TestHelp(t *testing.T) {
	banned := regexp.MustCompile(`(?i)\b(family|families|kin|migrate)\b|version 2|--name-only`)
	commands := commandTree()
	if len(commands) < 5 {
		t.Fatalf("commands = %d", len(commands))
	}
	for _, cmd := range commands {
		path := cmd.CommandPath()
		args := append(strings.Fields(path)[1:], "--help")
		code, screen, stderr := runKyn(t, "", args...)
		if code != ExitOK || screen == "" || stderr != "" {
			t.Errorf("%s --help: exit = %d, stderr = %q", path, code, stderr)
		}
		texts := map[string]string{
			"help screen": screen, "summary": cmd.Short, "description": cmd.Long,
			"flags": cmd.Flags().FlagUsages(), "example": cmd.Example,
		}
		for name, text := range texts {
			if found := banned.FindString(text); found != "" {
				t.Errorf("%s: %s contains %q:\n%s", path, name, found, text)
			}
		}
	}
}

func TestCheckExampleCarriesRecipe(t *testing.T) {
	src, err := os.ReadFile(semanticsSpec)
	if err != nil {
		t.Fatalf("read spec: %v", err)
	}
	// The spec is checked out with CRLF on Windows.
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	blocks := regexp.MustCompile("(?ms)^```bash\n(.*?)^```$").FindAllStringSubmatch(text, -1)
	if len(blocks) != 1 {
		t.Fatalf("bash blocks in %s: got %d, want 1", semanticsSpec, len(blocks))
	}
	var lines []string
	for _, line := range strings.Split(command(t, "check").Example, "\n") {
		lines = append(lines, strings.TrimPrefix(line, "  "))
	}
	example := strings.Join(lines, "\n")
	if !strings.Contains(example+"\n", blocks[0][1]) {
		t.Errorf("check example does not contain the recipe:\n%s\nexample:\n%s", blocks[0][1], example)
	}
	if !strings.Contains(example, "kyn check --base origin/main --head HEAD") {
		t.Errorf("check example lacks the git-mode form:\n%s", example)
	}
}

func TestCommandsAndHelpTexts(t *testing.T) {
	var names []string
	for _, cmd := range newRootCommand().Commands() {
		names = append(names, cmd.Name())
	}
	if got := strings.Join(names, " "); got != "check explain init version" {
		t.Errorf("commands = %q", got)
	}

	check, explain := command(t, "check"), command(t, "explain")
	for got, want := range map[string]string{
		check.Short:   "Evaluate changed files against the configured rules",
		explain.Short: "Show why each rule passed, failed or was skipped",
	} {
		if got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
	}
	usages := []struct {
		cmd        *cobra.Command
		flag, want string
	}{
		{check, "name-status", "Read git diff --name-status lines from --files-from or --stdin"},
		{explain, "name-status", "Read git diff --name-status lines from --files-from or --stdin"},
		{check, "fail-on-empty", "Fail if no rule matches a changed file"},
		{check, "dry-run-resolve", "Resolve rules and related paths only; evaluate nothing"},
		{explain, "fail-on", "Severity threshold for the text headline: error|warn"},
		{check, "show-passes", "Include passed, info and skipped results in text output"},
	}
	for _, u := range usages {
		flag := u.cmd.Flags().Lookup(u.flag)
		if flag == nil {
			t.Errorf("%s: no --%s", u.cmd.Name(), u.flag)
		} else if flag.Usage != u.want {
			t.Errorf("%s --%s = %q, want %q", u.cmd.Name(), u.flag, flag.Usage, u.want)
		}
	}
	if usage := check.Flags().Lookup("files").Usage; !strings.Contains(usage, "no deletion protection") {
		t.Errorf("--files = %q", usage)
	}
	for _, cmd := range []*cobra.Command{check, explain} {
		for _, env := range []string{"KYN_BASE_REF", "KYN_HEAD_REF"} {
			if !strings.Contains(cmd.Long, env) {
				t.Errorf("%s: description does not name %s", cmd.Name(), env)
			}
		}
	}

	shared := map[string]string{
		"config": "c", "files": "f", "files-from": "", "stdin": "", "name-status": "", "base": "", "head": "",
		"strict-input-mode": "", "cwd": "", "verbose": "", "format": "o", "fail-on": "",
	}
	for name, short := range shared {
		for _, cmd := range []*cobra.Command{check, explain} {
			flag := cmd.Flags().Lookup(name)
			if flag == nil || flag.Shorthand != short {
				t.Errorf("%s: --%s missing or has the wrong shorthand", cmd.Name(), name)
			}
		}
	}
	for _, name := range []string{"fail-on-empty", "summary-only", "dry-run-resolve", "show-passes"} {
		if check.Flags().Lookup(name) == nil {
			t.Errorf("check: no --%s", name)
		}
		if explain.Flags().Lookup(name) != nil {
			t.Errorf("explain: has --%s", name)
		}
	}
}
