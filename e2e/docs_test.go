package e2e

// The documentation harness: every complete config in the live pages loads,
// every marked command block runs and prints what the page shows, and no page
// uses v2 vocabulary, unknown flags, lossy piped input or another version's
// pins. e2e/README.md describes the markers for page authors.

import (
	"context"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// docsPending names the live files not yet rewritten for v3. They are skipped,
// and TestDocsPending fails for one that would pass every check, so the list
// only shrinks. One entry per line, sorted.
var docsPending = []string{
	"README.md",
	"docs/overrides/404.html",
	"docs/overrides/home.html",
	"docs/overrides/partials/logo.html",
	"docs/release.md",
	"docs/site/ci.md",
	"docs/site/concepts.md",
	"docs/site/config.md",
	"docs/site/getting-started.md",
	"docs/site/install.md",
	"docs/site/presets.md",
	"docs/site/recipes/frontend.md",
	"docs/site/recipes/go-api.md",
	"docs/site/recipes/terraform.md",
	"docs/site/reference.md",
	"docs/site/troubleshooting.md",
	"mkdocs.yml",
}

// The files whose subject is the v2 format or an older release.
var (
	docsVocabularyExempt = []string{"docs/site/releases/v0.2.0.md", "docs/site/upgrade.md"}
	docsPinsExempt       = []string{"docs/site/upgrade.md"}
)

const (
	docsPinsExemptDir = "docs/site/releases/"
	docsOldRelease    = "docs/site/releases/v0.1.3.md" // not a live page
)

// docsProblem is one failure of one check, at a line of a page.
type docsProblem struct {
	file string // repository-relative, slash-separated
	line int
	msg  string
}

func (p docsProblem) String() string { return fmt.Sprintf("%s:%d: %s", p.file, p.line, p.msg) }

// docsBlock is a code block: a Markdown fence, or a pre or code element.
type docsBlock struct {
	lang   string
	line   int      // of the opening fence; lines[i] is at line+1+i
	lines  []string // without the indentation of the fence
	closed bool
	marker *docsMarker // the kyn-run comment directly above, if any
}

func (b docsBlock) content() string {
	if len(b.lines) == 0 {
		return ""
	}
	return strings.Join(b.lines, "\n") + "\n"
}

// docsMarker is a parsed "<!-- kyn-run: ... -->" comment. Exactly one of
// project, files and session is set.
type docsMarker struct {
	line    int
	project string
	files   []string
	session string
	exit    int
}

func (m docsMarker) String() string {
	var source string
	switch {
	case m.project != "":
		source = "project=" + m.project
	case m.session != "":
		source = "session=" + m.session
	default:
		source = "files=" + strings.Join(m.files, ",")
	}
	return fmt.Sprintf("%s exit=%d", source, m.exit)
}

// docsPage is one live file.
type docsPage struct {
	name     string
	blocks   []docsBlock
	text     [][]string // views of the whole file, one string per line
	problems []docsProblem
}

func (p *docsPage) problem(line int, format string, args ...any) docsProblem {
	return docsProblem{p.name, line, fmt.Sprintf(format, args...)}
}

// --- Markdown -----------------------------------------------------------

var (
	docsQuoteMarker = regexp.MustCompile(`^ {0,3}> ?`)
	docsListMarker  = regexp.MustCompile(`^(?:[-*+]|\d{1,9}[.)])[ \t]+`)
	docsFenceOpen   = regexp.MustCompile("^(`{3,}|~{3,})(.*)$")
	docsInlineCode  = regexp.MustCompile("`[^`]*`")
	docsMarkerHint  = regexp.MustCompile(`(?i)<!--\s*kyn[-_ ]?run`)
	docsMarkerLine  = regexp.MustCompile(`^\s*<!--\s*kyn-run:\s*(.*?)\s*-->\s*$`)
	docsMarkerAttr  = regexp.MustCompile(`^\s*([a-z]+)=("[^"]*"|[^\s"]+)`)
	docsSimpleName  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// docsParseMarkdown finds the fenced code blocks of text, at any indentation,
// so that fences in lists, admonitions, tabs and block quotes count, and
// attaches each kyn-run marker to the fence on the next line.
func docsParseMarkdown(name, text string) *docsPage {
	lines := strings.Split(normalizeGoldenText(text), "\n")
	p := &docsPage{name: name, text: [][]string{lines}}
	var (
		block   *docsBlock
		fence   string // the opening run of backticks or tildes
		indent  int
		quotes  int
		pending *docsMarker
	)
	end := func(closed bool) {
		block.closed = closed
		p.blocks = append(p.blocks, *block)
		block = nil
	}
	unused := func() {
		if pending != nil {
			p.problems = append(p.problems, p.problem(pending.line,
				"the kyn-run marker is not on the line directly above a bash block"))
			pending = nil
		}
	}
	for i, line := range lines {
		number := i + 1
		if block != nil {
			rest, stripped := line, 0
			for ; stripped < quotes; stripped++ {
				m := docsQuoteMarker.FindString(rest)
				if m == "" {
					break
				}
				rest = rest[len(m):]
			}
			if stripped < quotes {
				p.problems = append(p.problems, p.problem(number,
					"the block quote ends inside the fence opened at line %d; close the fence", block.line))
				end(false)
				// The line is outside the fence: fall through.
			} else {
				trimmed := strings.TrimLeft(rest, " \t")
				lead := len(rest) - len(trimmed)
				run := len(trimmed) - len(strings.TrimLeft(trimmed, fence[:1]))
				closes := run >= len(fence) && strings.TrimSpace(trimmed[run:]) == "" && lead <= indent+3
				if trimmed != "" && lead < indent {
					p.problems = append(p.problems, p.problem(number,
						"indented less than the fence opened at line %d, so it leaves the list or admonition", block.line))
				}
				if closes {
					end(true)
					continue
				}
				if run >= len(fence) && lead == indent {
					p.problems = append(p.problems, p.problem(number,
						"a fence opens inside the fence of line %d; close that one, or make it longer", block.line))
				}
				block.lines = append(block.lines, rest[min(indent, lead):])
				continue
			}
		}

		rest, depth := line, 0
		for m := docsQuoteMarker.FindString(rest); m != ""; m = docsQuoteMarker.FindString(rest) {
			rest = rest[len(m):]
			depth++
		}
		trimmed := strings.TrimLeft(rest, " \t")
		column := len(rest) - len(trimmed)
		if m := docsListMarker.FindString(trimmed); m != "" && docsFenceOpen.MatchString(trimmed[len(m):]) {
			trimmed, column = trimmed[len(m):], column+len(m)
		}
		if m := docsFenceOpen.FindStringSubmatch(trimmed); m != nil &&
			(m[1][0] != '`' || !strings.Contains(m[2], "`")) {
			fence, indent, quotes = m[1], column, depth
			block = &docsBlock{lang: docsLang(m[2]), line: number}
			if pending != nil && pending.line == number-1 {
				if block.lang != "bash" {
					p.problems = append(p.problems, p.problem(pending.line,
						"a kyn-run marker must be above a bash block; this one is %q", block.lang))
				} else {
					block.marker = pending
				}
				pending = nil
			}
			unused()
			continue
		}
		unused()
		if !docsMarkerHint.MatchString(docsInlineCode.ReplaceAllString(rest, "")) {
			continue
		}
		marker, err := docsParseMarker(rest)
		if err != nil {
			p.problems = append(p.problems, p.problem(number, "bad kyn-run marker: %v", err))
			continue
		}
		marker.line = number
		pending = marker
	}
	if block != nil {
		p.problems = append(p.problems, p.problem(block.line, "this fence is never closed"))
		end(false)
	}
	unused()
	return p
}

// docsLang is the language of a fence's info string: "bash", "bash title=x",
// "bash{.x}" and "{ .bash title=x }" are all bash.
func docsLang(info string) string {
	info = strings.TrimSpace(info)
	if strings.HasPrefix(info, "{") {
		unquoted := regexp.MustCompile(`"[^"]*"|'[^']*'`).ReplaceAllString(info, "")
		if m := regexp.MustCompile(`[{\s]\.([\w+-]+)`).FindStringSubmatch(unquoted); m != nil {
			return strings.ToLower(m[1])
		}
		return ""
	}
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return ""
	}
	word, _, _ := strings.Cut(fields[0], "{")
	return strings.ToLower(strings.TrimPrefix(word, "."))
}

func docsParseMarker(line string) (*docsMarker, error) {
	m := docsMarkerLine.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("want a whole line of the form <!-- kyn-run: project=NAME exit=1 -->")
	}
	marker := &docsMarker{}
	seen := map[string]bool{}
	sources := 0
	for rest := m[1]; strings.TrimSpace(rest) != ""; {
		attr := docsMarkerAttr.FindStringSubmatch(rest)
		if attr == nil {
			return nil, fmt.Errorf("cannot read %q; attributes are key=value or key=\"a b\"", strings.TrimSpace(rest))
		}
		rest = rest[len(attr[0]):]
		key, value := attr[1], strings.Trim(attr[2], `"`)
		if seen[key] {
			return nil, fmt.Errorf("%s is given twice", key)
		}
		seen[key] = true
		switch key {
		case "project", "session":
			if !docsSimpleName.MatchString(value) {
				return nil, fmt.Errorf("%s=%q is not a name of letters, digits, - and _", key, value)
			}
			if key == "project" {
				marker.project = value
			} else {
				marker.session = value
			}
			sources++
		case "files":
			marker.files = strings.Fields(value)
			if len(marker.files) == 0 {
				return nil, fmt.Errorf("files is empty")
			}
			for _, f := range marker.files {
				if path.Clean(f) != f || path.IsAbs(f) || f == "." || f == ".." || strings.HasPrefix(f, "../") ||
					strings.Contains(f, `\`) || f == "kyn.config.yaml" {
					return nil, fmt.Errorf("files: %q is not a clean relative path for a related or source file", f)
				}
			}
			sources++
		case "exit":
			code, err := strconv.Atoi(value)
			if err != nil || code < 0 || code > 255 {
				return nil, fmt.Errorf("exit=%q is not an exit code", value)
			}
			marker.exit = code
		default:
			return nil, fmt.Errorf("unknown attribute %q; want project, files, session or exit", key)
		}
	}
	if sources != 1 {
		return nil, fmt.Errorf("want exactly one of project, files and session, have %d", sources)
	}
	return marker, nil
}

// --- HTML, YAML ---------------------------------------------------------

var (
	docsTag     = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)
	docsPreOpen = regexp.MustCompile(`(?i)<pre\b[^<>]*>`)
	docsPreEnd  = regexp.MustCompile(`(?i)</pre\s*>`)
	docsCode    = regexp.MustCompile(`(?is)<code\b[^<>]*>(.*?)</code\s*>`)
)

// docsStripTags is the text of an HTML fragment, line for line.
func docsStripTags(fragment string) string {
	stripped := docsTag.ReplaceAllStringFunc(fragment, func(tag string) string {
		return strings.Repeat("\n", strings.Count(tag, "\n"))
	})
	return html.UnescapeString(stripped)
}

// docsParseHTML takes pre elements, and code elements outside them, as code
// blocks. Prose checks see both the source and the text without tags.
func docsParseHTML(name, text string) *docsPage {
	text = normalizeGoldenText(text)
	p := &docsPage{name: name, text: [][]string{
		strings.Split(text, "\n"),
		strings.Split(docsStripTags(text), "\n"),
	}}
	add := func(start int, fragment string) {
		p.blocks = append(p.blocks, docsBlock{
			line:   strings.Count(text[:start], "\n"),
			lines:  strings.Split(docsStripTags(fragment), "\n"),
			closed: true,
		})
	}
	outside := []byte(text)
	for at := 0; ; {
		open := docsPreOpen.FindStringIndex(text[at:])
		if open == nil {
			break
		}
		start := at + open[1]
		closing := docsPreEnd.FindStringIndex(text[start:])
		if closing == nil {
			p.problems = append(p.problems, p.problem(1+strings.Count(text[:start], "\n"), "this <pre> is never closed"))
			break
		}
		add(start, text[start:start+closing[0]])
		for i := at + open[0]; i < start+closing[1]; i++ {
			if outside[i] != '\n' {
				outside[i] = ' '
			}
		}
		at = start + closing[1]
	}
	for _, m := range docsCode.FindAllSubmatchIndex(outside, -1) {
		add(m[2], text[m[2]:m[3]])
	}
	return p
}

// docsParseReleaseNotes reads the release header and footer of a GoReleaser
// config as one Markdown page that keeps the file's line numbers.
func docsParseReleaseNotes(name, text string) (*docsPage, error) {
	text = normalizeGoldenText(text)
	var config struct {
		Release struct {
			Header yaml.Node `yaml:"header"`
			Footer yaml.Node `yaml:"footer"`
		} `yaml:"release"`
	}
	if err := yaml.Unmarshal([]byte(text), &config); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	lines := make([]string, strings.Count(text, "\n")+1)
	for key, node := range map[string]yaml.Node{"header": config.Release.Header, "footer": config.Release.Footer} {
		if node.Style&yaml.LiteralStyle == 0 {
			return nil, fmt.Errorf("%s: release.%s is not a literal block (|)", name, key)
		}
		// node.Line is the line of the |; the text starts on the next.
		for i, line := range strings.Split(strings.TrimRight(node.Value, "\n"), "\n") {
			lines[node.Line+i] = line
		}
	}
	return docsParseMarkdown(name, strings.Join(lines, "\n")), nil
}

// --- The live pages -----------------------------------------------------

func docsRead(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

// docsLiveNames lists the live files, sorted.
func docsLiveNames(t *testing.T) []string {
	t.Helper()
	names := []string{
		".goreleaser.yml", "README.md", "docs/README.md", "docs/release-notes.md",
		"docs/release.md", "e2e/README.md", "mkdocs.yml",
	}
	for _, tree := range []struct{ dir, ext string }{{"docs/site", ".md"}, {"docs/overrides", ".html"}} {
		found := 0
		err := filepath.WalkDir(filepath.Join("..", filepath.FromSlash(tree.dir)), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != tree.ext {
				return err
			}
			rel, err := filepath.Rel("..", p)
			if err != nil {
				return err
			}
			if name := filepath.ToSlash(rel); name != docsOldRelease {
				names = append(names, name)
				found++
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", tree.dir, err)
		}
		if found == 0 {
			t.Fatalf("no %s files under %s", tree.ext, tree.dir)
		}
	}
	slices.Sort(names)
	return names
}

func docsLoadPage(t *testing.T, name string) *docsPage {
	t.Helper()
	text := docsRead(t, name)
	switch {
	case name == ".goreleaser.yml":
		p, err := docsParseReleaseNotes(name, text)
		if err != nil {
			t.Fatal(err)
		}
		return p
	case path.Ext(name) == ".html":
		return docsParseHTML(name, text)
	case path.Ext(name) == ".yml":
		return &docsPage{name: name, text: [][]string{strings.Split(normalizeGoldenText(text), "\n")}}
	default:
		return docsParseMarkdown(name, text)
	}
}

// docsCheckedPages is every live page not in docsPending.
func docsCheckedPages(t *testing.T) []*docsPage {
	t.Helper()
	var pages []*docsPage
	for _, name := range docsLiveNames(t) {
		if !slices.Contains(docsPending, name) {
			pages = append(pages, docsLoadPage(t, name))
		}
	}
	return pages
}

// docsCheckAll runs one checker over every checked page.
func docsCheckAll(t *testing.T, check func(*docsPage) []docsProblem) {
	t.Helper()
	for _, p := range docsCheckedPages(t) {
		docsReport(t, check(p))
	}
}

func docsReport(t *testing.T, problems []docsProblem) {
	t.Helper()
	for _, p := range problems {
		t.Error(p.String())
	}
}

// --- Fences -------------------------------------------------------------

// checkFences reports what the parser could not read, so that no block is
// skipped in silence: unclosed fences and misplaced or malformed markers.
func checkFences(p *docsPage) []docsProblem { return p.problems }

// --- Complete configs ---------------------------------------------------

var (
	docsVersion3   = regexp.MustCompile(`^version:[ \t]*3[ \t]*(#.*)?$`)
	docsConfigLine = regexp.MustCompile(`kyn\.config\.yaml:(\d+):`)
)

// docsIsConfig reports whether a block is a complete config.
func docsIsConfig(b docsBlock) bool {
	return (b.lang == "yaml" || b.lang == "yml") && len(b.lines) > 0 && docsVersion3.MatchString(b.lines[0])
}

// checkConfigs loads every complete config of a page.
func checkConfigs(t *testing.T, p *docsPage) []docsProblem {
	t.Helper()
	var problems []docsProblem
	for _, b := range p.blocks {
		if !docsIsConfig(b) {
			if b.lang == "yaml" || b.lang == "yml" {
				if i := slices.IndexFunc(b.lines, docsVersion3.MatchString); i > 0 {
					problems = append(problems, p.problem(b.line+1+i,
						"\"version: 3\" must be the first line of a complete config; this block is not loaded"))
				}
			}
			continue
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "kyn.config.yaml"), []byte(b.content()), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, stderr, code := runKyn(t, dir, []string{"check", "--files", ""})
		if code == 0 {
			continue
		}
		line := b.line + 1
		if m := docsConfigLine.FindStringSubmatch(stderr); m != nil {
			n, _ := strconv.Atoi(m[1])
			line = b.line + n
		}
		problems = append(problems, p.problem(line, "the config of the block at line %d does not load (exit %d): %s",
			b.line, code, strings.TrimSpace(stderr)))
	}
	return problems
}

// --- Marked blocks ------------------------------------------------------

// docsRunner runs the marked blocks of one page. Session directories live as
// long as t.
type docsRunner struct {
	t        *testing.T
	page     *docsPage
	sessions map[string]string
	broken   map[string]int // session -> line of its first failed block
}

func newDocsRunner(t *testing.T, p *docsPage) *docsRunner {
	return &docsRunner{t: t, page: p, sessions: map[string]string{}, broken: map[string]int{}}
}

// marked returns the indexes of the page's marked blocks.
func (r *docsRunner) marked() []int {
	var indexes []int
	for i, b := range r.page.blocks {
		if b.marker != nil {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

func checkExamples(t *testing.T, p *docsPage) []docsProblem {
	t.Helper()
	r := newDocsRunner(t, p)
	var problems []docsProblem
	for _, i := range r.marked() {
		problems = append(problems, r.run(t, i)...)
	}
	return problems
}

// docsEnv is recipeEnv with a git identity and no default refs for kyn.
func docsEnv(t *testing.T) []string {
	t.Helper()
	env := slices.DeleteFunc(recipeEnv(t), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == "KYN_BASE_REF" || name == "KYN_HEAD_REF"
	})
	return append(env,
		"GIT_AUTHOR_NAME=Kyn Docs", "GIT_AUTHOR_EMAIL=docs@kyn.invalid",
		"GIT_COMMITTER_NAME=Kyn Docs", "GIT_COMMITTER_EMAIL=docs@kyn.invalid",
	)
}

// run runs the marked block at index i and compares its stdout with the next
// block if that is a text block.
func (r *docsRunner) run(t *testing.T, i int) []docsProblem {
	t.Helper()
	p, b := r.page, r.page.blocks[i]
	m := b.marker
	fail := func(line int, format string, args ...any) []docsProblem {
		if m.session != "" && r.broken[m.session] == 0 {
			r.broken[m.session] = b.line
		}
		return []docsProblem{p.problem(line, format, args...)}
	}
	if line := r.broken[m.session]; m.session != "" && line != 0 {
		return []docsProblem{p.problem(b.line, "not run: session %q already failed at line %d", m.session, line)}
	}

	var dir string
	switch {
	case m.session != "":
		if r.sessions[m.session] == "" {
			r.sessions[m.session] = r.t.TempDir()
		}
		dir = r.sessions[m.session]
	case m.project != "":
		dir = t.TempDir()
		source := filepath.Join("projects", m.project)
		if info, err := os.Stat(source); err != nil || !info.IsDir() {
			return fail(m.line, "project=%s: there is no e2e/projects/%s", m.project, m.project)
		}
		docsCopyTree(t, source, dir)
	default:
		config := ""
		for _, above := range p.blocks[:i] {
			if docsIsConfig(above) {
				config = above.content()
			}
		}
		if config == "" {
			return fail(m.line, "files= needs a complete config (a yaml block starting \"version: 3\") above it")
		}
		dir = t.TempDir()
		docsWriteFile(t, filepath.Join(dir, "kyn.config.yaml"), config)
		for _, f := range m.files {
			docsWriteFile(t, filepath.Join(dir, filepath.FromSlash(f)), "")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	stdout, stderr, code := docsExec(t, ctx, dir, docsEnv(t), "bash", "-e", "-c", b.content())
	output := fmt.Sprintf("\n--- stdout ---\n%s--- stderr ---\n%s", stdout, stderr)
	if code != m.exit {
		return fail(b.line, "the block (%s) exited %d, want %d%s", m, code, m.exit, output)
	}
	if i+1 >= len(p.blocks) || p.blocks[i+1].lang != "text" {
		return nil
	}
	shown := p.blocks[i+1]
	got := normalizeGoldenText(stdout)
	if got == shown.content() {
		return nil
	}
	want, have := strings.SplitAfter(shown.content(), "\n"), strings.SplitAfter(got, "\n")
	n := 0
	for n < len(want) && n < len(have) && want[n] == have[n] {
		n++
	}
	at := func(lines []string) string {
		if n >= len(lines) || lines[n] == "" {
			return "nothing more"
		}
		return strconv.Quote(lines[n])
	}
	return fail(shown.line+1+n, "the text block is not the stdout of the block at line %d: the page has %s, kyn printed %s\n"+
		"the whole stdout is:\n%s--- stderr ---\n%s", b.line, at(want), at(have), stdout, stderr)
}

func docsWriteFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", name, err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func docsCopyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		docsWriteFile(t, filepath.Join(to, rel), string(data))
		return nil
	})
	if err != nil {
		t.Fatalf("copy %s: %v", from, err)
	}
}

// --- Output -------------------------------------------------------------

var docsHeadline = regexp.MustCompile(`^(PASS|FAIL|NON-BLOCKING)($|[^\w-])`)

// checkOutputIsRun requires a block that starts with a report headline to be a
// text block following a marked block, so that the output is checked.
func checkOutputIsRun(p *docsPage) []docsProblem {
	if path.Ext(p.name) == ".html" {
		return nil
	}
	var problems []docsProblem
	for i, b := range p.blocks {
		first := slices.IndexFunc(b.lines, func(l string) bool { return strings.TrimSpace(l) != "" })
		if first < 0 || !docsHeadline.MatchString(b.lines[first]) {
			continue
		}
		if b.lang != "text" || i == 0 || p.blocks[i-1].marker == nil {
			problems = append(problems, p.problem(b.line, "report output that nothing runs: make it a text block "+
				"and put a bash block with a kyn-run marker just before it"))
		}
	}
	return problems
}

// --- Commands -----------------------------------------------------------

// docsLogical is one command line: physical lines joined at a trailing
// backslash, pipe or &&, and the folded scalars of a YAML step.
type docsLogical struct {
	first, last int // indexes into the block's lines
	text        string
}

var (
	docsFolded  = regexp.MustCompile(`:[ \t]*>[-+]?[ \t]*$`)
	docsLiteral = regexp.MustCompile(`:[ \t]*\|[-+]?$`) // a YAML block, not a pipe
)

func docsLogicalLines(lines []string) []docsLogical {
	indentOf := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	var out []docsLogical
	for i := 0; i < len(lines); i++ {
		l := docsLogical{first: i, last: i}
		text := strings.TrimRight(lines[i], " \t")
		folded := docsFolded.MatchString(text)
		if folded {
			for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || indentOf(lines[i+1]) > indentOf(lines[l.first])) {
				i++
				text += " " + strings.TrimSpace(lines[i])
			}
		}
		for !folded && i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			switch {
			case strings.HasSuffix(text, `\`):
				text = strings.TrimSuffix(text, `\`)
			case docsLiteral.MatchString(text):
				next = ""
			case strings.HasSuffix(text, "|"), strings.HasSuffix(text, "&&"):
			case strings.HasPrefix(next, "|"):
			default:
				next = ""
			}
			if next == "" {
				break
			}
			i++
			text = strings.TrimRight(text+" "+next, " \t")
		}
		if folded {
			text = docsFolded.ReplaceAllString(lines[l.first], ":") + strings.TrimPrefix(text, strings.TrimRight(lines[l.first], " \t"))
		}
		l.last, l.text = i, text
		out = append(out, l)
	}
	return out
}

var (
	docsPlaceholder = regexp.MustCompile(`<[^<>\s()|]+>`)
	docsRedirect    = regexp.MustCompile(`\d?>&\d|&?\d?>>?[ \t]*([^\s|;&()]*)`)
	docsCommandEnd  = regexp.MustCompile(`\|\||&&|;|&|#`)
	docsQuotes      = strings.NewReplacer(`"`, "", `'`, "", "`", "")
	docsKynImage    = regexp.MustCompile(`^ghcr\.io/[^/]+/kyn([:@].*)?$`)
)

// docsPipelines splits a command line into commands and each command into the
// words of its pipeline stages. Quotes are dropped and redirections removed.
func docsPipelines(line string) [][][]string {
	line = docsPlaceholder.ReplaceAllString(line, "X")
	// A redirection's target is dropped, unless it is kyn: then the > was a
	// prompt.
	line = docsRedirect.ReplaceAllStringFunc(line, func(m string) string {
		if target := docsRedirect.FindStringSubmatch(m)[1]; docsIsKyn(target) {
			return " " + target
		}
		return " "
	})
	var pipelines [][][]string
	for _, command := range docsCommandEnd.Split(line, -1) {
		var stages [][]string
		for _, stage := range strings.Split(command, "|") {
			stage = strings.NewReplacer("(", " ", ")", " ").Replace(stage)
			stages = append(stages, strings.Fields(docsQuotes.Replace(stage)))
		}
		pipelines = append(pipelines, stages)
	}
	return pipelines
}

// docsIsKyn reports whether a word runs kyn: the binary or a kyn image.
func docsIsKyn(word string) bool {
	base := path.Base(strings.ReplaceAll(word, `\`, "/"))
	return base == "kyn" || base == "kyn.exe" || docsKynImage.MatchString(word)
}

var (
	docsHelpFlag = regexp.MustCompile(`(?m)^\s+(?:(-\w), )?(--[a-z][a-z-]*)`)
	docsCommands = []string{"check", "explain", "init"}
)

// docsHelpFlags returns the flags that each command's --help lists.
func docsHelpFlags(t *testing.T) map[string]map[string]bool {
	t.Helper()
	all := map[string]map[string]bool{}
	for _, command := range docsCommands {
		stdout, stderr, code := runKyn(t, ".", []string{command, "--help"})
		_, section, found := strings.Cut(normalizeGoldenText(stdout), "\nFlags:\n")
		if code != 0 || !found {
			t.Fatalf("kyn %s --help: exit = %d, no Flags section\n%s%s", command, code, stdout, stderr)
		}
		flags := map[string]bool{}
		for _, m := range docsHelpFlag.FindAllStringSubmatch(section, -1) {
			flags[m[1]], flags[m[2]] = true, true
		}
		delete(flags, "")
		all[command] = flags
	}
	return all
}

// checkFlags requires every flag after "kyn check", "explain" or "init", or
// after a kyn image, to be in that command's --help.
func checkFlags(p *docsPage, help map[string]map[string]bool) []docsProblem {
	var problems []docsProblem
	for _, b := range p.blocks {
		for _, l := range docsLogicalLines(b.lines) {
			for _, pipeline := range docsPipelines(l.text) {
				for _, words := range pipeline {
					for _, bad := range docsUnknownFlags(words, help) {
						problems = append(problems, p.problem(b.line+1+l.first, "%s", bad))
					}
				}
			}
		}
	}
	return problems
}

func docsUnknownFlags(words []string, help map[string]map[string]bool) []string {
	var bad []string
	for i, word := range words {
		if !docsIsKyn(word) {
			continue
		}
		rest := words[i+1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			rest = rest[1:] // flags of the root command
		}
		if len(rest) == 0 || help[rest[0]] == nil {
			continue
		}
		command := rest[0]
		for _, flag := range rest[1:] {
			if flag == "--" {
				break
			}
			if len(flag) < 2 || flag[0] != '-' {
				continue
			}
			name, _, _ := strings.Cut(flag, "=")
			if !strings.HasPrefix(name, "--") {
				name = name[:2] // -ojson and -o=json are -o
			}
			if !help[command][name] {
				bad = append(bad, fmt.Sprintf("kyn %s has no flag %s", command, name))
			}
		}
	}
	return bad
}

// --- Piped input --------------------------------------------------------

// docsProducer returns the recipe's "set" line and git line.
func docsProducer(t *testing.T) (string, string) {
	t.Helper()
	lines := strings.Split(recipeFromSpec(t), "\n")
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "set ") || !strings.HasSuffix(lines[1], "|") {
		t.Fatalf("%s: the recipe is not \"set ...\", \"git ... |\", consumer: %q", recipeSpec, lines)
	}
	return lines[0], lines[1]
}

// checkPipedInput rejects --name-only in code, and any pipe from git into kyn
// that does not start with the recipe's producer lines.
func checkPipedInput(p *docsPage, setLine, gitLine string) []docsProblem {
	var problems []docsProblem
	for _, b := range p.blocks {
		for i, line := range b.lines {
			if strings.Contains(line, "--name-only") {
				problems = append(problems, p.problem(b.line+1+i,
					"--name-only loses deletion protection; use --name-status (02-semantics.md section 6)"))
			}
		}
		for _, l := range docsLogicalLines(b.lines) {
			if !docsPipesGit(l.text) {
				continue
			}
			git := l.first
			for git < l.last && !slices.Contains(strings.Fields(b.lines[git]), "git") {
				git++
			}
			indentOf := func(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }
			if git > 0 && strings.TrimSpace(b.lines[git]) == gitLine && strings.TrimSpace(b.lines[git-1]) == setLine &&
				indentOf(b.lines[git]) == indentOf(b.lines[git-1]) {
				continue
			}
			problems = append(problems, p.problem(b.line+1+git,
				"git is piped into kyn without the producer lines of 02-semantics.md section 6; want exactly\n%s\n%s",
				setLine, gitLine))
		}
	}
	return problems
}

var docsSubstitution = regexp.MustCompile(`(<\(|\$\()\s*git\s`)

// docsPipesGit reports whether a command line hands git's output to kyn check
// or explain.
func docsPipesGit(line string) bool {
	for _, pipeline := range docsPipelines(line) {
		git := false
		for _, words := range pipeline {
			if git && docsReadsPaths(words) {
				return true
			}
			git = git || slices.ContainsFunc(words, func(w string) bool { return path.Base(w) == "git" })
		}
	}
	// kyn check --files "$(git ...)" and kyn check --stdin < <(git ...)
	return docsSubstitution.MatchString(line) && docsReadsPaths(strings.Fields(docsQuotes.Replace(line)))
}

// docsReadsPaths reports whether words run kyn check or explain.
func docsReadsPaths(words []string) bool {
	kyn := slices.IndexFunc(words, docsIsKyn)
	return kyn >= 0 && slices.ContainsFunc(words[kyn+1:], func(w string) bool { return w == "check" || w == "explain" })
}

// --- Vocabulary ---------------------------------------------------------

var (
	// URLs, and the CSS property, are not prose about kyn.
	docsNotProse   = regexp.MustCompile("https?://[^\\s<>()\"'`]+|font-family")
	docsVocabulary = []struct {
		what string
		re   *regexp.Regexp // group 1, if any, is the word
	}{
		{"v2 word", regexp.MustCompile(`(?i)\b(family|families|kin)\b`)},
		{"v2 config version", regexp.MustCompile(`(?:^|[^\w-])(version:[ \t]*["']?[12])(?:$|[^\w.]|\.(?:$|\D))`)},
		{"removed command", regexp.MustCompile(`(?i)(config\s+migrate)`)},
		{"v2 field name", regexp.MustCompile(
			`(changedAny|changedStatusAny|kinExists|kinMissing|kinChanged|kinUnchanged|stripSuffixes|familyId|expectedFiles)`)},
		{"v2 template variable", regexp.MustCompile(`(?:^|[^$])(\{(?:base|ext|file)\})`)},
	}
)

// checkVocabulary rejects the words of the v2 format outside URLs.
func checkVocabulary(p *docsPage) []docsProblem {
	if slices.Contains(docsVocabularyExempt, p.name) {
		return nil
	}
	var problems []docsProblem
	for _, view := range p.text {
		for i, line := range view {
			line = docsNotProse.ReplaceAllString(line, " ")
			for _, v := range docsVocabulary {
				m := v.re.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				found := p.problem(i+1, "%s %q; v3 says rule, source, related file, instance, set aside", v.what, m[1])
				if !slices.Contains(problems, found) {
					problems = append(problems, found)
				}
			}
		}
	}
	return problems
}

// --- Version pins -------------------------------------------------------

// docsPins are the ways a page names one release to install or run.
var docsPins = []*regexp.Regexp{
	regexp.MustCompile(`\bkyn[@=]v?(\d+\.\d+\.\d+)`),
	regexp.MustCompile(`\bkyn[_-]v?(\d+\.\d+\.\d+)`),
	regexp.MustCompile(`ghcr\.io/[\w.-]+/kyn:v?(\d+\.\d+\.\d+)`),
	regexp.MustCompile(`releases/download/v?(\d+\.\d+\.\d+)`),
	regexp.MustCompile(`\bVERSION=["']?v?(\d+\.\d+\.\d+)`),
	regexp.MustCompile(`DylanSteele\.Kyn\b.*--version[ =]v?(\d+\.\d+\.\d+)`),
}

// docsRelease is extra.release.version of mkdocs.yml, without its v.
func docsRelease(t *testing.T) string {
	t.Helper()
	var config struct {
		Extra struct {
			Release struct {
				Version string `yaml:"version"`
			} `yaml:"release"`
		} `yaml:"extra"`
	}
	if err := yaml.Unmarshal([]byte(docsRead(t, "mkdocs.yml")), &config); err != nil {
		t.Fatalf("parse mkdocs.yml: %v", err)
	}
	version := strings.TrimPrefix(config.Extra.Release.Version, "v")
	if version == "" {
		t.Fatal("mkdocs.yml has no extra.release.version")
	}
	return version
}

// checkVersionPins requires every pinned kyn version to be release.
func checkVersionPins(p *docsPage, release string) []docsProblem {
	if slices.Contains(docsPinsExempt, p.name) || strings.HasPrefix(p.name, docsPinsExemptDir) {
		return nil
	}
	var problems []docsProblem
	for _, view := range p.text {
		for i, line := range view {
			for _, pin := range docsPins {
				for _, m := range pin.FindAllStringSubmatch(line, -1) {
					if m[1] == release {
						continue
					}
					found := p.problem(i+1, "pins kyn %s, but extra.release.version in mkdocs.yml is v%s (%q)", m[1], release, m[0])
					if !slices.Contains(problems, found) {
						problems = append(problems, found)
					}
				}
			}
		}
	}
	return problems
}

// --- Tests over the live pages ------------------------------------------

func TestDocsFences(t *testing.T) { docsCheckAll(t, checkFences) }

func TestDocsConfigsLoad(t *testing.T) {
	loaded := 0
	for _, p := range docsCheckedPages(t) {
		for _, b := range p.blocks {
			if docsIsConfig(b) {
				loaded++
			}
		}
		docsReport(t, checkConfigs(t, p))
	}
	t.Logf("%d complete configs", loaded)
}

func TestDocsExamplesRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the marked blocks are bash scripts")
	}
	for _, p := range docsCheckedPages(t) {
		r := newDocsRunner(t, p)
		for _, i := range r.marked() {
			b := p.blocks[i]
			t.Run(fmt.Sprintf("%s:%d %s", p.name, b.line, b.marker), func(t *testing.T) {
				docsReport(t, r.run(t, i))
			})
		}
	}
}

func TestDocsOutputIsRun(t *testing.T) { docsCheckAll(t, checkOutputIsRun) }

func TestDocsFlagsExist(t *testing.T) {
	help := docsHelpFlags(t)
	docsCheckAll(t, func(p *docsPage) []docsProblem { return checkFlags(p, help) })
}

func TestDocsVocabulary(t *testing.T) { docsCheckAll(t, checkVocabulary) }

func TestDocsPipedInput(t *testing.T) {
	setLine, gitLine := docsProducer(t)
	docsCheckAll(t, func(p *docsPage) []docsProblem { return checkPipedInput(p, setLine, gitLine) })
}

func TestDocsVersionPins(t *testing.T) {
	release := docsRelease(t)
	docsCheckAll(t, func(p *docsPage) []docsProblem { return checkVersionPins(p, release) })
}

// TestDocsPending: docsPending names live files that still fail a check.
func TestDocsPending(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the marked blocks are bash scripts")
	}
	if !slices.IsSorted(docsPending) || len(slices.Compact(slices.Clone(docsPending))) != len(docsPending) {
		t.Errorf("docsPending is not sorted and unique")
	}
	live := docsLiveNames(t)
	help := docsHelpFlags(t)
	setLine, gitLine := docsProducer(t)
	release := docsRelease(t)
	for _, name := range docsPending {
		if !slices.Contains(live, name) {
			t.Errorf("docsPending: %s is not a live file; remove it", name)
			continue
		}
		p := docsLoadPage(t, name)
		var failing []string
		for _, check := range []struct {
			name     string
			problems []docsProblem
		}{
			{"fences", checkFences(p)},
			{"configs", checkConfigs(t, p)},
			{"examples", checkExamples(t, p)},
			{"output", checkOutputIsRun(p)},
			{"flags", checkFlags(p, help)},
			{"vocabulary", checkVocabulary(p)},
			{"piped-input", checkPipedInput(p, setLine, gitLine)},
			{"version-pins", checkVersionPins(p, release)},
		} {
			if len(check.problems) > 0 {
				failing = append(failing, fmt.Sprintf("%s (%d)", check.name, len(check.problems)))
			}
		}
		if len(failing) == 0 {
			t.Errorf("%s passes every check: remove it from docsPending in e2e/docs_test.go", name)
			continue
		}
		t.Logf("%s fails: %s", name, strings.Join(failing, ", "))
	}
}

// --- Tests of the checkers ----------------------------------------------

// docsCase is inline Markdown and what a checker reports for it: one entry per
// problem, "line: substring". No entries means the page passes.
type docsCase struct {
	name     string
	markdown string
	want     []string
}

func docsRunCases(t *testing.T, cases []docsCase, check func(*testing.T, *docsPage) []docsProblem) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := check(t, docsParseMarkdown("page.md", tc.markdown))
			ok := len(got) == len(tc.want)
			for i := 0; ok && i < len(got); i++ {
				line, substring, _ := strings.Cut(tc.want[i], ": ")
				ok = strconv.Itoa(got[i].line) == line && strings.Contains(got[i].msg, substring)
			}
			if !ok {
				t.Errorf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

// docsFence is a top-level fence: the opening line has number 1.
func docsFence(info string, lines ...string) string {
	return "```" + info + "\n" + strings.Join(lines, "\n") + "\n```\n"
}

func TestDocsParser(t *testing.T) {
	cases := []struct {
		name     string
		markdown string
		want     []string // "line lang content"
	}{
		{"plain", "a\n```bash\nx\n```\n", []string{"2 bash x\n"}},
		{"tildes", "~~~yaml\n```\n~~~\n", []string{"1 yaml ```\n"}},
		{"CRLF", "```bash\r\nx\r\ny\r\n```\r\n", []string{"1 bash x\ny\n"}},
		{"in a list", "1. Run:\n\n   ```bash\n   x\n     y\n   ```\n", []string{"3 bash x\n  y\n"}},
		{"on the list marker", "- ```bash\n  x\n  ```\n", []string{"1 bash x\n"}},
		{"in an admonition", "!!! note\n    ```yaml\n    a: 1\n\n    b: 2\n    ```\n", []string{"2 yaml a: 1\n\nb: 2\n"}},
		{"in a tab", "=== \"Go\"\n\n    ~~~ sh\n    x\n    ~~~\n", []string{"3 sh x\n"}},
		{"in a block quote", "> ```bash\n> x\n> ```\n", []string{"1 bash x\n"}},
		{"title", "```yaml title=\"kyn.config.yaml\"\nx\n```\n", []string{"1 yaml x\n"}},
		{"attribute list", "``` { title=\"a.b\" .yaml .copy }\nx\n```\n", []string{"1 yaml x\n"}},
		{"braces", "```bash{.x}\nx\n```\n```{.text}\ny\n```\n", []string{"1 bash x\n", "4 text y\n"}},
		{"a longer fence holds a shorter", "````md\n```bash\nx\n```\n````\n", []string{"1 md ```bash\nx\n```\n"}},
		{"inline code is not a fence", "```a``` b\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := docsParseMarkdown("page.md", tc.markdown)
			var got []string
			for _, b := range p.blocks {
				got = append(got, fmt.Sprintf("%d %s %s", b.line, b.lang, b.content()))
			}
			if !slices.Equal(got, tc.want) || len(p.problems) != 0 {
				t.Errorf("blocks = %q, want %q; problems = %q", got, tc.want, p.problems)
			}
		})
	}
}

func TestDocsFencesChecker(t *testing.T) {
	bash := docsFence("bash", "x")
	cases := []docsCase{
		{name: "a marker above its block", markdown: "<!-- kyn-run: session=a -->\n" + bash},
		{name: "a marker in a list", markdown: "- a\n\n    <!-- kyn-run: project=go-api exit=1 -->\n    ```bash\n    x\n    ```\n"},
		{name: "a marker quoted in prose", markdown: "Write `<!-- kyn-run: ... -->` above.\n"},
		{name: "a marker shown in a fence", markdown: "````md\n<!-- kyn-run: nonsense -->\n````\n"},
		{name: "unclosed", markdown: "a\n```bash\nx\n", want: []string{"2: never closed"}},
		{
			name: "one fence swallows another", markdown: "```bash\nx\n```bash\ny\n```\n",
			want: []string{"3: opens inside the fence of line 1"},
		},
		{name: "dedented", markdown: "- a\n\n    ```bash\nx\n    ```\n", want: []string{"4: indented less"}},
		{name: "a blank line after the marker", markdown: "<!-- kyn-run: session=a -->\n\n" + bash, want: []string{"1: not on the line directly above"}},
		{name: "a marker at the end", markdown: "<!-- kyn-run: session=a -->", want: []string{"1: not on the line directly above"}},
		{name: "above sh", markdown: "<!-- kyn-run: session=a -->\n" + docsFence("sh", "x"), want: []string{"1: must be above a bash block"}},
		{name: "misspelled", markdown: "<!-- kyn_run: session=a -->\n" + bash, want: []string{"1: bad kyn-run marker"}},
		{name: "after text", markdown: "Run: <!-- kyn-run: session=a -->\n" + bash, want: []string{"1: whole line"}},
		{name: "no source", markdown: "<!-- kyn-run: exit=1 -->\n" + bash, want: []string{"1: exactly one of"}},
		{name: "two sources", markdown: "<!-- kyn-run: session=a project=b -->\n" + bash, want: []string{"1: exactly one of"}},
		{name: "unknown attribute", markdown: "<!-- kyn-run: session=a exti=1 -->\n" + bash, want: []string{"1: unknown attribute"}},
		{name: "bad exit", markdown: "<!-- kyn-run: session=a exit=one -->\n" + bash, want: []string{"1: not an exit code"}},
		{name: "unquoted list", markdown: "<!-- kyn-run: files=a b -->\n" + bash, want: []string{"1: cannot read"}},
		{name: "path outside", markdown: "<!-- kyn-run: files=\"../a\" -->\n" + bash, want: []string{"1: not a clean relative path"}},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkFences(p) })
}

const docsTestConfig = `version: 3
rules:
  go-test:
    match: "src/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
`

func TestDocsConfigsChecker(t *testing.T) {
	config := func(yaml string) string { return "```yaml\n" + yaml + "```\n" }
	cases := []docsCase{
		{name: "loads", markdown: config(docsTestConfig)},
		{name: "a fragment", markdown: config("rules:\n  nonsense: 1\n")},
		{name: "unknown field", markdown: config(docsTestConfig + "    nonsense: 1\n"), want: []string{"8: does not load"}},
		{name: "in an admonition", markdown: "!!! note\n    ```yaml\n    version: 3\n    nonsense: 1\n    ```\n", want: []string{"4: does not load"}},
		{name: "version not first", markdown: config("# a comment\n" + docsTestConfig), want: []string{"3: must be the first line"}},
	}
	docsRunCases(t, cases, checkConfigs)
}

func TestDocsExamplesChecker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the marked blocks are bash scripts")
	}
	config := "```yaml\n" + docsTestConfig + "```\n" // lines 1 to 8
	marked := func(attrs string, lines ...string) string {
		return "<!-- kyn-run: " + attrs + " -->\n" + docsFence("bash", lines...)
	}
	check := "kyn check --files src/a.go"
	report := func(lines ...string) string { return docsFence("text", lines...) }
	t.Setenv("KYN_BASE_REF", "nonsense") // blocks must not see it
	cases := []docsCase{
		{
			name: "files and whole output",
			markdown: config + marked(`files="src/a.go src/a_test.go"`, `kyn check --files ""`) +
				report("PASS (nothing matched)",
					"Rules: 0 evaluated, 0 passed, 0 failed, 0 info; Skipped: 0",
					"Without instances: go-test",
					"Input: paths (no removal information)"),
		},
		{
			name: "wrong output", markdown: config + marked(`files="src/a.go" exit=1`, check) + report("PASS"),
			want: []string{`14: the page has "PASS\n", kyn printed "FAIL\n"`},
		},
		{
			name: "an excerpt", markdown: config + marked(`files="src/a.go" exit=1`, check) + report("FAIL"),
			want: []string{"15: the page has nothing more"},
		},
		{name: "exit", markdown: config + marked(`files="src/a.go"`, check), want: []string{"10: exited 1, want 0"}},
		{name: "a failing line is not hidden", markdown: marked("session=a", "false", "true"), want: []string{"2: exited 1"}},
		{
			name: "a session keeps its files", markdown: marked("session=a", "mkdir d", "echo x > d/f") +
				marked("session=a", "cat d/f", "git init -q -b main", "git add d", "git commit -qm x") + report("x"),
		},
		{
			name: "sessions are separate", markdown: marked("session=a", "touch f") + marked("session=b", "cat f"),
			want: []string{"6: exited 1"},
		},
		{
			name:     "a session stops at its first failure",
			markdown: marked("session=a", "false") + marked("session=a", "true"),
			want:     []string{"2: exited 1", `6: not run: session "a" already failed at line 2`},
		},
		{name: "a project", markdown: marked("project=go-api", "cat go.mod >/dev/null", "test -f kyn.config.yaml")},
		{name: "no such project", markdown: marked("project=nonesuch", "true"), want: []string{"1: no e2e/projects/nonesuch"}},
		{name: "no config above", markdown: marked(`files="a"`, "true") + config, want: []string{"1: needs a complete config"}},
	}
	docsRunCases(t, cases, checkExamples)
}

func TestDocsOutputChecker(t *testing.T) {
	marked := "<!-- kyn-run: session=a -->\n" + docsFence("bash", "kyn check") // lines 1 to 4
	cases := []docsCase{
		{name: "after a marked block", markdown: marked + "Then:\n\n" + docsFence("text", "NON-BLOCKING", "x")},
		{name: "not output", markdown: docsFence("text", "PASSWORD")},
		{name: "unmarked", markdown: docsFence("bash", "kyn check") + docsFence("text", "PASS"), want: []string{"4: nothing runs"}},
		{name: "alone", markdown: docsFence("text", "", "FAIL"), want: []string{"1: nothing runs"}},
		{name: "not a text block", markdown: marked + docsFence("", "PASS (nothing matched)"), want: []string{"5: nothing runs"}},
		{
			name: "a second block", markdown: marked + docsFence("text", "PASS") + docsFence("text", "FAIL"),
			want: []string{"8: nothing runs"},
		},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkOutputIsRun(p) })
}

func TestDocsFlagsChecker(t *testing.T) {
	help := docsHelpFlags(t)
	for command, flags := range map[string][]string{
		"check": {"--stdin", "--name-status", "-c", "-f", "-o"}, "explain": {"--base"}, "init": {"--preset"},
	} {
		for _, f := range flags {
			if !help[command][f] {
				t.Fatalf("kyn %s --help: %s not found", command, f)
			}
		}
	}
	image := "ghcr.io/dills122/kyn:0.1.3"
	cases := []docsCase{
		{name: "real flags", markdown: docsFence("bash", `kyn check -c x.yaml --files="" -ojson > out.json 2>&1`, "kyn init --preset api")},
		{name: "another command's flags", markdown: docsFence("bash", "docker run --rm "+image+" --version", "git diff --stat && kyn --version")},
		{name: "outside a fence", markdown: "Never `kyn check --nonsense`.\n"},
		{name: "unknown", markdown: docsFence("bash", "kyn check --nonsense"), want: []string{"2: kyn check has no flag --nonsense"}},
		{name: "explain lacks a check flag", markdown: docsFence("sh", "./bin/kyn explain --show-passes"), want: []string{"2: --show-passes"}},
		{name: "short", markdown: docsFence("bash", "kyn init -f"), want: []string{"2: kyn init has no flag -f"}},
		{
			name: "continued after an image", markdown: docsFence("bash", "docker run --rm -i \\", "  "+image+" \\", "  check --stdin --nonsense"),
			want: []string{"2: --nonsense"},
		},
		{name: "a YAML step", markdown: docsFence("yaml", `- run: "kyn check --nonsense"`), want: []string{"2: --nonsense"}},
		{
			name: "a folded YAML step", markdown: docsFence("yaml", "run: >", "  kyn check", "  --nonsense"),
			want: []string{"2: --nonsense"},
		},
		{name: "after a placeholder", markdown: docsFence("bash", "kyn check --cwd <dir> --nonsense"), want: []string{"2: --nonsense"}},
		{name: "after a prompt", markdown: docsFence("", "> kyn check --nonsense"), want: []string{"2: --nonsense"}},
		{name: "a commented command", markdown: docsFence("bash", "# kyn check --nonsense"), want: []string{"2: --nonsense"}},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkFlags(p, help) })

	page := docsParseHTML("x.html", "<p><code>kyn\n</code></p>\n<pre><span>$</span> <span>kyn check</span> \\\n    --nonsense</pre>\n")
	if got := checkFlags(page, help); len(got) != 1 || got[0].line != 3 {
		t.Errorf("HTML: problems = %q, want one at line 3", got)
	}
}

func TestDocsPipedInputChecker(t *testing.T) {
	setLine, gitLine := docsProducer(t)
	consumer := "  kyn check --stdin --name-status"
	container := "  docker run -i ghcr.io/dills122/kyn:0.1.3 check --stdin --name-status"
	cases := []docsCase{
		{name: "the recipe", markdown: docsFence("bash", setLine, gitLine, consumer)},
		{name: "the producer in a YAML step", markdown: docsFence("yaml", "run: |", "  "+setLine, "  "+gitLine, "  "+container)},
		{name: "not git", markdown: docsFence("bash", "your-detector | kyn check --stdin", "git diff | wc -l", "kyn check || git status")},
		{name: "not a check", markdown: docsFence("bash", `go build -ldflags "-X v=$(git describe)" ./cmd/kyn`, "git log | grep kyn")},
		{name: "name-only", markdown: docsFence("sh", "git diff --name-only | wc -l"), want: []string{"2: --name-only"}},
		{name: "no pipefail", markdown: docsFence("bash", gitLine, consumer), want: []string{"2: without the producer lines"}},
		{
			name: "another range", markdown: docsFence("sh", setLine, strings.Replace(gitLine, "origin/main", "main", 1), consumer),
			want: []string{"3: without the producer lines"},
		},
		{
			name: "a YAML one-liner", markdown: docsFence("yaml", "run: git diff --name-status main | kyn check --stdin --name-status"),
			want: []string{"2: without the producer lines"},
		},
		{
			name: "straight after a YAML block mark", markdown: docsFence("yaml", "run: |", "  "+gitLine, "  "+consumer),
			want: []string{"3: without the producer lines"},
		},
		{
			name: "into an image", markdown: docsFence("sh", "git ls-files \\", "  | docker run -i ghcr.io/dills122/kyn:0.1.3 check --stdin"),
			want: []string{"2: without the producer lines"},
		},
		{
			name: "a substitution", markdown: docsFence("bash", `kyn check --files "$(git diff main | tr '\n' ,)"`),
			want: []string{"2: without the producer lines"},
		},
		{
			name: "a second, wrong pipe", markdown: docsFence("bash", setLine, gitLine, consumer, "git diff | kyn check --stdin"),
			want: []string{"5: without the producer lines"},
		},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkPipedInput(p, setLine, gitLine) })
}

func TestDocsVocabularyChecker(t *testing.T) {
	cases := []docsCase{
		{name: "v3 words", markdown: "A kyn rule; akin. class=\"kyn-pair__kin\" go-version: \"1.27.x\" version: 3 ${file} {name}\n"},
		{name: "a URL or CSS", markdown: "See <https://example.com/kin/families?version:2> now. font-family: x\n"},
		{
			name:     "each term",
			markdown: "Families\nits kin.\nversion: 2\nkyn config migrate\nchangedAny: [x]\n`{dir}/{base}.go`\nversion: \"1\"\n",
			want: []string{
				`1: "Families"`, `2: "kin"`, `3: "version: 2"`, `4: "config migrate"`, `5: "changedAny"`,
				`6: "{base}"`, `7: "version: \"1"`,
			},
		},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkVocabulary(p) })

	page := docsParseHTML("x.html", "<pre><span>version</span><span>:</span> <span>2</span></pre>\n")
	if got := checkVocabulary(page); len(got) != 1 {
		t.Errorf("HTML: problems = %q, want one", got)
	}
	for _, name := range docsVocabularyExempt {
		if got := checkVocabulary(docsParseMarkdown(name, "kin\n")); got != nil {
			t.Errorf("%s: problems = %q, want none", name, got)
		}
	}
}

func TestDocsVersionPinsChecker(t *testing.T) {
	old := strings.Join([]string{
		"go install github.com/dills122/kyn/cmd/kyn@v0.1.3",
		"docker pull ghcr.io/dills122/kyn:0.1.3-amd64",
		"curl -LO https://github.com/dills122/kyn/releases/download/v0.1.3/checksums.txt",
		"ARCHIVE=kyn_0.1.3_linux_amd64.tar.gz",
		"VERSION=0.1.3",
		"winget install --id DylanSteele.Kyn --version 0.1.3",
	}, "\n")
	cases := []docsCase{
		{name: "current", markdown: strings.ReplaceAll(old, "0.1.3", "0.2.0")},
		{name: "not pins", markdown: "Kyn v0.1.3 reads version 2. [notes](releases/v0.1.3.md) goreleaser v2.17.1 kyn@latest\n"},
		{name: "old", markdown: old, want: []string{"1: 0.1.3", "2: 0.1.3", "3: 0.1.3", "4: 0.1.3", "5: 0.1.3", "6: 0.1.3"}},
	}
	docsRunCases(t, cases, func(_ *testing.T, p *docsPage) []docsProblem { return checkVersionPins(p, "0.2.0") })
	for _, name := range []string{"docs/site/upgrade.md", "docs/site/releases/v0.2.0.md"} {
		if got := checkVersionPins(docsParseMarkdown(name, old), "0.2.0"); got != nil {
			t.Errorf("%s: problems = %q, want none", name, got)
		}
	}
}

func TestDocsReleaseNotesParser(t *testing.T) {
	p, err := docsParseReleaseNotes("r.yml", "release:\n  header: |\n    ## x\n\n    kin\n  footer: |\n    y\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := checkVocabulary(p); len(got) != 1 || got[0].line != 5 {
		t.Errorf("problems = %q, want one at line 5", got)
	}
	if _, err := docsParseReleaseNotes("r.yml", "release:\n  header: |\n    x\n"); err == nil {
		t.Error("a config without a footer parsed")
	}
}
