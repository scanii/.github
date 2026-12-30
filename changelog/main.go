// Command changelog checks a pull request's changelog (see the README in this directory). It reads
// the pull request's merge commit, whose first parent is the branch it merges into, and only ever
// treats what is in it as data.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	dir := flag.String("dir", ".", "repository, with the pull request's merge commit checked out")
	prFile := flag.String("pr", "", "the pull request, as the GitHub API returns it")
	flag.Parse()
	problems, err := run(*dir, *prFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "changelog:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Printf("::error file=%s::%s\n", changelogFile, escape(p))
	}
	if len(problems) > 0 {
		fmt.Println("The format: https://github.com/scanii/.github/blob/main/changelog/README.md")
		os.Exit(1)
	}
	fmt.Println("The changelog is in order.")
}

// escape keeps repository text from ending a workflow command and starting another.
func escape(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func run(dir, prFile string) ([]string, error) {
	b, err := os.ReadFile(prFile)
	if err != nil {
		return nil, err
	}
	var v struct {
		Number int                     `json:"number"`
		Title  string                  `json:"title"`
		User   struct{ Login string }  `json:"user"`
		Head   struct{ Ref string }    `json:"head"`
		Labels []struct{ Name string } `json:"labels"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", prFile, err)
	}
	if v.Number == 0 {
		return nil, fmt.Errorf("%s is not a pull request", prFile)
	}
	pr := pull{number: v.Number, title: v.Title, author: v.User.Login, branch: v.Head.Ref}
	for _, l := range v.Labels {
		pr.labels = append(pr.labels, l.Name)
	}
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
		var e *exec.ExitError
		if errors.As(err, &e) {
			err = fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(e.Stderr)))
		}
		return string(out), err
	}
	names, err := git("diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD")
	if err != nil {
		return nil, err
	}
	show := func(rev, path string) (string, error) {
		if out, err := git("ls-tree", "-z", rev, "--", ":(literal)"+path); err != nil || out == "" {
			return "", err
		}
		return git("show", rev+":"+path)
	}
	read := func(path string) (file, error) {
		before, err := show("HEAD^1", path)
		if err != nil {
			return file{}, err
		}
		after, err := show("HEAD", path)
		return file{path, before, after}, err
	}
	var files []file
	for _, n := range strings.Split(names, "\x00") {
		if n == "" || !ships(n) {
			continue
		}
		f := file{path: n}
		if versionFile(n) {
			if f, err = read(n); err != nil {
				return nil, err
			}
		}
		files = append(files, f)
	}
	tags, err := git("tag")
	if err != nil {
		return nil, err
	}
	cl, err := read(changelogFile)
	if err != nil {
		return nil, err
	}
	return check(pr, files, cl.before, cl.after, newest(strings.Fields(tags))), nil
}
