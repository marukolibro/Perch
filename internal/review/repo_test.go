package review

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func TestReadingTheRepository(t *testing.T) {
	ctx := context.Background()
	root := newRepository(t)
	run(t, root, "branch", "-M", "main")
	run(t, root, "switch", "--quiet", "-c", "feature")
	write(t, root, "a.go", "one\n2\n")
	run(t, root, "commit", "--quiet", "-am", "change a\n\nWhy it changed.")
	write(t, root, "b.go", "bee\nmore\n")
	write(t, root, "new.go", "fresh\n")

	head, err := ReadHead(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if head.Branch != "feature" || head.Uncommitted != 2 || head.Commit == "" {
		t.Errorf("head is %+v", head)
	}

	uncommitted, err := CompareWithHead(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(uncommitted.Changes); !slices.Equal(got, []string{"b.go M +1-0", "new.go U +0-0"}) {
		t.Errorf("uncommitted changes are %v", got)
	}
	sides, err := WorkTreeSides(ctx, root, uncommitted.Base, Change{Path: "b.go", Kind: Modified})
	if err != nil || sides.Old != "bee\n" || sides.New != "bee\nmore\n" {
		t.Errorf("sides of b.go are %+v, %v", sides, err)
	}

	sinceMain, err := CompareWithBranch(ctx, root, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(sinceMain.Changes); !slices.Equal(got, []string{"a.go M +1-1", "b.go M +1-0", "new.go U +0-0"}) {
		t.Errorf("changes since main are %v", got)
	}

	branches, err := Branches(ctx, root)
	if err != nil || !slices.Equal(branches, []string{"feature", "main"}) {
		t.Errorf("branches are %v, %v", branches, err)
	}

	commits, err := Log(ctx, root, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Subject != "change a" || !slices.Equal(commits[0].Refs, []string{"HEAD", "feature"}) {
		t.Fatalf("history is %+v", commits)
	}
	older, err := Log(ctx, root, 1, 10)
	if err != nil || len(older) != 1 || older[0].Subject != "start" {
		t.Errorf("history past the first commit is %+v, %v", older, err)
	}

	detail, err := ReadCommit(ctx, root, commits[0].Hash)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Message != "change a\n\nWhy it changed." || !slices.Equal(summary(detail.Changes), []string{"a.go M +1-1"}) {
		t.Errorf("commit is %+v", detail)
	}
	sides, err = CommitSides(ctx, root, detail, detail.Changes[0])
	if err != nil || sides.Old != "one\ntwo\n" || sides.New != "one\n2\n" {
		t.Errorf("sides of the commit are %+v, %v", sides, err)
	}

	first, err := ReadCommit(ctx, root, commits[1].Hash)
	if err != nil || !slices.Equal(summary(first.Changes), []string{"a.go A +2-0", "b.go A +1-0"}) {
		t.Errorf("first commit is %+v, %v", first, err)
	}
}

func TestFileHistoryAndBlame(t *testing.T) {
	ctx := context.Background()
	root := newRepository(t)
	write(t, root, "a.go", "one\nchanged\n")
	run(t, root, "commit", "--quiet", "-am", "change two")
	write(t, root, "b.go", "unrelated\n")
	run(t, root, "commit", "--quiet", "-am", "touch b")

	commits, err := FileLog(ctx, root, "a.go", 0, 10)
	if err != nil || len(commits) != 2 || commits[0].Subject != "change two" || commits[1].Subject != "start" {
		t.Fatalf("history of a.go is %+v, %v", commits, err)
	}

	blame, err := BlameText(ctx, root, "a.go", "one\nchanged\nunsaved\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(blame.Lines) != 3 {
		t.Fatalf("blame %+v", blame)
	}
	summaries := []string{}
	for _, index := range blame.Lines {
		commit := blame.Commits[index]
		summaries = append(summaries, fmt.Sprintf("%s %v", commit.Summary, commit.Uncommitted))
	}
	if want := []string{"start false", "change two false", "Version of a.go from standard input true"}; !slices.Equal(summaries, want) {
		t.Errorf("blame says %q", summaries)
	}
}

func TestRenamesShowOnce(t *testing.T) {
	ctx := context.Background()
	root := newRepository(t)
	run(t, root, "mv", "a.go", "moved.go")
	write(t, root, "moved.go", "one\ntwo\nthree\n")

	uncommitted, err := CompareWithHead(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(uncommitted.Changes); !slices.Equal(got, []string{"moved.go R +1-0"}) || uncommitted.Changes[0].OldPath != "a.go" {
		t.Fatalf("uncommitted changes are %v, %+v", got, uncommitted.Changes)
	}
	if head, err := ReadHead(ctx, root); err != nil || head.Uncommitted != 1 {
		t.Errorf("head is %+v, %v", head, err)
	}
	sides, err := WorkTreeSides(ctx, root, uncommitted.Base, uncommitted.Changes[0])
	if err != nil || sides.Old != "one\ntwo\n" || sides.New != "one\ntwo\nthree\n" {
		t.Errorf("sides of the rename are %+v, %v", sides, err)
	}

	run(t, root, "commit", "--quiet", "-am", "move a")
	commits, err := Log(ctx, root, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := ReadCommit(ctx, root, commits[0].Hash)
	if err != nil || !slices.Equal(summary(detail.Changes), []string{"moved.go R +1-0"}) {
		t.Fatalf("the commit is %+v, %v", detail, err)
	}
	sides, err = CommitSides(ctx, root, detail, detail.Changes[0])
	if err != nil || sides.Old != "one\ntwo\n" {
		t.Errorf("sides of the committed rename are %+v, %v", sides, err)
	}
}

func TestReadRefsAndLogFiltered(t *testing.T) {
	ctx := context.Background()
	root := newRepository(t)
	run(t, root, "branch", "-M", "main")
	run(t, root, "tag", "v0.1.0")
	run(t, root, "switch", "--quiet", "-c", "feat/graph")
	write(t, root, "feat.go", "package feat\n")
	run(t, root, "add", "feat.go")
	run(t, root, "commit", "--quiet", "-m", "feat: add graph engine")
	run(t, root, "switch", "--quiet", "main")
	write(t, root, "main.go", "package main\n")
	run(t, root, "add", "main.go")
	run(t, root, "commit", "--quiet", "-m", "chore: update main")
	run(t, root, "merge", "--no-ff", "--quiet", "feat/graph", "-m", "merge feat/graph")

	// Create a stash entry.
	write(t, root, "main.go", "package main\n// stashed\n")
	run(t, root, "stash", "push", "--quiet", "-m", "wip note")

	// Create a fake internal perch snapshot ref to verify it never leaks into history or refs.
	treeOut, err := git(ctx, root, readOnlyEnv, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	run(t, root, "update-ref", "refs/perch/review/deadbeef/base", string(treeOut[:len(treeOut)-1]))

	refs, err := ReadRefs(ctx, root)
	if err != nil {
		t.Fatalf("ReadRefs: %v", err)
	}
	if len(refs.Local) != 2 {
		t.Fatalf("local branches = %+v, want 2", refs.Local)
	}
	foundMain := false
	for _, b := range refs.Local {
		if b.Name == "main" && b.Current {
			foundMain = true
		}
	}
	if !foundMain {
		t.Fatalf("expected main to be marked Current in %+v", refs.Local)
	}
	if len(refs.Tags) != 1 || refs.Tags[0].Name != "v0.1.0" {
		t.Fatalf("tags = %+v, want [v0.1.0]", refs.Tags)
	}
	if len(refs.Stashes) != 1 || refs.Stashes[0].Ref != "stash@{0}" {
		t.Fatalf("stashes = %+v, want stash@{0}", refs.Stashes)
	}
	flat := BranchesFromRefs(refs)
	if !slices.Contains(flat, "main") || !slices.Contains(flat, "feat/graph") {
		t.Fatalf("BranchesFromRefs = %v", flat)
	}

	allCommits, err := LogFiltered(ctx, root, LogOptions{Scope: LogAllRefs, Count: 20})
	if err != nil {
		t.Fatalf("LogFiltered all: %v", err)
	}
	if len(allCommits) != 4 {
		t.Fatalf("all commits = %d (%+v), want 4", len(allCommits), allCommits)
	}
	merge := allCommits[0]
	if len(merge.Parents) != 2 {
		t.Fatalf("merge commit parents = %v, want 2", merge.Parents)
	}
	hasHead, hasMain := false, false
	for _, r := range merge.RefList {
		if r.Kind == RefHead && r.Name == "HEAD" {
			hasHead = true
		}
		if r.Kind == RefLocal && r.Name == "main" {
			hasMain = true
		}
		if r.Name == "refs/perch/review/deadbeef/base" {
			t.Fatalf("internal perch ref leaked: %+v", merge.RefList)
		}
	}
	if !hasHead || !hasMain {
		t.Fatalf("merge RefList = %+v, want HEAD and main", merge.RefList)
	}

	branchOnly, err := LogFiltered(ctx, root, LogOptions{Scope: LogRef, Ref: "feat/graph", Count: 20})
	if err != nil {
		t.Fatalf("LogFiltered ref: %v", err)
	}
	if len(branchOnly) != 2 || branchOnly[0].Subject != "feat: add graph engine" {
		t.Fatalf("feat/graph commits = %+v, want 2 starting with feat", branchOnly)
	}

	searched, err := LogFiltered(ctx, root, LogOptions{Scope: LogAllRefs, Query: "graph engine", Count: 20})
	if err != nil {
		t.Fatalf("LogFiltered query: %v", err)
	}
	if len(searched) != 1 || searched[0].Subject != "feat: add graph engine" {
		t.Fatalf("searched commits = %+v, want [feat: add graph engine]", searched)
	}

	detail, err := ReadCommit(ctx, root, merge.Hash)
	if err != nil {
		t.Fatalf("ReadCommit merge: %v", err)
	}
	if len(detail.Parents) != 2 || detail.Short != merge.Short || detail.Author == "" {
		t.Fatalf("merge detail = %+v", detail)
	}

	byHash, err := LogFiltered(ctx, root, LogOptions{Scope: LogAllRefs, Query: branchOnly[0].Short[:5], Count: 20})
	if err != nil {
		t.Fatalf("LogFiltered hash: %v", err)
	}
	if len(byHash) == 0 || byHash[0].Hash != branchOnly[0].Hash {
		t.Fatalf("hash search = %+v, want %s", byHash, branchOnly[0].Hash)
	}
}

func summary(changes []Change) []string {
	letters := map[Kind]string{Modified: "M", Added: "A", Deleted: "D", Untracked: "U", Renamed: "R"}
	lines := make([]string, 0, len(changes))
	for _, change := range changes {
		lines = append(lines, fmt.Sprintf("%s %s +%d-%d", change.Path, letters[change.Kind], change.Added, change.Removed))
	}
	return lines
}
