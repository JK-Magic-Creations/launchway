package role

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Compare compares two refs: from the commit they have in common to the head. It gives the commits of the head that the base lacks, how
// far each is ahead of the other (counted to a bound), and the files changed with their line counts, each list cut at its bound with a
// flag. With a path it gives, besides, the patch of that one file, cut at its bound.
func (s *Server) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	p, err := gitview.CleanPath(q.Path)
	if err != nil {
		return gitview.Compare{}, err
	}
	for _, rev := range []string{q.Base, q.Head} {
		if err = gitview.CheckRev(rev); err != nil {
			return gitview.Compare{}, err
		}
	}
	var out gitview.Compare
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		out, err = r.compare(ctx, q, p)
		return err
	})
	return out, err
}

func (r reader) compare(ctx context.Context, q gitview.CompareQuery, p string) (gitview.Compare, error) {
	base, err := r.commit(ctx, q.Base)
	if err != nil {
		return gitview.Compare{}, err
	}
	head, err := r.commit(ctx, q.Head)
	if err != nil {
		return gitview.Compare{}, err
	}
	out := gitview.Compare{Base: base, Head: head, Commits: []gitview.CommitEntry{}, Files: []gitview.FileChange{}}
	mb, err := r.run(ctx, "", "merge-base", "--end-of-options", base, head)
	if err = unanswered(err); err != nil { // Git says with a status that the two have nothing in common
		return gitview.Compare{}, err
	}
	out.MergeBase = strings.TrimSpace(string(mb))
	out.Ahead, out.Behind, out.CountsBounded = r.aheadBehind(ctx, base, head)
	log, cut, err := r.runCut(ctx, r.lim.MaxOutput, "", "log", "-z", "-n", strconv.Itoa(r.lim.MaxCompareCommits+1), logFormat, "--end-of-options", base+".."+head)
	if err != nil {
		return gitview.Compare{}, err
	}
	if out.Commits, err = parseLog(log, cut); err != nil {
		return gitview.Compare{}, err
	}
	if len(out.Commits) > r.lim.MaxCompareCommits {
		out.Commits, out.CommitsCut = out.Commits[:r.lim.MaxCompareCommits], true
	}
	out.CommitsCut = out.CommitsCut || cut
	from := out.MergeBase
	if out.Files, out.FilesCut, err = r.changes(ctx, from, head, ""); err != nil {
		return gitview.Compare{}, err
	}
	for _, fc := range out.Files {
		out.Additions += fc.Additions
		out.Deletions += fc.Deletions
	}
	if p != "" {
		out.Patch, err = r.patch(ctx, from, head, p, out.Files)
	}
	if err == nil {
		err = fits(out, r.lim.MaxAnswer)
	}
	return out, err
}

// patch is the change to one file from base to head, as text cut at the bound. A binary file has no patch; a file that did not change
// is not found.
func (r reader) patch(ctx context.Context, base, head, p string, files []gitview.FileChange) (*gitview.Patch, error) {
	var change *gitview.FileChange
	for i := range files {
		if files[i].Path == p {
			change = &files[i]
		}
	}
	if change == nil {
		return nil, gitview.Missing("%q did not change between the two refs, or is past the files listed", p)
	}
	if change.Binary {
		return &gitview.Patch{Path: p, Binary: true}, nil
	}
	from := base
	if from == "" {
		from = emptyTree(head)
	}
	paths := []string{p}
	if change.OldPath != "" {
		paths = []string{change.OldPath, p}
	}
	args := append([]string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--unified=3", "--end-of-options", from, head, "--"}, paths...)
	raw, cut, err := r.runCut(ctx, r.lim.MaxPatch, "", args...)
	if err != nil {
		return nil, err
	}
	text := raw
	if cut {
		text = trimToRune(raw, true)
	}
	return &gitview.Patch{Path: p, Truncated: cut, Text: string(text)}, nil
}

// Blame says, for a range of lines of a text file at a ref, the commit that last changed each. A file larger than the bound is not
// blamed, a binary file has no lines, and one answer holds no more lines than the bound.
func (s *Server) Blame(ctx context.Context, c gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error) {
	p, err := gitview.CleanPath(q.Path)
	if err != nil || p == "" {
		return gitview.Blame{}, gitview.Invalid("blame needs the path of a file")
	}
	if q.From < 0 || q.To < 0 {
		return gitview.Blame{}, gitview.Invalid("the lines are numbered from 1")
	}
	var out gitview.Blame
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		commit, cerr := r.commit(ctx, q.Rev)
		if cerr != nil {
			return cerr
		}
		out, err = r.blame(ctx, commit, p, q.From, q.To)
		return err
	})
	return out, err
}

func (r reader) blame(ctx context.Context, commit, p string, from, to int) (gitview.Blame, error) {
	mode, kind, id, size, err := r.entryOf(ctx, commit, p)
	if err != nil {
		return gitview.Blame{}, err
	}
	if kind != "blob" || mode == "120000" {
		return gitview.Blame{}, gitview.Invalid("%q is not a file with lines", p)
	}
	if size > r.lim.MaxBlameBytes {
		return gitview.Blame{}, gitview.ErrTooLarge
	}
	total, err := r.lineCount(ctx, id, p)
	if err != nil {
		return gitview.Blame{}, err
	}
	from = max(from, 1)
	if to <= 0 || to > total || to-from+1 > r.lim.MaxBlameLines {
		to = min(total, from+r.lim.MaxBlameLines-1)
	}
	out := gitview.Blame{Commit: commit, Path: p, Total: total, From: from, To: to, Lines: []gitview.BlameLine{}, Commits: []gitview.BlameCommit{}}
	if total == 0 || from > total {
		return out, nil
	}
	raw, err := r.run(ctx, "", "blame", "--porcelain", "--no-textconv", "-L", strconv.Itoa(from)+","+strconv.Itoa(to), commit, "--", p)
	if err != nil {
		return gitview.Blame{}, err
	}
	parseBlame(string(raw), &out)
	return out, fits(out, r.lim.MaxAnswer)
}

// lineCount is the number of lines of a text file, and a refusal for a file that is not text.
func (r reader) lineCount(ctx context.Context, id, p string) (int, error) {
	body, err := r.run(ctx, "", "cat-file", "blob", "--end-of-options", id)
	if err != nil {
		return 0, err
	}
	if bytes.IndexByte(body, 0) >= 0 || !utf8.Valid(body) {
		return 0, gitview.Invalid("%q is a binary file: it has no lines to blame", p)
	}
	total := bytes.Count(body, []byte("\n"))
	if len(body) > 0 && body[len(body)-1] != '\n' {
		total++
	}
	return total, nil
}

// maxUnix is the last second of the year 9999.
const maxUnix = 253402300799

var blameHead = regexp.MustCompile(`^([0-9a-f]{40,64}) (\d+) (\d+)(?: (\d+))?$`)

// parseBlame reads `git blame --porcelain`: a header line for each line of the file, the facts of a commit the first time it appears,
// and the text of the line after a tab.
func parseBlame(raw string, out *gitview.Blame) {
	index := map[string]int{}
	cur := ""
	for _, line := range strings.Split(raw, "\n") {
		if text, ok := strings.CutPrefix(line, "\t"); ok {
			if n := len(out.Lines); n > 0 {
				out.Lines[n-1].Text = text
			}
			continue
		}
		if m := blameHead.FindStringSubmatch(line); m != nil {
			cur = m[1]
			orig, final := atoi(m[2]), atoi(m[3])
			out.Lines = append(out.Lines, gitview.BlameLine{N: final, Commit: cur, Origin: orig})
			if _, ok := index[cur]; !ok {
				index[cur] = len(out.Commits)
				out.Commits = append(out.Commits, gitview.BlameCommit{ID: cur})
			}
			continue
		}
		i, ok := index[cur]
		if !ok {
			continue
		}
		c := &out.Commits[i]
		switch {
		case strings.HasPrefix(line, "author "):
			c.Author = clip(strings.TrimPrefix(line, "author "))
		case strings.HasPrefix(line, "author-time "):
			// A time Git wrote that is outside the years 1 to 9999 is no time a JSON answer can hold: it is left out.
			if t, err := strconv.ParseInt(strings.TrimPrefix(line, "author-time "), 10, 64); err == nil && t >= 0 && t <= maxUnix {
				c.At = time.Unix(t, 0).UTC()
			}
		case strings.HasPrefix(line, "summary "):
			c.Subject = clip(strings.TrimPrefix(line, "summary "))
		case strings.HasPrefix(line, "previous "):
			c.Previous, _, _ = strings.Cut(strings.TrimPrefix(line, "previous "), " ")
		case strings.HasPrefix(line, "filename "):
			c.Path = strings.TrimPrefix(line, "filename ")
		}
	}
}

// emptyTree is the id of the empty tree in the hash of the commit id given.
func emptyTree(commit string) string {
	if len(commit) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}
