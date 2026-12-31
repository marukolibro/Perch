package review

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/marukolibro/Perch/internal/workspace"
)

// readOnlyEnv keeps Git from refreshing the person's index while it only
// reads the work tree.
var readOnlyEnv = []string{"GIT_OPTIONAL_LOCKS=0"}

// Head is where the work tree stands.
type Head struct {
	// Branch is empty when HEAD is detached.
	Branch string
	// Commit is HEAD's short name, empty before the first commit.
	Commit   string
	Upstream string
	// Ahead and Behind count the commits HEAD and its upstream lack of each
	// other.
	Ahead  int
	Behind int
	// Uncommitted counts the files of the opened folder that differ from HEAD,
	// untracked ones too.
	Uncommitted int
}

// ReadHead reads the branch of the work tree at root and how far it is from
// its upstream.
func ReadHead(ctx context.Context, root string) (Head, error) {
	output, err := git(ctx, root, readOnlyEnv, "status", "--porcelain=v2", "--branch", "-z", "--find-renames", "--untracked-files=all", "--", ".")
	if err != nil {
		return Head{}, fmt.Errorf("read the status of %q: %w", root, err)
	}
	return parseStatus(string(output)), nil
}

// ReadHeadRef reads branch, commit, upstream, and ahead/behind metadata using
// ref-only Git commands that do not invoke worktree clean filters.
func ReadHeadRef(ctx context.Context, root string) (Head, error) {
	if _, err := git(ctx, root, readOnlyEnv, "rev-parse", "--is-inside-work-tree"); err != nil {
		return Head{}, fmt.Errorf("read HEAD of %q: %w", root, err)
	}
	var head Head
	if out, err := git(ctx, root, readOnlyEnv, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		head.Branch = strings.TrimSpace(string(out))
	} else if ctx.Err() != nil {
		return Head{}, ctx.Err()
	}
	if out, err := git(ctx, root, readOnlyEnv, "rev-parse", "--verify", "--quiet", "--short=7", "HEAD"); err == nil {
		head.Commit = strings.TrimSpace(string(out))
	} else if ctx.Err() != nil {
		return Head{}, ctx.Err()
	}
	if out, err := git(ctx, root, readOnlyEnv, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		head.Upstream = strings.TrimSpace(string(out))
		if ab, err := git(ctx, root, readOnlyEnv, "rev-list", "--left-right", "--count", "HEAD...@{upstream}"); err == nil {
			if fields := strings.Fields(string(ab)); len(fields) == 2 {
				head.Ahead, _ = strconv.Atoi(fields[0])
				head.Behind, _ = strconv.Atoi(fields[1])
			}
		} else if ctx.Err() != nil {
			return Head{}, ctx.Err()
		}
	} else if ctx.Err() != nil {
		return Head{}, ctx.Err()
	}
	return head, nil
}

// parseStatus reads the output of git status --porcelain=v2 --branch -z, where
// a rename's record is followed by its old path.
func parseStatus(output string) Head {
	var head Head
	records := strings.Split(output, "\x00")
	for index := 0; index < len(records); index++ {
		record := records[index]
		header, isHeader := strings.CutPrefix(record, "# ")
		if !isHeader {
			if record != "" {
				head.Uncommitted++
			}
			if strings.HasPrefix(record, "2 ") {
				index++
			}
			continue
		}
		name, value, _ := strings.Cut(header, " ")
		switch name {
		case "branch.oid":
			if value != "(initial)" {
				head.Commit = value[:min(len(value), shortHashLength)]
			}
		case "branch.head":
			if value != "(detached)" {
				head.Branch = value
			}
		case "branch.upstream":
			head.Upstream = value
		case "branch.ab":
			ahead, behind, _ := strings.Cut(value, " ")
			head.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
			head.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
		}
	}
	return head
}

const shortHashLength = 7

// RefKind classifies a Git decoration attached to a commit.
type RefKind uint8

// Kinds of commit decorations.
const (
	RefHead RefKind = iota
	RefLocal
	RefRemote
	RefTag
)

// CommitRef is a typed Git reference pointing at a commit.
type CommitRef struct {
	Name string
	Kind RefKind
}

// BranchInfo describes a local or remote branch reference.
type BranchInfo struct {
	Name     string
	Remote   string
	Short    string
	Upstream string
	Ahead    int
	Behind   int
	Current  bool
	When     time.Time
}

// TagInfo describes a Git tag reference.
type TagInfo struct {
	Name  string
	Short string
	When  time.Time
}

// StashInfo describes a stash entry.
type StashInfo struct {
	Ref     string
	Hash    string
	Short   string
	Subject string
	When    time.Time
}

// RepoRefs groups the repository references shown in the Git navigator.
type RepoRefs struct {
	Local   []BranchInfo
	Remote  []BranchInfo
	Tags    []TagInfo
	Stashes []StashInfo
}

// LogScope selects which refs a commit history query traverses.
type LogScope uint8

// Scopes for LogFiltered.
const (
	LogAllRefs LogScope = iota
	LogHeadOnly
	LogRef
)

// LogOptions configures a filtered, paginated commit history query.
type LogOptions struct {
	Scope LogScope
	Ref   string
	Query string
	Skip  int
	Count int
}

// ReadRefs reads local branches, remote branches, tags, and stashes without
// touching the repository's index.
func ReadRefs(ctx context.Context, root string) (RepoRefs, error) {
	const format = "%(refname)\x1f%(refname:short)\x1f%(objectname:short=7)\x1f%(HEAD)\x1f%(upstream:short)\x1f%(upstream:track,nobracket)\x1f%(committerdate:unix)"
	output, err := git(ctx, root, readOnlyEnv, "for-each-ref", "--sort=-committerdate", "--format="+format, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return RepoRefs{}, fmt.Errorf("list the refs of %q: %w", root, err)
	}
	refs := parseRepoRefs(string(output))
	stashOut, stashErr := git(ctx, root, readOnlyEnv, "stash", "list", "--format=%gd%x1f%H%x1f%h%x1f%s%x1f%at")
	if stashErr != nil {
		if ctx.Err() != nil {
			return RepoRefs{}, ctx.Err()
		}
		return refs, nil
	}
	refs.Stashes = parseStashes(string(stashOut))
	return refs, nil
}

func parseRepoRefs(output string) RepoRefs {
	var refs RepoRefs
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\x1f")
		if len(fields) != 7 {
			continue
		}
		fullName, shortName, oid, headMark, upstream, track, unixStr := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5], fields[6]
		var when time.Time
		if seconds, err := strconv.ParseInt(unixStr, 10, 64); err == nil {
			when = time.Unix(seconds, 0)
		}
		switch {
		case strings.HasPrefix(fullName, "refs/heads/"):
			ahead, behind := parseUpstreamTrack(track)
			refs.Local = append(refs.Local, BranchInfo{
				Name:     strings.TrimPrefix(fullName, "refs/heads/"),
				Short:    oid,
				Upstream: upstream,
				Ahead:    ahead,
				Behind:   behind,
				Current:  headMark == "*",
				When:     when,
			})
		case strings.HasPrefix(fullName, "refs/remotes/"):
			if strings.HasSuffix(fullName, "/HEAD") {
				continue
			}
			name := strings.TrimPrefix(fullName, "refs/remotes/")
			remote, _, _ := strings.Cut(name, "/")
			refs.Remote = append(refs.Remote, BranchInfo{
				Name:   name,
				Remote: remote,
				Short:  oid,
				When:   when,
			})
		case strings.HasPrefix(fullName, "refs/tags/"):
			name := strings.TrimPrefix(fullName, "refs/tags/")
			if name == "" {
				name = shortName
			}
			refs.Tags = append(refs.Tags, TagInfo{
				Name:  name,
				Short: oid,
				When:  when,
			})
		}
	}
	return refs
}

func parseUpstreamTrack(track string) (ahead int, behind int) {
	for part := range strings.SplitSeq(track, ",") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "ahead "); ok {
			ahead, _ = strconv.Atoi(v)
		} else if v, ok := strings.CutPrefix(part, "behind "); ok {
			behind, _ = strconv.Atoi(v)
		}
	}
	return ahead, behind
}

func parseStashes(output string) []StashInfo {
	var stashes []StashInfo
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\x1f", 5)
		if len(fields) != 5 {
			continue
		}
		seconds, _ := strconv.ParseInt(fields[4], 10, 64)
		stashes = append(stashes, StashInfo{
			Ref:     fields[0],
			Hash:    fields[1],
			Short:   fields[2],
			Subject: fields[3],
			When:    time.Unix(seconds, 0),
		})
	}
	return stashes
}

// BranchesFromRefs flattens local and remote branch names from refs, local
// ones first.
func BranchesFromRefs(refs RepoRefs) []string {
	branches := make([]string, 0, len(refs.Local)+len(refs.Remote))
	for _, b := range refs.Local {
		branches = append(branches, b.Name)
	}
	for _, b := range refs.Remote {
		branches = append(branches, b.Name)
	}
	return branches
}

// Branches lists the local and remote branches, local ones first.
func Branches(ctx context.Context, root string) ([]string, error) {
	output, err := git(ctx, root, readOnlyEnv, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, fmt.Errorf("list the branches of %q: %w", root, err)
	}
	var branches []string
	for ref := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
		if ref == "" || strings.HasSuffix(ref, "/HEAD") {
			continue
		}
		if name, local := strings.CutPrefix(ref, "refs/heads/"); local {
			branches = append(branches, name)
			continue
		}
		branches = append(branches, strings.TrimPrefix(ref, "refs/remotes/"))
	}
	return branches, nil
}

// Comparison is the files of the opened folder that differ from a commit.
type Comparison struct {
	// Base is the commit the work tree is compared with.
	Base    string
	Changes []Change
}

// CompareWithHead lists what differs from HEAD: what is not committed yet.
func CompareWithHead(ctx context.Context, root string) (Comparison, error) {
	base, err := headCommit(ctx, root)
	if err != nil {
		return Comparison{}, err
	}
	return compareWorkTree(ctx, root, base)
}

// CompareWithBranch lists all that the work tree changes since it left branch:
// commits and work not committed yet.
func CompareWithBranch(ctx context.Context, root string, branch string) (Comparison, error) {
	output, err := git(ctx, root, nil, "merge-base", branch, "HEAD")
	if err != nil {
		return Comparison{}, fmt.Errorf("find where HEAD left %s: %w", branch, err)
	}
	return compareWorkTree(ctx, root, strings.TrimSpace(string(output)))
}

// headCommit returns HEAD, or the empty tree before the first commit.
func headCommit(ctx context.Context, root string) (string, error) {
	output, err := git(ctx, root, nil, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return emptyTree(ctx, root)
	}
	if err != nil {
		return "", fmt.Errorf("read HEAD of %q: %w", root, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// emptyTree names the tree without files, without writing it.
func emptyTree(ctx context.Context, root string) (string, error) {
	output, err := git(ctx, root, nil, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", fmt.Errorf("name the empty tree of %q: %w", root, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// compareWorkTree lists the files that differ between base and the work tree,
// with the untracked ones.
func compareWorkTree(ctx context.Context, root string, base string) (Comparison, error) {
	changes, err := renamedChanges(ctx, root, readOnlyEnv, "diff", base, "--")
	if err != nil {
		return Comparison{}, fmt.Errorf("compare the work tree with %s: %w", base, err)
	}
	untracked, err := git(ctx, root, nil, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return Comparison{}, fmt.Errorf("list untracked files of %q: %w", root, err)
	}
	for name := range strings.SplitSeq(string(untracked), "\x00") {
		if name != "" && !workspace.IsIgnored(name) {
			changes = append(changes, Change{Path: name, Kind: Untracked})
		}
	}
	slices.SortFunc(changes, func(a Change, b Change) int { return strings.Compare(a.Path, b.Path) })
	return Comparison{Base: base, Changes: changes}, nil
}

// renamedChanges runs a Git comparison, given as its command and revisions,
// and lists the files of the opened folder it finds changed, a renamed file
// once, at its new path.
func renamedChanges(ctx context.Context, root string, env []string, comparison ...string) ([]Change, error) {
	options := []string{"-z", "--find-renames", "--relative"}
	named, err := git(ctx, root, env, slices.Concat(comparison[:1], options, []string{"--name-status"}, comparison[1:])...)
	if err != nil {
		return nil, err
	}
	counted, err := git(ctx, root, env, slices.Concat(comparison[:1], options, []string{"--numstat"}, comparison[1:])...)
	if err != nil {
		return nil, err
	}
	counts := parseRenamedCounts(string(counted))
	changes := parseRenamedKinds(string(named))
	for index := range changes {
		count := counts[changes[index].Path]
		changes[index].Added, changes[index].Removed, changes[index].Binary = count.added, count.removed, count.binary
	}
	slices.SortFunc(changes, func(a Change, b Change) int { return strings.Compare(a.Path, b.Path) })
	return changes, nil
}

// parseRenamedKinds reads the output of --name-status -z --find-renames, where
// a rename is its status, its old path and its new one.
func parseRenamedKinds(output string) []Change {
	fields := strings.Split(strings.TrimSuffix(output, "\x00"), "\x00")
	var changes []Change
	for index := 0; index+1 < len(fields); {
		status := fields[index]
		if strings.HasPrefix(status, "R") && index+2 < len(fields) {
			change := Change{Path: fields[index+2], OldPath: fields[index+1], Kind: Renamed}
			index += 3
			if !workspace.IsIgnored(change.Path) {
				changes = append(changes, change)
			}
			continue
		}
		change := Change{Path: fields[index+1], Kind: kindOf(status)}
		index += 2
		if !workspace.IsIgnored(change.Path) {
			changes = append(changes, change)
		}
	}
	return changes
}

// parseRenamedCounts reads the output of --numstat -z --find-renames, where a
// rename's counts have an empty path followed by its old and new paths.
func parseRenamedCounts(output string) map[string]lineCount {
	records := strings.Split(output, "\x00")
	counts := map[string]lineCount{}
	for index := 0; index < len(records); index++ {
		fields := strings.SplitN(records[index], "\t", 3)
		if len(fields) != 3 {
			continue
		}
		path := fields[2]
		if path == "" && index+2 < len(records) {
			path = records[index+2]
			index += 2
		}
		added, addedErr := strconv.Atoi(fields[0])
		removed, removedErr := strconv.Atoi(fields[1])
		counts[path] = lineCount{added: added, removed: removed, binary: addedErr != nil || removedErr != nil}
	}
	return counts
}

// oldPathOf is where a change's file was before it: its old path when it was
// renamed.
func oldPathOf(change Change) string {
	if change.OldPath != "" {
		return change.OldPath
	}
	return change.Path
}

// WorkTreeSides returns a file's text in base and on disk.
func WorkTreeSides(ctx context.Context, root string, base string, change Change) (Sides, error) {
	path := change.Path
	old, oldReadable, err := readObject(ctx, root, base+":./"+oldPathOf(change))
	if err != nil {
		return Sides{}, err
	}
	updated, newReadable, err := readDisk(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return Sides{}, err
	}
	if !oldReadable || !newReadable {
		return Sides{Unreadable: true}, nil
	}
	return Sides{Old: old, New: updated}, nil
}

// readDisk returns a file's text, empty for a missing file, and reports whether
// it can be shown as text.
func readDisk(file string) (string, bool, error) {
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read %q: %w", file, err)
	}
	if info.Size() > MaxSnapshotFileBytes {
		return "", false, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false, fmt.Errorf("read %q: %w", file, err)
	}
	text, readable := textOf(data)
	return text, readable, nil
}

// Commit is one entry of the history.
type Commit struct {
	Hash    string
	Short   string
	Parents []string
	Author  string
	When    time.Time
	Subject string
	// Refs are the short names of branches and tags that point at it, and HEAD.
	Refs []string
	// RefList holds the typed decorations of the commit.
	RefList []CommitRef
}

// commitFields separates the fields of a commit in the output of git log.
const commitFields = "%H%x1f%h%x1f%P%x1f%an%x1f%at%x1f%s%x1f%D"

// Log returns count commits of the history of the opened folder, newest first,
// after skipping the first skip of them.
func Log(ctx context.Context, root string, skip int, count int) ([]Commit, error) {
	return readLog(ctx, root, skip, count, "HEAD", "--", ".")
}

// FileLog returns count commits that changed a file, newest first and following
// it across renames, after skipping the first skip of them.
func FileLog(ctx context.Context, root string, path string, skip int, count int) ([]Commit, error) {
	return readLog(ctx, root, skip, count, "--follow", "HEAD", "--", path)
}

// LogFiltered returns a page of commits matching opts. It never passes --all
// so internal refs/perch/review tree snapshots are excluded.
func LogFiltered(ctx context.Context, root string, opts LogOptions) ([]Commit, error) {
	if _, err := git(ctx, root, readOnlyEnv, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, nil // No commit yet.
		}
		return nil, fmt.Errorf("read HEAD of %q: %w", root, err)
	}
	prefixOut, err := git(ctx, root, readOnlyEnv, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, fmt.Errorf("read prefix of %q: %w", root, err)
	}
	subPath := strings.TrimSpace(string(prefixOut)) != ""

	baseOptions := []string{"log", "-z", "--date-order", "--decorate=full", "--format=" + commitFields}
	if subPath {
		baseOptions = append(baseOptions, "--parents")
	}
	scopeArgs := logScopeArgs(opts)
	var pathArgs []string
	if subPath {
		pathArgs = []string{"--", "."}
	}

	query := strings.TrimSpace(opts.Query)
	if query == "" {
		args := slices.Concat(baseOptions, []string{
			"--skip=" + strconv.Itoa(opts.Skip),
			"--max-count=" + strconv.Itoa(opts.Count),
		}, scopeArgs, pathArgs)
		return runLogCommand(ctx, root, args)
	}

	grepArgs := slices.Concat(baseOptions, []string{
		"--regexp-ignore-case",
		"--fixed-strings",
		"--grep=" + query,
		"--skip=" + strconv.Itoa(opts.Skip),
		"--max-count=" + strconv.Itoa(opts.Count),
	}, scopeArgs, pathArgs)
	commits, err := runLogCommand(ctx, root, grepArgs)
	if err != nil {
		return nil, err
	}
	if opts.Skip > 0 {
		return commits, nil
	}

	seen := make(map[string]bool, len(commits))
	for _, c := range commits {
		seen[c.Hash] = true
	}
	authorArgs := slices.Concat(baseOptions, []string{
		"--regexp-ignore-case",
		"--fixed-strings",
		"--author=" + query,
		"--max-count=" + strconv.Itoa(opts.Count),
	}, scopeArgs, pathArgs)
	authorCommits, err := runLogCommand(ctx, root, authorArgs)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
	} else {
		for _, c := range authorCommits {
			if !seen[c.Hash] {
				seen[c.Hash] = true
				commits = append(commits, c)
			}
		}
	}
	if isHexHashQuery(query) {
		if revOut, revErr := git(ctx, root, readOnlyEnv, "rev-parse", "--verify", "--quiet", query+"^{commit}"); revErr == nil {
			hash := strings.TrimSpace(string(revOut))
			if hash != "" && !seen[hash] {
				singleArgs := []string{"log", "-1", "-z", "--decorate=full", "--format=" + commitFields, hash}
				if single, sErr := runLogCommand(ctx, root, singleArgs); sErr == nil {
					for _, c := range single {
						if !seen[c.Hash] {
							seen[c.Hash] = true
							commits = append(commits, c)
						}
					}
				}
			}
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	slices.SortStableFunc(commits, func(a Commit, b Commit) int {
		return b.When.Compare(a.When)
	})
	if opts.Count > 0 && len(commits) > opts.Count {
		commits = commits[:opts.Count]
	}
	return commits, nil
}

func logScopeArgs(opts LogOptions) []string {
	switch opts.Scope {
	case LogHeadOnly:
		return []string{"HEAD"}
	case LogRef:
		if opts.Ref != "" {
			return []string{opts.Ref}
		}
		return []string{"HEAD"}
	default:
		return []string{"--branches", "--remotes", "--tags", "HEAD"}
	}
}

func isHexHashQuery(q string) bool {
	if len(q) < 4 || len(q) > 40 {
		return false
	}
	for i := range len(q) {
		ch := q[i]
		isDigit := ch >= '0' && ch <= '9'
		isLower := ch >= 'a' && ch <= 'f'
		isUpper := ch >= 'A' && ch <= 'F'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}

func runLogCommand(ctx context.Context, root string, args []string) ([]Commit, error) {
	output, err := git(ctx, root, readOnlyEnv, args...)
	if err != nil {
		return nil, fmt.Errorf("read the history of %q: %w", root, err)
	}
	var commits []Commit
	for record := range strings.SplitSeq(string(output), "\x00") {
		if commit, ok := parseCommit(strings.TrimPrefix(record, "\n")); ok {
			commits = append(commits, commit)
		}
	}
	return commits, nil
}

// readLog reads a page of git log, given what to read after its options.
func readLog(ctx context.Context, root string, skip int, count int, args ...string) ([]Commit, error) {
	if _, err := git(ctx, root, readOnlyEnv, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, nil // No commit yet.
		}
		return nil, fmt.Errorf("read HEAD of %q: %w", root, err)
	}
	options := []string{"log", "-z", "--date-order", "--decorate=full", "--format=" + commitFields, "--skip=" + strconv.Itoa(skip), "--max-count=" + strconv.Itoa(count)}
	return runLogCommand(ctx, root, append(options, args...))
}

func parseCommit(record string) (Commit, bool) {
	fields := strings.Split(record, "\x1f")
	if len(fields) != 7 {
		return Commit{}, false
	}
	seconds, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil {
		return Commit{}, false
	}
	refs, refList := parseDecorations(fields[6])
	return Commit{
		Hash:    fields[0],
		Short:   fields[1],
		Parents: strings.Fields(fields[2]),
		Author:  fields[3],
		When:    time.Unix(seconds, 0),
		Subject: fields[5],
		Refs:    refs,
		RefList: refList,
	}, true
}

// parseDecorations reads %D decorations (with --decorate=full), ignoring
// internal refs/perch entries and remote symbolic HEAD pointers.
func parseDecorations(decoration string) ([]string, []CommitRef) {
	var refs []string
	var list []CommitRef
	add := func(name string, kind RefKind) {
		if name == "" {
			return
		}
		refs = append(refs, name)
		list = append(list, CommitRef{Name: name, Kind: kind})
	}
	for raw := range strings.SplitSeq(decoration, ", ") {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		if strings.Contains(ref, "refs/perch/") {
			continue
		}
		if head, target, found := strings.Cut(ref, " -> "); found {
			add(head, RefHead)
			if strings.HasPrefix(target, "refs/perch/") {
				continue
			}
			if name, ok := strings.CutPrefix(target, "refs/heads/"); ok {
				add(name, RefLocal)
			} else if name, ok := strings.CutPrefix(target, "refs/remotes/"); ok {
				if !strings.HasSuffix(name, "/HEAD") {
					add(name, RefRemote)
				}
			} else {
				add(target, RefLocal)
			}
			continue
		}
		if tag, ok := strings.CutPrefix(ref, "tag: "); ok {
			tag = strings.TrimPrefix(tag, "refs/tags/")
			add(tag, RefTag)
			continue
		}
		switch {
		case ref == "HEAD":
			add("HEAD", RefHead)
		case strings.HasPrefix(ref, "refs/heads/"):
			add(strings.TrimPrefix(ref, "refs/heads/"), RefLocal)
		case strings.HasPrefix(ref, "refs/remotes/"):
			name := strings.TrimPrefix(ref, "refs/remotes/")
			if !strings.HasSuffix(name, "/HEAD") {
				add(name, RefRemote)
			}
		case strings.HasPrefix(ref, "refs/tags/"):
			add(strings.TrimPrefix(ref, "refs/tags/"), RefTag)
		default:
			add(ref, RefLocal)
		}
	}
	return refs, list
}

// CommitDetail is what a commit changed in the opened folder.
type CommitDetail struct {
	Hash    string
	Short   string
	Author  string
	When    time.Time
	Parents []string
	// Parent is the commit it follows, or the empty tree for the first one.
	Parent  string
	Message string
	Changes []Change
}

// ReadCommit reads a commit's metadata, message, and the files it changed,
// compared with its first parent.
func ReadCommit(ctx context.Context, root string, hash string) (CommitDetail, error) {
	output, err := git(ctx, root, readOnlyEnv, "show", "-s", "--format=%h%x1f%P%x1f%an%x1f%at%x1f%B", hash)
	if err != nil {
		return CommitDetail{}, fmt.Errorf("read commit %s: %w", hash, err)
	}
	fields := strings.SplitN(string(output), "\x1f", 5)
	if len(fields) != 5 {
		return CommitDetail{}, fmt.Errorf("read commit %s: unexpected format", hash)
	}
	short := fields[0]
	parents := strings.Fields(fields[1])
	author := fields[2]
	seconds, _ := strconv.ParseInt(fields[3], 10, 64)
	message := strings.TrimSpace(fields[4])

	var parent string
	if len(parents) > 0 {
		parent = parents[0]
	} else {
		parent, err = emptyTree(ctx, root)
		if err != nil {
			return CommitDetail{}, err
		}
	}
	changes, err := renamedChanges(ctx, root, readOnlyEnv, "diff-tree", "-r", parent, hash)
	if err != nil {
		return CommitDetail{}, fmt.Errorf("compare commit %s with %s: %w", hash, parent, err)
	}
	return CommitDetail{
		Hash:    hash,
		Short:   short,
		Author:  author,
		When:    time.Unix(seconds, 0),
		Parents: parents,
		Parent:  parent,
		Message: message,
		Changes: changes,
	}, nil
}

// CommitSides returns a file's text before and after a commit.
func CommitSides(ctx context.Context, root string, detail CommitDetail, change Change) (Sides, error) {
	return objectSides(ctx, root, detail.Parent+":./"+oldPathOf(change), detail.Hash+":./"+change.Path)
}

// FileStatuses returns what happened to each file of the opened folder that
// differs from HEAD, untracked ones too, or ErrNotRepository outside Git.
func FileStatuses(ctx context.Context, root string) (map[string]Kind, error) {
	if _, err := git(ctx, root, nil, "rev-parse", "--is-inside-work-tree"); err != nil {
		return nil, fmt.Errorf("read the status of %q: %w: %w", root, ErrNotRepository, err)
	}
	comparison, err := CompareWithHead(ctx, root)
	if err != nil {
		return nil, err
	}
	kinds := make(map[string]Kind, len(comparison.Changes))
	for _, change := range comparison.Changes {
		kinds[change.Path] = change.Kind
	}
	return kinds, nil
}

// GitDir returns the folder where Git keeps HEAD and the index of the work
// tree at root, or ErrNotRepository outside Git.
func GitDir(ctx context.Context, root string) (string, error) {
	output, err := git(ctx, root, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", fmt.Errorf("find the Git folder of %q: %w: %w", root, ErrNotRepository, err)
	}
	return strings.TrimRight(string(output), "\n"), nil
}
