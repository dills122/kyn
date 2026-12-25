// Command setaside replays kyn over the history of a repository and counts the
// paths each rule sets aside (docs/design/v3/07-conformance.md, "Before
// release: a measurement"). It reads only what git and kyn print and does no
// matching of its own. See README.md.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var errUsage = errors.New("wrong arguments; usage is in scripts/setaside/README.md")

func main() {
	err := errUsage
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "replay":
			err = replayCmd(os.Args[2:])
		case "report":
			err = reportCmd(os.Args[2:], os.Stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "setaside:", err)
		os.Exit(1)
	}
}

// record is one line of the output file: one commit under every rule set.
type record struct {
	Commit string             `json:"commit"`
	Date   string             `json:"date"`
	Sets   map[string]*result `json:"sets"`
}

// result is what kyn said about one commit under one rule set.
type result struct {
	Exit      int      `json:"exit"`
	Millis    int64    `json:"ms"`
	Stop      string   `json:"stop,omitempty"`   // "rule 9", "rule 10", "rule 11" or "other"
	Stderr    string   `json:"stderr,omitempty"` // when kyn stopped
	Rules     []string `json:"rules"`            // every rule ID that kyn named
	Instances []inst   `json:"instances,omitempty"`
	SetAside  []aside  `json:"setAside,omitempty"`
	TreeError string   `json:"treeError,omitempty"` // the counterpart lookup failed
	Unlisted  int      `json:"unlisted,omitempty"`  // tracked names plain input cannot carry
}

type inst struct {
	Rule    string   `json:"rule"`
	Sources []string `json:"sources"`
	State   string   `json:"state"`
}

// aside is one set-aside path. Counterpart is true when kyn, given every
// tracked path of that commit, resolves some source to this path.
type aside struct {
	Rule        string `json:"rule"`
	Path        string `json:"path"`
	Counterpart bool   `json:"counterpart"`
}

type replayer struct {
	repo, kyn string
	env       []string
	configs   map[string]string // rule set name -> absolute config path
}

func replayCmd(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	repo := fs.String("repo", "", "clone to replay; its working tree is overwritten")
	kyn := fs.String("kyn", "", "kyn binary")
	out := fs.String("out", "", "JSON lines file; commits already in it are skipped")
	since := fs.String("since", "", "oldest commit date, as git rev-list --since takes it")
	limit := fs.Int("limit", 0, "replay at most this many new commits (0: all)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repo == "" || *kyn == "" || *out == "" || fs.NArg() == 0 {
		return errUsage
	}
	return replay(*repo, *kyn, *out, *since, *limit, fs.Args())
}

func replay(repo, kyn, out, since string, limit int, configs []string) error {
	r := &replayer{configs: map[string]string{}}
	var err error
	if r.repo, err = filepath.Abs(repo); err != nil {
		return err
	}
	if r.kyn, err = filepath.Abs(kyn); err != nil {
		return err
	}
	for _, c := range configs {
		abs, err := filepath.Abs(c)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(filepath.Base(c), filepath.Ext(c))
		if r.configs[name] != "" {
			return fmt.Errorf("two configs are named %q", name)
		}
		r.configs[name] = abs
	}
	hooks, err := os.MkdirTemp("", "setaside-nohooks-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(hooks) }()
	r.env = append(os.Environ(), "GIT_LFS_SKIP_SMUDGE=1", "GIT_TERMINAL_PROMPT=0")
	r.env = append(r.env, gitConfigEnv(
		"core.hooksPath", hooks, "core.fsmonitor", "false",
		"gc.auto", "0", "maintenance.auto", "false", "advice.detachedHead", "false")...)

	done, err := readRecords(out)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	seen := map[string]bool{}
	for _, rec := range done {
		seen[rec.Commit] = true
	}

	// The newest commit is taken from the branch the clone was made on, not
	// from HEAD, which the replay itself moves.
	args := []string{"rev-list", "--first-parent", "--reverse", "--parents", "--timestamp"}
	if since != "" {
		args = append(args, "--since="+since)
	}
	list, err := r.git(nil, append(args, "refs/remotes/origin/HEAD")...)
	if err != nil {
		return err
	}
	var todo [][]string
	for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
		f := strings.Fields(line) // timestamp, commit, parents
		if len(f) >= 3 && !seen[f[1]] {
			todo = append(todo, f)
		}
	}
	if limit > 0 && len(todo) > limit {
		todo = todo[:limit]
	}
	if len(todo) == 0 {
		return nil
	}
	if err := r.prefetch(todo); err != nil {
		return err
	}

	f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	for i, c := range todo {
		rec, err := r.commit(c)
		if err != nil {
			return fmt.Errorf("commit %s: %w", c[1], err)
		}
		line, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			return err
		}
		if (i+1)%100 == 0 {
			fmt.Fprintf(os.Stderr, "%s: %d of %d\n", filepath.Base(r.repo), i+1, len(todo))
		}
	}
	return nil
}

func gitConfigEnv(kv ...string) []string {
	env := []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(kv)/2)}
	for i := 0; i < len(kv); i += 2 {
		env = append(env,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i/2, kv[i]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i/2, kv[i+1]))
	}
	return env
}

func (r *replayer) git(stdin io.Reader, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = r.repo, r.env, stdin
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), nil
}

// prefetch downloads the blobs the replay needs from a partial clone in bulk,
// so that a checkout does not fetch its own. It does nothing in a full clone.
func (r *replayer) prefetch(todo [][]string) error {
	if out, err := r.git(nil, "config", "--default", "", "--get", "remote.origin.promisor"); err != nil || strings.TrimSpace(out) != "true" {
		return err
	}
	want := map[string]bool{}
	tree, err := r.git(nil, "ls-tree", "-r", todo[0][1])
	if err != nil {
		return err
	}
	for _, line := range strings.Split(tree, "\n") {
		if f := strings.Fields(line); len(f) > 2 && f[1] == "blob" {
			want[f[2]] = true
		}
	}
	var pairs strings.Builder
	for _, c := range todo {
		pairs.WriteString(c[1] + " " + c[2] + "\n")
	}
	raw, err := r.git(strings.NewReader(pairs.String()), "diff-tree", "--stdin", "-r", "--no-renames", "--no-abbrev", "--raw")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line) // :mode mode sha sha status path
		if len(f) < 5 || !strings.HasPrefix(f[0], ":") {
			continue
		}
		for side, mode := range []string{f[0][1:], f[1]} {
			if mode != "000000" && mode != "160000" {
				want[f[2+side]] = true
			}
		}
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	cmd := exec.Command("git", "cat-file", "--batch-check")
	cmd.Dir, cmd.Env = r.repo, append(append([]string(nil), r.env...), "GIT_NO_LAZY_FETCH=1")
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	have, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	var missing []string
	for _, line := range strings.Split(string(have), "\n") {
		if id, ok := strings.CutSuffix(line, " missing"); ok {
			missing = append(missing, id)
		}
	}
	fmt.Fprintf(os.Stderr, "%s: fetching %d of %d blobs\n", filepath.Base(r.repo), len(missing), len(ids))
	const batch = 20000
	for len(missing) > 0 {
		n := min(batch, len(missing))
		if _, err := r.git(strings.NewReader(strings.Join(missing[:n], "\n")+"\n"),
			"-c", "fetch.negotiationAlgorithm=noop", "fetch", "origin", "--quiet", "--no-tags",
			"--no-write-fetch-head", "--recurse-submodules=no", "--filter=blob:none", "--stdin"); err != nil {
			return err
		}
		missing = missing[n:]
	}
	return nil
}

func (r *replayer) commit(c []string) (*record, error) {
	var sec int64
	if _, err := fmt.Sscan(c[0], &sec); err != nil {
		return nil, err
	}
	if _, err := r.git(nil, "checkout", "--quiet", "--force", "--detach", c[1]); err != nil {
		return nil, err
	}
	rec := &record{Commit: c[1], Date: time.Unix(sec, 0).UTC().Format(time.RFC3339), Sets: map[string]*result{}}
	tracked := sync.OnceValues(r.tracked)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for name, config := range r.configs {
		wg.Add(1)
		go func(name, config string) {
			defer wg.Done()
			res, err := r.check(config, c[2], tracked)
			mu.Lock()
			defer mu.Unlock()
			rec.Sets[name] = res
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", name, err)
			}
		}(name, config)
	}
	wg.Wait()
	return rec, firstErr
}

// listing is the tracked paths of the checked-out commit, one per line.
type listing struct {
	lines    string
	unlisted int
}

func (r *replayer) tracked() (listing, error) {
	out, err := r.git(nil, "ls-files", "-z")
	if err != nil {
		return listing{}, err
	}
	var l listing
	var b strings.Builder
	for _, p := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if strings.ContainsAny(p, "\t\r\n") || strings.HasPrefix(p, `"`) || strings.TrimSpace(p) == "" {
			l.unlisted++ // plain input cannot carry it (02-semantics.md §6)
			continue
		}
		b.WriteString(p + "\n")
	}
	l.lines = b.String()
	return l, nil
}

func (r *replayer) runKyn(stdin io.Reader, args ...string) (stdout []byte, stderr string, exit int, err error) {
	cmd := exec.Command(r.kyn, args...)
	cmd.Dir, cmd.Env, cmd.Stdin = r.repo, r.env, stdin
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		err = nil
	}
	if err != nil {
		return nil, "", 0, err
	}
	return out.Bytes(), strings.TrimSpace(errOut.String()), cmd.ProcessState.ExitCode(), nil
}

func (r *replayer) check(config, parent string, tracked func() (listing, error)) (*result, error) {
	start := time.Now()
	out, stderr, exit, err := r.runKyn(nil, "check", "-c", config, "--base", parent, "--head", "HEAD", "--format", "json")
	if err != nil {
		return nil, err
	}
	res := &result{Exit: exit, Millis: time.Since(start).Milliseconds()}
	if exit != 0 && exit != 1 {
		res.Stop, res.Stderr = stopKind(stderr), stderr
		return res, nil
	}
	var rep struct {
		Without  []string `json:"rulesWithoutInstances"`
		SetAside []struct {
			RuleID string `json:"ruleId"`
			Path   string `json:"path"`
		} `json:"setAside"`
		Results []struct {
			RuleID  string   `json:"ruleId"`
			Sources []string `json:"sources"`
			State   string   `json:"relatedState"`
		} `json:"results"`
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		return nil, fmt.Errorf("kyn check printed no JSON (exit %d, stderr %q): %w", exit, stderr, err)
	}
	rules := map[string]bool{}
	for _, id := range rep.Without {
		rules[id] = true
	}
	for _, x := range rep.Results {
		rules[x.RuleID] = true
		res.Instances = append(res.Instances, inst{Rule: x.RuleID, Sources: x.Sources, State: x.State})
	}
	res.Rules = sortedKeys(rules)
	if len(rep.SetAside) == 0 {
		return res, nil
	}

	related, err := r.wholeTree(config, tracked, res)
	if err != nil {
		return nil, err
	}
	for _, a := range rep.SetAside {
		res.SetAside = append(res.SetAside, aside{Rule: a.RuleID, Path: a.Path, Counterpart: related[a.RuleID+"\x00"+a.Path]})
	}
	return res, nil
}

// wholeTree asks kyn to resolve every tracked path and returns the related
// paths it found, keyed by rule ID and path. A set-aside path among them has a
// source in this tree.
func (r *replayer) wholeTree(config string, tracked func() (listing, error), res *result) (map[string]bool, error) {
	list, err := tracked()
	if err != nil {
		return nil, err
	}
	res.Unlisted = list.unlisted
	out, stderr, exit, err := r.runKyn(strings.NewReader(list.lines), "check", "-c", config, "--stdin", "--dry-run-resolve", "--format", "json")
	if err != nil {
		return nil, err
	}
	if exit != 0 {
		res.TreeError = stderr
		return nil, nil
	}
	var rep struct {
		Rules []struct {
			RuleID    string `json:"ruleId"`
			Instances []struct {
				Related string `json:"related"`
			} `json:"instances"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		return nil, fmt.Errorf("kyn check --dry-run-resolve printed no JSON: %w", err)
	}
	related := map[string]bool{}
	for _, rule := range rep.Rules {
		for _, i := range rule.Instances {
			related[rule.RuleID+"\x00"+i.Related] = true
		}
	}
	return related, nil
}

// stopKind names the resolve-time rule of 04-grammar.md that a message is from.
func stopKind(stderr string) string {
	switch {
	case strings.Contains(stderr, "matches two match globs with different bindings"):
		return "rule 9"
	case strings.Contains(stderr, "so a file would be related to itself"):
		return "rule 10"
	case strings.Contains(stderr, "resolves to") && strings.Contains(stderr, "which is not a clean path"):
		return "rule 11"
	}
	return "other"
}

func readRecords(path string) ([]record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var recs []record
	dec := json.NewDecoder(bufio.NewReader(f))
	for {
		var rec record
		if err := dec.Decode(&rec); errors.Is(err, io.EOF) {
			return recs, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: record %d: %w (remove the cut-off last line to resume)", path, len(recs)+1, err)
		}
		recs = append(recs, rec)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
