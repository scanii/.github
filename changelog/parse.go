package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Copied from the release automation's changelog parser (uvasoftware/grumpy
// src/release/changelog.go), which is what reads these changelogs at release time. A change to the
// format has to land in both.

var sections = []string{"Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"}

var (
	strictTag         = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)
	unreleasedHeading = regexp.MustCompile(`^## \[Unreleased\]\s*$`)
	entryHeading      = regexp.MustCompile(`^## \[(\d+\.\d+\.\d+)\](?:\s+[—–-]\s+.*)?\s*$`)
	sectionHeading    = regexp.MustCompile(`^### (\S.*?)\s*$`)
	// versionish is a heading that names a version: "1.0", "2.0.1", not "0.1.x".
	versionish = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?(?:$|[^.\dx])`)
	linkRef    = regexp.MustCompile(`^\[[^\]]+\]: \S`)
)

func parts(tag string) ([3]int, bool) {
	m := strictTag.FindStringSubmatch(tag)
	if m == nil {
		return [3]int{}, false
	}
	var p [3]int
	for i := range p {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		p[i] = n
	}
	return p, true
}

func less(a, b [3]int) bool { return slices.Compare(a[:], b[:]) < 0 }

// newest is the highest vMAJOR.MINOR.PATCH tag, or "" when there is none.
func newest(tags []string) string {
	best, bestP := "", [3]int{}
	for _, t := range tags {
		if p, ok := parts(t); ok && (best == "" || less(bestP, p)) {
			best, bestP = t, p
		}
	}
	return best
}

// block is one "## " block of a changelog: [Unreleased] or a version's entry.
type block struct {
	version string // "" for [Unreleased]
	start   int
	end     int                 // the line after its last
	items   map[string][]string // section -> list items, each with its continuation lines
	stray   []int               // lines that are no section, item, continuation or link reference
}

type changelog struct {
	lines      []string
	unreleased *block
	entries    []block
	problems   []string
}

func parse(text string) changelog {
	c := changelog{lines: strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")}
	var cur *block
	section := ""
	item := -1
	closeBlock := func(i int) {
		if cur == nil {
			return
		}
		cur.end = i
		if cur.version == "" {
			b := *cur
			c.unreleased = &b
		} else {
			c.entries = append(c.entries, *cur)
		}
		cur = nil
	}
	problem := func(format string, a ...any) { c.problems = append(c.problems, fmt.Sprintf(format, a...)) }
	for i, line := range c.lines {
		switch {
		case strings.HasPrefix(line, "## "):
			closeBlock(i)
			section, item = "", -1
			switch m := entryHeading.FindStringSubmatch(line); {
			case unreleasedHeading.MatchString(line):
				if c.unreleased != nil || len(c.entries) > 0 {
					problem("line %d: [Unreleased] is not the first entry", i+1)
				}
				cur = &block{start: i, items: map[string][]string{}}
			case m != nil:
				cur = &block{version: m[1], start: i, items: map[string][]string{}}
			case versionish.MatchString(line) || len(c.entries) == 0:
				problem("line %d: %q is not a \"## [X.Y.Z]\" or \"## [Unreleased]\" heading", i+1, line)
			}
		case cur == nil:
		case strings.HasPrefix(line, "### ") && !sectionHeading.MatchString(line):
			section, item = "", -1
			problem("line %d: a \"###\" heading with no name", i+1)
		case sectionHeading.MatchString(line):
			section, item = sectionHeading.FindStringSubmatch(line)[1], -1
			if cur.version == "" && !slices.Contains(sections, section) {
				problem("line %d: %q is not one of ### %s", i+1, line, strings.Join(sections, ", "))
			}
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			cur.items[section] = append(cur.items[section], strings.TrimSpace(line[2:]))
			item = len(cur.items[section]) - 1
		case item >= 0 && strings.TrimSpace(line) != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			cur.items[section][item] += " " + strings.TrimSpace(line)
		case strings.TrimSpace(line) == "":
		default:
			item = -1
			if !linkRef.MatchString(line) {
				cur.stray = append(cur.stray, i)
			}
		}
	}
	closeBlock(len(c.lines))
	if c.unreleased == nil {
		problem("there is no \"## [Unreleased]\" heading")
	} else {
		if len(c.unreleased.items[""]) > 0 {
			problem("[Unreleased] has items under no section: put them under one of ### %s", strings.Join(sections, ", "))
		}
		// Stricter than the release: it skips such a line, so what it says would never be released.
		for _, i := range c.unreleased.stray {
			problem("line %d: %q is not a \"### Section\", a \"- \" item or an indented continuation of one", i+1, clip(c.lines[i]))
		}
	}
	for i := 1; i < len(c.entries); i++ {
		a, okA := parts("v" + c.entries[i-1].version)
		b, okB := parts("v" + c.entries[i].version)
		if okA && okB && !less(b, a) {
			problem("%s is listed above %s: entries go newest first", c.entries[i-1].version, c.entries[i].version)
		}
	}
	return c
}

func (c changelog) text(b block) string {
	return strings.TrimSpace(strings.Join(c.lines[b.start:b.end], "\n"))
}

// split separates the entries newer than tag, which a person prepared, from the released ones.
func (c changelog) split(tag string) (prepared, released []block) {
	tp, tagged := parts(tag)
	for _, e := range c.entries {
		if p, ok := parts("v" + e.version); ok && (!tagged || less(tp, p)) {
			prepared = append(prepared, e)
		} else {
			released = append(released, e)
		}
	}
	return prepared, released
}

// pending is what waits for a release: [Unreleased]'s items and those of any prepared entry.
func (c changelog) pending(tag string) map[string][]string {
	out := map[string][]string{}
	blocks, _ := c.split(tag)
	if c.unreleased != nil {
		blocks = append(blocks, *c.unreleased)
	}
	for _, b := range blocks {
		for section, items := range b.items {
			out[section] = append(out[section], items...)
		}
	}
	return out
}

func clip(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:77]) + "..."
	}
	return s
}
