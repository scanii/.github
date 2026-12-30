package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	changelogFile = "CHANGELOG.md"
	exemptLabel   = "no-changelog"
	botLogin      = "uvasoftware-grumpy[bot]"
	botBranch     = "grumpy/"
)

// file is one path a pull request changes. before and after are its contents, "" where it does not
// exist; only a version file's are read.
type file struct {
	path, before, after string
}

type pull struct {
	number int
	title  string
	author string
	branch string
	labels []string
}

// noShip are the paths that reach no user. A README is not one: package registries show it.
// Copied from uvasoftware/grumpy src/release/lane.go (DefaultNoShip), like match below.
var noShip = []string{
	".github/**", "tools/**", "test/**", "tests/**", "spec/**", "src/test/**", "testdata/**", "**/testdata/**",
	"*.Tests/**", "**/*_test.go", "**/test_*.py", "**/*.test.ts", "**/*.spec.ts", "**/*_spec.rb",
	".gitignore", ".editorconfig", ".golangci.yml", ".golangci.yaml", "Makefile",
	"eslint.config.*", "jest.config.*", "AGENTS.md", "CLAUDE.md",
}

func match(pattern, p string) bool {
	switch {
	case strings.HasPrefix(pattern, "**/") && strings.HasSuffix(pattern, "/**"):
		dir := strings.TrimSuffix(strings.TrimPrefix(pattern, "**/"), "/**")
		segs := strings.Split(p, "/")
		return slices.ContainsFunc(segs[:len(segs)-1], func(d string) bool { ok, _ := path.Match(dir, d); return ok })
	case strings.HasSuffix(pattern, "/**"):
		dir := strings.TrimSuffix(pattern, "/**")
		segs, ps := strings.Count(dir, "/")+1, strings.Split(p, "/")
		if len(ps) <= segs {
			return false
		}
		ok, _ := path.Match(dir, strings.Join(ps[:segs], "/"))
		return ok
	case strings.HasPrefix(pattern, "**/"):
		ok, _ := path.Match(pattern[3:], path.Base(p))
		return ok
	default:
		ok, _ := path.Match(pattern, p)
		return ok
	}
}

func ships(p string) bool {
	return p != changelogFile && !slices.ContainsFunc(noShip, func(pat string) bool { return match(pat, p) })
}

var versionWord = regexp.MustCompile(`(?i)version`)

// versionFile says whether a path is one the release reads a repository's version from. A README's
// install snippet is not: a change to it ships.
func versionFile(p string) bool {
	switch base := path.Base(p); base {
	case "package.json", "package-lock.json", "pyproject.toml", "Cargo.toml", "version.rb", "_version.py", "ScaniiClient.php":
		return true
	default:
		return strings.HasSuffix(base, ".csproj")
	}
}

// versionOnly says whether a file changed only in its version line moving from one release to the
// next, as in a pull request that prepares a release. That ships nothing by itself.
func versionOnly(f file, from, to string) bool {
	if !versionFile(f.path) || from == "" || to == "" || f.before == "" {
		return false
	}
	a, b := strings.Split(f.before, "\n"), strings.Split(f.after, "\n")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && (!versionWord.MatchString(a[i]) || strings.Replace(a[i], from, to, 1) != b[i]) {
			return false
		}
	}
	return true
}

var (
	conventionalTitle = regexp.MustCompile(`^([a-z]+)(?:\([^)]*\))?!?: `)
	conventionalTypes = []string{"build", "chore", "ci", "docs", "feat", "fix", "perf", "refactor", "revert", "style", "test"}
)

func titleType(title string) string {
	if m := conventionalTitle.FindStringSubmatch(title); m != nil && slices.Contains(conventionalTypes, m[1]) {
		return m[1]
	}
	return ""
}

func cites(item string, pr int) bool {
	return regexp.MustCompile(fmt.Sprintf(`#%d(?:\D|$)`, pr)).MatchString(item)
}

// check says what is wrong with a pull request's changelog. Each of these would hold the next
// release after the merge.
func check(pr pull, files []file, before, after, tag string) []string {
	if after == "" {
		return []string{"there is no " + changelogFile}
	}
	was, is := parse(before), parse(after)
	problems := slices.Clone(is.problems)
	fail := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	exempt := slices.Contains(pr.labels, exemptLabel)

	prepared, released := is.split(tag)
	if len(prepared) > 1 {
		fail("%s and %s are both newer than %s, and only one can be released next: merge them into one entry", prepared[0].version, prepared[1].version, tag)
	}
	for _, e := range prepared {
		for section := range e.items {
			if !slices.Contains(sections, section) {
				fail("%s has items under %q: use one of ### %s", e.version, section, strings.Join(sections, ", "))
			}
		}
		if is.unreleased != nil {
			for _, items := range is.unreleased.items {
				if len(items) > 0 {
					fail("[Unreleased] has items while %s is prepared: move them into %s", e.version, e.version)
					break
				}
			}
		}
	}

	if !exempt {
		_, old := was.split(tag)
		for _, o := range old {
			i := slices.IndexFunc(released, func(b block) bool { return b.version == o.version })
			switch {
			case i < 0:
				fail("the entry for %s, which is already released, is gone", o.version)
			case is.text(released[i]) != was.text(o):
				fail("the entry for %s changed, and it is already released: new lines go under [Unreleased]. "+
					"To correct the history on purpose, label the pull request %s", o.version, exemptLabel)
			}
		}
	}

	wrote := map[string]bool{} // sections this pull request added an item to
	had := was.pending(tag)
	cited := false
	for section, items := range is.pending(tag) {
		for _, it := range items {
			wrote[section] = wrote[section] || !slices.Contains(had[section], it)
			cited = cited || cites(it, pr.number)
		}
	}
	own := slices.ContainsFunc(sections, func(s string) bool { return wrote[s] })

	from, to := strings.TrimPrefix(tag, "v"), ""
	if len(prepared) > 0 {
		to = prepared[0].version
	}
	var shipped []string
	for _, f := range files {
		if ships(f.path) && !versionOnly(f, from, to) {
			shipped = append(shipped, f.path)
		}
	}
	// The release writes the lines of the bot's dependency fixes itself.
	bot := pr.author == botLogin && strings.HasPrefix(pr.branch, botBranch)
	if len(shipped) > 0 && !own && !cited && !exempt && !bot {
		more := ""
		if len(shipped) > 1 {
			more = fmt.Sprintf(" and %d more", len(shipped)-1)
		}
		fail("this pull request changes what users get (%s%s) but adds no changelog line. Add one under [Unreleased], in one of ### %s, "+
			"ending in (#%d). If it changes nothing for users, label it %s and re-run this check",
			shipped[0], more, strings.Join(sections, ", "), pr.number, exemptLabel)
	}
	if t := titleType(pr.title); !bot {
		switch {
		case t == "feat" && own && !wrote["Added"] && !wrote["Deprecated"]:
			fail("the title says feat: but no line is under ### Added: move the line, or retitle the pull request and re-run this check")
		case t != "" && t != "feat" && wrote["Added"]:
			fail("a line is under ### Added but the title says %s: move the line, or retitle the pull request feat: and re-run this check", t)
		}
	}
	return problems
}
