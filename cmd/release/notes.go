package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const releaseNotesFooter = ".github/release-notes-footer.md"

// highlightCategories are the categories of .github/release.yml that players read for; the
// others (documentation, refactoring, tests, build and CI, dependencies, other changes) fold
// into one collapsed section under them.
var highlightCategories = []string{
	"Breaking changes",
	"Features",
	"Bug fixes",
	"Performance",
	"Translations",
	"Reverts",
}

var (
	noteEntry         = regexp.MustCompile(`^\* (.+) by (@\S+) in (https://\S+/pull/(\d+))$`)
	conventionalTitle = regexp.MustCompile(`^\w+(?:\(([^)]+)\))?!?: (.+)$`)
)

type mergedPull struct {
	Number      int
	MergeCommit struct{ OID string }
	Closes      []struct {
		Number int
		URL    string
	} `json:"closingIssuesReferences"`
}

func runNotes(root string, args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("notes", flag.ContinueOnError)
	version := flags.String("version", "", "release version, without the leading v (required)")
	tag := flags.String("tag", "", "release tag (required)")
	repository := flags.String("repository", "", "owner/name of the repository (required)")
	pullsFile := flags.String("pulls", "", "JSON file of the merged pull requests, an array of gh pr view --json number,mergeCommit,closingIssuesReferences (required)")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), "usage: go run ./cmd/release notes -version X.Y.Z -tag vX.Y.Z -repository owner/name -pulls pulls.json < generated.md\n\n"+
			"Reads GitHub's generated release notes (the body of the generate-notes API) on stdin and writes\n"+
			"them with each entry's commit and closed issues, the highlight categories first, the rest collapsed, and "+releaseNotesFooter+" after.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *version == "" || *tag == "" || *repository == "" || *pullsFile == "" {
		flags.Usage()
		return errors.New("notes: -version, -tag, -repository and -pulls are required")
	}
	b, err := os.ReadFile(*pullsFile)
	if err != nil {
		return err
	}
	var pulls []mergedPull
	if err := json.Unmarshal(b, &pulls); err != nil {
		return fmt.Errorf("%s: %w", *pullsFile, err)
	}
	generated, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	notes, err := formatEntries(string(generated), *repository, pulls)
	if err != nil {
		return err
	}
	footer, err := os.ReadFile(filepath.Join(root, releaseNotesFooter))
	if err != nil {
		return err
	}
	filled, err := fillFooter(string(footer), *version, *tag, *repository)
	if err != nil {
		return err
	}
	// One blank line between the notes and the footer, whatever GitHub ends its body with.
	_, err = io.WriteString(stdout, strings.TrimRight(foldNotes(notes), "\n")+"\n"+filled)
	return err
}

func formatEntries(notes, repository string, pulls []mergedPull) (string, error) {
	lines := strings.Split(notes, "\n")
	for i, line := range lines {
		entry := noteEntry.FindStringSubmatch(line)
		if entry == nil {
			continue
		}
		title, author, url, number := entry[1], entry[2], entry[3], entry[4]
		p := slices.IndexFunc(pulls, func(p mergedPull) bool { return strconv.Itoa(p.Number) == number })
		if p < 0 || len(pulls[p].MergeCommit.OID) < 7 {
			return "", fmt.Errorf("notes: no merge commit for pull request #%s in -pulls", number)
		}
		if m := conventionalTitle.FindStringSubmatch(title); m != nil {
			title = m[2]
			if m[1] != "" {
				title = "**" + m[1] + ":** " + title
			}
		}
		oid := pulls[p].MergeCommit.OID
		line = fmt.Sprintf("* %s ([#%s](%s)) ([%s](https://github.com/%s/commit/%s))", title, number, url, oid[:7], repository, oid)
		var issues []string
		for _, issue := range pulls[p].Closes {
			issues = append(issues, fmt.Sprintf("[#%d](%s)", issue.Number, issue.URL))
		}
		if len(issues) > 0 {
			line += ", closes " + strings.Join(issues, ", ")
		}
		lines[i] = line + " by " + author
	}
	return strings.Join(lines, "\n"), nil
}

func foldNotes(notes string) string {
	// Everything outside GitHub's "## What's Changed" section (the generated comment, New
	// Contributors, the Full Changelog link) is kept as it is.
	lines := strings.Split(notes, "\n")
	start := slices.Index(lines, "## What's Changed")
	// A release with no pull requests has no such section.
	if start < 0 {
		return notes
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") || strings.HasPrefix(lines[i], "**Full Changelog**") {
			end = i
			break
		}
	}

	var highlights, others []string
	pullRequests := 0
	section := &highlights
	for _, line := range lines[start+1 : end] {
		if title, ok := strings.CutPrefix(line, "### "); ok {
			section = &others
			if slices.Contains(highlightCategories, title) {
				section = &highlights
			}
			if len(*section) > 0 {
				*section = append(*section, "")
			}
			*section = append(*section, line, "")
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if section == &others && strings.HasPrefix(line, "* ") {
			pullRequests++
		}
		*section = append(*section, line)
	}

	out := append([]string{}, lines[:start]...)
	out = append(out, highlights...)
	if len(others) > 0 {
		noun := "pull requests"
		if pullRequests == 1 {
			noun = "pull request"
		}
		if len(highlights) > 0 {
			out = append(out, "")
		}
		out = append(out, "<details>", fmt.Sprintf("<summary>Everything else (%d %s)</summary>", pullRequests, noun), "")
		out = append(out, others...)
		out = append(out, "", "</details>")
	}
	out = append(out, "")
	out = append(out, lines[end:]...)
	return strings.Join(out, "\n")
}

func fillFooter(footer, version, tag, repository string) (string, error) {
	filled := strings.NewReplacer("${VERSION}", version, "${TAG}", tag, "${REPOSITORY}", repository).Replace(footer)
	// Any other placeholder fails, so a typo can't reach a release.
	if i := strings.Index(filled, "${"); i >= 0 {
		rest, _, _ := strings.Cut(filled[i:], "}")
		return "", fmt.Errorf("%s: unknown placeholder %s}", releaseNotesFooter, rest)
	}
	return filled, nil
}
