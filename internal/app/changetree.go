package app

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/locales"
)

const changeTreeIndent float32 = 14

// changeTreeRow is one visible row of the changes tree: either a (possibly
// compacted) folder or a changed file.
type changeTreeRow struct {
	isDir       bool
	dir         string
	label       string
	depth       int
	totalCount  int
	unreadCount int
	change      review.Change
}

type changeTreeNode struct {
	name   string
	dir    string
	dirs   map[string]*changeTreeNode
	files  []review.Change
	total  int
	unread int
}

// visibleChanges returns the changes shown under the current filter.
func (r *changesPanel) visibleChanges() []review.Change {
	if r.compare != compareReview || !r.unreadOnly {
		return r.listing.Changes
	}
	filtered := make([]review.Change, 0, len(r.listing.Changes))
	for _, change := range r.listing.Changes {
		if !change.Reviewed {
			filtered = append(filtered, change)
		}
	}
	return filtered
}

// buildChangeTreeRows groups changes into a directory tree with single-child
// folder chains compacted (e.g. "internal/app").
func buildChangeTreeRows(changes []review.Change, collapsed map[string]bool) []changeTreeRow {
	root := &changeTreeNode{dirs: map[string]*changeTreeNode{}}
	for _, change := range changes {
		dir := path.Dir(change.Path)
		node := root
		if dir != "." {
			acc := ""
			for seg := range strings.SplitSeq(dir, "/") {
				if acc == "" {
					acc = seg
				} else {
					acc += "/" + seg
				}
				child, exists := node.dirs[seg]
				if !exists {
					child = &changeTreeNode{name: seg, dir: acc, dirs: map[string]*changeTreeNode{}}
					node.dirs[seg] = child
				}
				node = child
			}
		}
		node.files = append(node.files, change)
	}
	tallyChangeTree(root)
	var rows []changeTreeRow
	appendChangeTreeRows(&rows, root, 0, collapsed)
	return rows
}

func tallyChangeTree(node *changeTreeNode) (total int, unread int) {
	for _, child := range node.dirs {
		ct, cu := tallyChangeTree(child)
		total += ct
		unread += cu
	}
	for _, f := range node.files {
		total++
		if !f.Reviewed {
			unread++
		}
	}
	node.total, node.unread = total, unread
	return total, unread
}

func appendChangeTreeRows(rows *[]changeTreeRow, node *changeTreeNode, depth int, collapsed map[string]bool) {
	names := make([]string, 0, len(node.dirs))
	for name := range node.dirs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		child, label := compactChangeDir(node.dirs[name])
		*rows = append(*rows, changeTreeRow{
			isDir:       true,
			dir:         child.dir,
			label:       label,
			depth:       depth,
			totalCount:  child.total,
			unreadCount: child.unread,
		})
		if !collapsed[child.dir] {
			appendChangeTreeRows(rows, child, depth+1, collapsed)
		}
	}
	for _, file := range node.files {
		*rows = append(*rows, changeTreeRow{
			isDir:  false,
			depth:  depth,
			change: file,
		})
	}
}

// compactChangeDir merges chains of directories that contain only one subfolder
// and no files into a single row like "internal/app".
func compactChangeDir(node *changeTreeNode) (*changeTreeNode, string) {
	label := node.name
	for len(node.files) == 0 && len(node.dirs) == 1 {
		for _, only := range node.dirs {
			node = only
			label += "/" + node.name
		}
	}
	return node, label
}

// toggleChangeDir expands or collapses a directory row in the changes tree.
func (a *App) toggleChangeDir(dir string) {
	if a.review.collapsedDirs == nil {
		a.review.collapsedDirs = map[string]bool{}
	}
	if a.review.collapsedDirs[dir] {
		delete(a.review.collapsedDirs, dir)
	} else {
		a.review.collapsedDirs[dir] = true
	}
	a.review.bump()
}

// setDirReviewed marks every changed file under dir reviewed or unread.
func (a *App) setDirReviewed(dir string, reviewed bool) {
	r := &a.review
	version := r.listing.Version
	changes := slices.Clone(r.listing.Changes)
	prefix := dir + "/"
	var marked []review.Change
	for index := range changes {
		if !strings.HasPrefix(changes[index].Path, prefix) {
			continue
		}
		if changes[index].Reviewed == reviewed {
			continue
		}
		marked = append(marked, changes[index])
		changes[index].Reviewed = reviewed
	}
	if len(marked) == 0 {
		return
	}
	r.listing.Changes = changes
	r.bump()
	a.runReviewAction(func(ctx context.Context, store *review.Store) error {
		if reviewed {
			return store.MarkReviewed(ctx, version, marked)
		}
		return store.MarkUnreviewed(ctx, marked)
	})
}

// changesToolbarView shows the review progress, thin progress bar, and the tree / unread toggles.
func (a *App) changesToolbarView() {
	r := &a.review
	reviewingFn := func() bool { return r.compareSig.Get() == compareReview }
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(5), s.Padding(0, 10, 6, 12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(reviewingFn, func() {
				ui.Text(func() string {
					r.revSig.Get()
					changes := r.listing.Changes
					read := len(changes) - unreadCount(changes)
					return locales.ReviewProgress(read, len(changes))
				}).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
					s.Shrink(1),
				)
			})
			ui.Spacer()
			ui.Show(reviewingFn, func() {
				a.pathBarButton(symEyeOff, locales.HideReviewed(), r.unreadOnlySig.Get, func() {
					r.setUnreadOnly(!r.unreadOnlySig.Peek())
				})
			})
			a.pathBarButton(symTree, locales.ChangeViewTree(), r.treeViewSig.Get, func() {
				r.setTreeView(!r.treeViewSig.Peek())
			})
		})
		ui.Show(func() bool {
			r.revSig.Get()
			return r.compareSig.Get() == compareReview && len(r.listing.Changes) > 0
		}, func() {
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(3),
				s.Radius(2),
				s.Background(func() s.Color { return a.currentPalette().glassHover }),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Box().Style(
					s.Width(func() s.Length {
						r.revSig.Get()
						changes := r.listing.Changes
						if len(changes) == 0 {
							return s.Percent(0)
						}
						read := len(changes) - unreadCount(changes)
						return s.Percent(float32(read) / float32(len(changes)) * 100)
					}),
					s.Height(s.Fill),
					s.Radius(2),
					s.Background(func() s.Color { return a.activeAccent() }),
				)
			})
		})
	})
}

func (a *App) changeTreeRowView(item changeTreeRow) {
	if item.isDir {
		a.changeTreeDirRowView(item)
		return
	}
	a.changeTreeFileRowView(item)
}

func (a *App) changeTreeDirRowView(item changeTreeRow) {
	r := &a.review
	reviewing := r.compare == compareReview
	collapsed := r.collapsedDirs[item.dir]
	allReviewed := item.unreadCount == 0
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changeRowHeight),
		s.Gap(6),
		s.Padding(0, 8, 0, 8+float32(item.depth)*changeTreeIndent),
		s.Radius(radiusControl),
		s.Align(s.Center),
		hoverBg(func() s.Color { return a.currentPalette().glassHover }),
	).OnClick(func() {
		a.toggleChangeDir(item.dir)
	}).Children(func() {
		if reviewing {
			a.dirMarkView(item.dir, allReviewed)
		}
		chevron := symChevronDown
		if collapsed {
			chevron = symChevronRight
		}
		chromeIconBound(chevron, 11, func() s.Color { return a.currentPalette().muted })
		a.folderIconView(path.Base(item.dir), !collapsed)
		ui.Text(item.label).Style(
			s.FontSize(smallFontSize),
			s.MaxLines(1),
			s.Shrink(1),
			s.MinWidth(0),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				if reviewing && allReviewed {
					return colors.muted
				}
				return colors.text
			}),
		)
		ui.Spacer()
		count := fmt.Sprint(item.totalCount)
		if reviewing && item.unreadCount > 0 && item.unreadCount < item.totalCount {
			count = fmt.Sprintf("%d/%d", item.unreadCount, item.totalCount)
		}
		ui.Text(count).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.NoShrink(true),
		)
	})
}

func (a *App) dirMarkView(dir string, reviewed bool) {
	label := locales.MarkFolderReviewed(dir)
	icon := symCircle
	if reviewed {
		label = locales.MarkFolderUnread(dir)
		icon = symCheck
	}
	ui.ButtonBase().Role(ui.RoleButton).Label(label).
		Style(s.Width(changeMarkSize), s.Height(changeMarkSize), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		OnClick(func() {
			a.setDirReviewed(dir, !reviewed)
		}).
		Children(func() {
			chromeIconBound(icon, iconFontSize, func() s.Color {
				if reviewed {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			})
		})
}

func (a *App) changeTreeFileRowView(item changeTreeRow) {
	change := item.change
	reviewing := a.review.compare == compareReview
	selectedFn := func() bool { return change.Path == a.review.selectedSig.Get() }
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changeRowHeight),
		s.Gap(7),
		s.Padding(0, 8, 0, 8+float32(item.depth)*changeTreeIndent),
		s.Radius(radiusControl),
		s.Align(s.Center),
		s.Background(func() s.Color {
			if selectedFn() {
				return a.currentPalette().glassSelected
			}
			return s.Transparent
		}),
		hoverBg(func() s.Color {
			if selectedFn() {
				return a.currentPalette().glassSelected
			}
			return a.currentPalette().glassHover
		}),
	).OnClick(func() {
		a.selectChange(change.Path)
	}).Children(func() {
		if reviewing {
			a.changeMarkView(change, func() {
				a.setReviewed(change.Path, !change.Reviewed)
			})
		}
		letter := kindLetterChar(change.Kind)
		ui.Text(letter).Style(
			s.Font("monospace"),
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color {
				_, color := kindLetter(change.Kind, a.currentPalette())
				return color
			}),
			s.Width(kindLetterWidth),
			s.NoShrink(true),
		)
		ui.Text(path.Base(change.Path)).Style(
			s.MaxLines(1),
			s.Shrink(1),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				if reviewing && change.Reviewed {
					return colors.muted
				}
				return colors.text
			}),
		)
		if change.Kind == review.Renamed {
			ui.Text("← "+change.OldPath).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
				s.MinWidth(0),
			)
		}
		ui.Spacer()
		a.changeCountsView(change)
	})
}
