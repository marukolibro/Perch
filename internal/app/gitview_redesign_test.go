package app

import (
	"path/filepath"
	"testing"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/locales"
)

func buildRichGitRepo(t *testing.T) (root string, linkedWT string) {
	t.Helper()
	root = reviewedRepository(t)
	gitIn(t, root, "branch", "-M", "main")
	gitIn(t, root, "tag", "v1.0.0")

	// Seed realistic code files.
	writeFile(t, root, "internal/app/chat.go", "package app\n\nfunc renderChat() string {\n\treturn \"hello\"\n}\n")
	writeFile(t, root, "internal/app/room.go", "package app\n\ntype Room struct {\n\tName string\n\tCap  int\n}\n")
	writeFile(t, root, "README.md", "# Perch Demo\n\nA quiet code reader.\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "--quiet", "-m", "chore: seed app files and README")

	// Branch 1: feat/native-cards
	gitIn(t, root, "switch", "--quiet", "-c", "feat/native-cards")
	writeFile(t, root, "internal/app/leave_card.go", "package app\n\ntype LeaveCard struct {\n\tDays int\n}\n\nfunc NewLeaveCard(d int) LeaveCard {\n\treturn LeaveCard{Days: d}\n}\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "--quiet", "-m", "feat(ui): add native annual leave card\n\nRender structured leave balance directly inside chat responses.")

	writeFile(t, root, "internal/app/room.go", "package app\n\ntype Room struct {\n\tName     string\n\tCap      int\n\tBuilding string\n}\n")
	gitIn(t, root, "commit", "--quiet", "-am", "feat(ui): show building on room card")

	// Main diverges with a hotfix.
	gitIn(t, root, "switch", "--quiet", "main")
	writeFile(t, root, "internal/app/chat.go", "package app\n\nfunc renderChat() string {\n\treturn \"welcome\"\n}\n")
	gitIn(t, root, "commit", "--quiet", "-am", "fix(chat): update empty state greeting")

	// Merge feat/native-cards back into main (creates a real 2-parent merge node!).
	gitIn(t, root, "merge", "--no-ff", "--quiet", "feat/native-cards", "-m", "merge: feat/native-cards into main")
	gitIn(t, root, "tag", "v1.1.0")

	// Another active feature branch off main for multi-lane graph visualization.
	gitIn(t, root, "switch", "--quiet", "-c", "feat/git-workspace")
	writeFile(t, root, "internal/app/graph.go", "package app\n\nfunc layoutGraph(n int) int {\n\treturn n\n}\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "--quiet", "-m", "feat(git): vector swimlane commit graph")

	// Add a stash.
	writeFile(t, root, "README.md", "# Perch Demo\n\nDraft note.\n")
	gitIn(t, root, "stash", "push", "--quiet", "-m", "draft README notes")

	// Add a linked worktree.
	linkedWT = filepath.Join(t.TempDir(), "wt-release")
	gitIn(t, root, "worktree", "add", "--quiet", "-b", "release/1.1", linkedWT, "main")

	return root, linkedWT
}

func TestGitWorkspaceNavigationAndFiltering(t *testing.T) {
	root, _ := buildRichGitRepo(t)
	a, tester, posted := openWithPosts(t, root)
	t.Cleanup(a.stopChanges)
	a.openFile("internal/app/chat.go")
	tester.Frame()

	// Add working-tree changes after review began so both Review and Uncommitted have entries.
	writeFile(t, root, "internal/app/chat.go", "package app\n\nfunc renderChat() string {\n\treturn \"perch git workspace\"\n}\n")
	writeFile(t, root, "internal/app/vehicle_card.go", "package app\n\ntype Vehicle struct {\n\tPlate string\n}\n")

	a.showChanges()
	settleChanges(t, a, tester, posted)
	followPosts(t, posted, tester, func() bool { return len(a.history.commits) >= 6 && a.history.detail != nil })
	tester.Frame()

	// 1. Default section is History & Commit Graph, with HEAD auto-selected.
	if !a.showsGitWorkspace() {
		t.Fatal("expected Git workspace to be active")
	}
	if a.review.section != gitSectionHistory {
		t.Fatalf("default section = %d, want gitSectionHistory", a.review.section)
	}
	if len(a.review.refs.Local) < 3 {
		t.Fatalf("local refs = %+v, want >= 3", a.review.refs.Local)
	}
	if len(a.review.refs.Tags) < 2 {
		t.Fatalf("tags = %+v, want >= 2", a.review.refs.Tags)
	}
	if len(a.review.refs.Stashes) != 1 {
		t.Fatalf("stashes = %+v, want 1", a.review.refs.Stashes)
	}
	if len(a.review.worktrees) != 2 {
		t.Fatalf("worktrees = %+v, want 2", a.review.worktrees)
	}

	// 2. Verify navigator displays branches, tags, stashes, and worktrees.
	for _, want := range []string{"feat/native-cards", "v1.1.0", "draft README notes", "release/1.1"} {
		if !tester.HasText(want) {
			t.Errorf("navigator missing %q; texts %q", want, tester.Texts())
		}
	}

	// 3. Click branch to filter history, then clear back to All Branches.
	a.openGitHistory(review.LogRef, "feat/native-cards")
	followPosts(t, posted, tester, func() bool {
		return !a.history.loading && len(a.history.commits) > 0 && a.history.commits[0].Subject == "feat(ui): show building on room card"
	})
	tester.Frame()
	if a.history.scope != review.LogRef || a.history.ref != "feat/native-cards" {
		t.Fatalf("scope/ref = %v/%q", a.history.scope, a.history.ref)
	}
	a.openGitHistory(review.LogAllRefs, "")
	followPosts(t, posted, tester, func() bool { return !a.history.loading && len(a.history.commits) >= 6 })
	tester.Frame()

	// 4. Select the merge commit and navigate to its second parent via selectCommitByHash.
	var mergeCommit review.Commit
	for _, c := range a.history.commits {
		if len(c.Parents) == 2 {
			mergeCommit = c
			break
		}
	}
	if mergeCommit.Hash == "" {
		t.Fatal("expected a 2-parent merge commit in graph")
	}
	a.selectCommit(mergeCommit, "")
	followPosts(t, posted, tester, func() bool { return a.history.selected == mergeCommit.Hash && a.history.detail != nil })
	tester.Frame()
	if len(a.history.detail.Parents) != 2 {
		t.Fatalf("merge detail parents = %v, want 2", a.history.detail.Parents)
	}
	secondParent := a.history.detail.Parents[1]
	a.selectCommitByHash(secondParent)
	followPosts(t, posted, tester, func() bool { return a.history.selected == secondParent && a.history.detail != nil })
	tester.Frame()
	if a.history.commit.Subject != "feat(ui): show building on room card" {
		t.Fatalf("parent jump landed on %q", a.history.commit.Subject)
	}

	// 5. Switch to Changes workspace, filter files, select a file, and click Open File -> leaves Git workspace.
	a.openGitChanges(compareReview)
	settleChanges(t, a, tester, posted)
	tester.Frame()
	if a.review.section != gitSectionChanges {
		t.Fatalf("section = %d, want gitSectionChanges", a.review.section)
	}
	a.review.setFileFilter("vehicle")
	tester.Frame()
	if vis := a.review.visibleChanges(); len(vis) != 1 || vis[0].Path != "internal/app/vehicle_card.go" {
		t.Fatalf("filtered changes = %+v", vis)
	}
	a.review.setFileFilter("")
	a.selectChange("internal/app/chat.go")
	followPosts(t, posted, tester, func() bool { return a.review.diff != nil && !a.review.diff.Comparing() })
	tester.Frame()
	if err := tester.Click(locales.OpenFile()); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.showsGitWorkspace() {
		t.Fatal("clicking Open File should leave the Git workspace and return to the editor")
	}
	if d := a.activeDocument(); d == nil || d.path != "internal/app/chat.go" {
		t.Fatalf("active doc after Open File = %+v, want internal/app/chat.go", d)
	}
}
