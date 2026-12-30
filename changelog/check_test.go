package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const base = `# Changelog

## [Unreleased]

## [1.1.0] — 2026-12-01

### Added

- A thing (#5).

## [1.0.0] — first release

### New API

- Everything.

## [0.1.x and earlier]
`

func with(unreleased string) string {
	return strings.Replace(base, "## [Unreleased]\n", "## [Unreleased]\n\n"+unreleased+"\n", 1)
}

func TestCheck(t *testing.T) {
	t.Parallel()
	code := []file{{"main.go", "a", "b"}}
	bump := file{"package.json", "{\n  \"version\": \"1.1.0\",\n  \"x\": \"2\"\n}", "{\n  \"version\": \"1.1.1\",\n  \"x\": \"2\"\n}"}
	prepared := strings.Replace(base, "## [1.1.0]", "## [1.1.1] — 2026-12-30\n\n### Fixed\n\n- A bug (#9).\n\n## [1.1.0]", 1)
	pr := pull{number: 9, title: "Do a thing", author: "someone", branch: "work"}
	edit := func(f func(*pull)) pull { p := pr; f(&p); return p }
	labelled := edit(func(p *pull) { p.labels = []string{"no-changelog"} })

	for name, tc := range map[string]struct {
		pr            pull
		files         []file
		before, after string
		want          string // "" for a changelog in order
	}{
		"a line of its own":              {pr, code, base, with("### Fixed\n\n- A bug,\n  wrapped (#9)."), ""},
		"no line":                        {pr, code, base, base, "ending in (#9)"},
		"a dependency update":            {pr, []file{{"package-lock.json", "a", "b"}}, base, base, "(package-lock.json)"},
		"no line, labelled":              {labelled, code, base, base, ""},
		"tests and CI need none":         {pr, []file{{".github/workflows/pr.yml", "", "b"}, {"cmd/a_test.go", "", "b"}}, base, base, ""},
		"cited by a line already there":  {pr, code, with("### Fixed\n\n- A bug (#9)."), with("### Fixed\n\n- A bug (#9)."), ""},
		"another pull request's line":    {pr, code, with("### Fixed\n\n- A bug (#90)."), with("### Fixed\n\n- A bug (#90)."), "adds no changelog line"},
		"the bot's fixes":                {edit(func(p *pull) { p.author, p.branch = botLogin, "grumpy/x" }), code, base, base, ""},
		"the bot's branch name, not it":  {edit(func(p *pull) { p.branch = "grumpy/x" }), code, base, base, "adds no changelog line"},
		"feat: without Added":            {edit(func(p *pull) { p.title = "feat: x" }), code, base, with("### Fixed\n\n- A bug (#9)."), "says feat:"},
		"Added without feat:":            {edit(func(p *pull) { p.title = "fix(x): y" }), code, base, with("### Added\n\n- X (#9)."), "says fix"},
		"a command is no title type":     {edit(func(p *pull) { p.title = "files: y" }), code, base, with("### Added\n\n- X (#9)."), ""},
		"unknown section":                {pr, code, base, with("### New\n\n- X (#9)."), `"### New" is not one of`},
		"no section":                     {pr, code, base, with("- X (#9)."), "items under no section"},
		"prose":                          {pr, code, base, with("### Fixed\n\nA bug (#9)."), `"A bug (#9)." is not a`},
		"unindented continuation":        {pr, code, base, with("### Fixed\n\n- A bug\nwrapped (#9)."), `"wrapped (#9)." is not a`},
		"no brackets":                    {labelled, nil, base, strings.Replace(base, "[1.1.0]", "1.1.0", 1), "is not a \"## [X.Y.Z]\""},
		"no [Unreleased]":                {labelled, nil, base, strings.Replace(base, "## [Unreleased]\n", "", 1), "there is no \"## [Unreleased]\""},
		"no changelog":                   {pr, nil, base, "", "there is no CHANGELOG.md"},
		"a line in a released entry":     {pr, code, base, strings.Replace(base, "- A thing (#5).", "- A thing (#5).\n- X (#9).", 1), "1.1.0 changed"},
		"a released entry removed":       {pr, nil, base, strings.Replace(base, "## [1.0.0] — first release", "", 1), "1.0.0, which is already released, is gone"},
		"history corrected on purpose":   {labelled, nil, base, strings.Replace(base, "Everything", "All", 1), ""},
		"a release":                      {pr, []file{bump}, with("### Fixed\n\n- A bug (#9)."), prepared, ""},
		"a release with [Unreleased]":    {pr, []file{bump}, base, strings.Replace(prepared, "## [Unreleased]", "## [Unreleased]\n\n### Fixed\n\n- Y (#8).", 1), "while 1.1.1 is prepared"},
		"a release and its README":       {pr, []file{bump, {"README.md", "version 1.1.0", "version 1.1.1"}}, with("### Fixed\n\n- A bug (#8)."), strings.Replace(prepared, "#9", "#8", 1), "(README.md)"},
		"a nameless heading":             {pr, []file{bump}, with("### Fixed\n\n- A bug (#9)."), strings.Replace(prepared, "- A bug (#9).", "- A bug (#9).\n\n###  ", 1), "heading with no name"},
		"a CRLF changelog":               {pr, code, strings.ReplaceAll(base, "\n", "\r\n"), strings.ReplaceAll(with("### Fixed\n\n- A bug (#9)."), "\n", "\r\n"), ""},
		"a link reference in Unreleased": {pr, nil, "", "## [Unreleased]\n\n[Unreleased]: https://example.com\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := strings.Join(check(tc.pr, tc.files, tc.before, tc.after, "v1.1.0"), "\n")
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestVersionOnly(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		before, after string
		want          bool
	}{
		"the version":           {"[package]\nversion = \"1.1.0\"\n", "[package]\nversion = \"1.1.1\"\n", true},
		"and a dependency":      {"version = \"1.1.0\"\nserde = \"1\"\n", "version = \"1.1.1\"\nserde = \"2\"\n", false},
		"another version":       {"version = \"1.1.0\"\n", "version = \"3.0.0\"\n", false},
		"a dependency the same": {"\"left-pad\": \"1.1.0\"\n", "\"left-pad\": \"1.1.1\"\n", false},
	} {
		if got := versionOnly(file{"Cargo.toml", tc.before, tc.after}, "1.1.0", "1.1.1"); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git("init", "-q")
	write(changelogFile, base)
	write("naïve file.go", "a")
	git("add", ".")
	git("commit", "-qm", "one")
	git("tag", "v1.1.0")
	write("naïve file.go", "b")
	git("commit", "-qam", "two")

	pr := filepath.Join(t.TempDir(), "pr.json")
	for labels, want := range map[string]int{`[]`: 1, `[{"name":"no-changelog"}]`: 0} {
		if err := os.WriteFile(pr, []byte(`{"number":9,"title":"x","user":{"login":"a"},"head":{"ref":"b"},"labels":`+labels+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := run(dir, pr)
		if err != nil || len(got) != want {
			t.Errorf("labels %s: got %q, %v", labels, got, err)
		}
	}
	if got := escape("a\n::error::b%"); got != "a%0A::error::b%25" {
		t.Errorf("escape: %q", got)
	}
}
