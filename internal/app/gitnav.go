package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/locales"
)

const (
	gitNavRowHeight float32 = 28
	gitRefRowHeight float32 = 26
)

// gitNavigatorView renders the repository navigator inside the Liquid Glass
// sidebar: current branch status card, workspace view links, and collapsible
// reference groups (local branches, remotes, tags, stashes, and worktrees).
func (a *App) gitNavigatorView() {
	r := &a.review
	ui.DynamicOn(func() bool {
		r.revSig.Get()
		return r.notRepository
	}, func(notRepo bool) {
		if notRepo {
			a.panelMessageView(locales.ChangesNeedGit())
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(2, 8, 10, 8)).Children(func() {
				a.gitHeadCardView()
				a.gitNavSectionHeader(locales.GitNavWorkspace())
				a.gitWorkspaceNavRows()
				a.gitNavDivider()
				a.gitLocalBranchesSection()
				a.gitRemoteBranchesSection()
				a.gitTagsSection()
				a.gitStashesSection()
				a.gitWorktreesSection()
			})
		})
	})
}

// gitHeadCardView displays the active branch, upstream tracking deltas, HEAD
// commit hash, uncommitted indicator, and linked worktrees popover trigger.
func (a *App) gitHeadCardView() {
	r := &a.review
	ui.Column().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(9, 10),
		s.Margin(0, 0, 6, 0),
		s.Radius(radiusControl),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(false) }),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			chromeIconBound(symGit, 13, a.activeAccent)
			ui.Text(func() string {
				r.revSig.Get()
				if r.head.Branch != "" {
					return r.head.Branch
				}
				return locales.DetachedAt(r.head.Commit)
			}).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.MaxLines(1), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			ui.Show(func() bool {
				r.revSig.Get()
				return r.head.Upstream != ""
			}, func() {
				ui.Text(func() string {
					r.revSig.Get()
					return fmt.Sprintf("↑%d ↓%d", r.head.Ahead, r.head.Behind)
				}).Style(
					s.FontSize(smallFontSize-1),
					s.FontWeight(500),
					s.Padding(1, 6),
					s.Radius(radiusSmall),
					s.Background(func() s.Color {
						r.revSig.Get()
						if r.head.Ahead > 0 || r.head.Behind > 0 {
							return a.currentPalette().accent.Alpha(0.14)
						}
						return a.sidebarPillFill(false)
					}),
					s.TextColor(func() s.Color {
						r.revSig.Get()
						if r.head.Ahead > 0 || r.head.Behind > 0 {
							return a.activeAccent()
						}
						return a.currentPalette().muted
					}),
					s.NoShrink(true),
				).Tooltip(func() string {
					r.revSig.Get()
					return r.head.Upstream
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool {
				r.revSig.Get()
				return r.head.Commit != ""
			}, func() {
				ui.Text(func() string {
					r.revSig.Get()
					return r.head.Commit
				}).Style(
					s.Font("monospace"),
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				)
			})
			ui.DynamicOn(func() bool {
				r.revSig.Get()
				return r.head.Uncommitted > 0
			}, func(dirty bool) {
				if !dirty {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(func() s.Color { return a.currentPalette().added }))
						ui.Text(locales.GitWorkingTreeClean()).Style(
							s.FontSize(smallFontSize-1),
							s.TextColor(func() s.Color { return a.currentPalette().muted }),
							s.SingleLine(true),
						)
					})
					return
				}
				ui.ButtonBase().Role(ui.RoleButton).Label(func() string {
					r.revSig.Get()
					return locales.UncommittedCount(r.head.Uncommitted)
				}).Style(
					s.Gap(4),
					s.Padding(1, 6),
					s.Radius(radiusSmall),
					s.Align(s.Center),
					s.Background(func() s.Color { return a.currentPalette().warning.Alpha(0.14) }),
					hoverBg(func() s.Color { return a.currentPalette().warning.Alpha(0.22) }),
				).OnClick(func() {
					a.openGitChanges(compareUncommitted)
				}).Children(func() {
					ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(func() s.Color { return a.currentPalette().warning }))
					ui.Text(func() string {
						r.revSig.Get()
						return locales.UncommittedCount(r.head.Uncommitted)
					}).Style(
						s.FontSize(smallFontSize-1),
						s.FontWeight(500),
						s.TextColor(func() s.Color { return a.currentPalette().warning }),
						s.SingleLine(true),
					)
				})
			})
			ui.Spacer()
			ui.Show(func() bool {
				r.revSig.Get()
				return len(r.worktrees) > 1
			}, func() {
				a.worktreesButtonView()
			})
		})
	})
}

func (a *App) gitNavSectionHeader(title string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 6, 2, 6),
		s.Align(s.Center),
	).Children(func() {
		ui.Text(title).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.SingleLine(true),
		)
	})
}

func (a *App) gitNavDivider() {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(1),
		s.Margin(6, 4),
		s.NoShrink(true),
		s.Background(func() s.Color { return a.currentPalette().chromeBorder }),
	)
}

func (a *App) gitWorkspaceNavRows() {
	r := &a.review
	h := &a.history

	// History (All Branches / Current Branch).
	a.gitNavItem(symHistory, locales.History(), func() bool {
		h.revSig.Get()
		return r.sectionSig.Get() == gitSectionHistory && h.scope != review.LogRef
	}, func() {
		a.openGitHistory(review.LogAllRefs, "")
	}, func() {
		ui.Text(func() string {
			h.revSig.Get()
			if h.scope == review.LogHeadOnly {
				return "HEAD"
			}
			return fmt.Sprint(len(h.commits))
		}).Style(
			s.FontSize(refChipFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.NoShrink(true),
		)
	})

	// Review changes (unread count pill or subtle check).
	a.gitNavItem(symCheck, locales.CompareReview(), func() bool {
		return r.sectionSig.Get() == gitSectionChanges && r.compareSig.Get() == compareReview
	}, func() {
		a.openGitChanges(compareReview)
	}, func() {
		ui.DynamicOn(func() int {
			return r.unreadSig.Get()
		}, func(unread int) {
			if unread <= 0 {
				return
			}
			ui.Text(fmt.Sprint(unread)).Style(
				s.FontSize(refChipFontSize),
				s.FontWeight(600),
				s.Padding(1, 6),
				s.Radius(radiusSmall),
				s.Background(func() s.Color { return a.activeAccent().Alpha(0.16) }),
				s.TextColor(a.activeAccent),
				s.NoShrink(true),
			)
		})
	})

	// Uncommitted working tree changes.
	a.gitNavItem(symFileDoc, locales.CompareUncommitted(), func() bool {
		return r.sectionSig.Get() == gitSectionChanges && r.compareSig.Get() == compareUncommitted
	}, func() {
		a.openGitChanges(compareUncommitted)
	}, func() {
		ui.DynamicOn(func() int {
			r.revSig.Get()
			return r.head.Uncommitted
		}, func(count int) {
			if count <= 0 {
				return
			}
			ui.Text(fmt.Sprint(count)).Style(
				s.FontSize(refChipFontSize),
				s.FontWeight(600),
				s.Padding(1, 6),
				s.Radius(radiusSmall),
				s.Background(func() s.Color { return a.currentPalette().warning.Alpha(0.16) }),
				s.TextColor(func() s.Color { return a.currentPalette().warning }),
				s.NoShrink(true),
			)
		})
	})

	// Compare with branch.
	a.gitNavItem(symSwap, locales.CompareBranch(), func() bool {
		return r.sectionSig.Get() == gitSectionChanges && r.compareSig.Get() == compareBranch
	}, func() {
		a.openGitChanges(compareBranch)
	}, func() {
		ui.Show(func() bool {
			return r.branchSig.Get() != ""
		}, func() {
			ui.Text(r.branchSig).Style(
				s.FontSize(refChipFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxWidth(84),
				s.MaxLines(1),
				s.Shrink(1),
			)
		})
	})
}

func (a *App) gitNavItem(icon chromeIcon, label string, activeFn func() bool, onClick func(), badge func()) {
	hovered := ui.NewSignal(false)
	ui.ButtonBase().Role(ui.RoleButton).Label(label).
		Style(
			s.Width(s.Fill),
			s.Height(gitNavRowHeight),
			s.Padding(0, 8),
			s.Gap(8),
			s.Radius(radiusControl),
			s.Align(s.Center),
			s.Justify(s.Start),
			s.NoShrink(true),
			ui.Animate(motionMicro),
			s.Background(func() s.Color {
				switch {
				case activeFn():
					return a.currentPalette().glassSelected
				case hovered.Get():
					return a.currentPalette().glassHover
				default:
					return s.Transparent
				}
			}),
		).OnHover(hovered.Set).OnClick(onClick).Children(func() {
		chromeIconBound(icon, 13, func() s.Color {
			if activeFn() {
				return a.activeAccent()
			}
			return a.vibrancyInk(hovered.Get())
		})
		ui.Text(label).Style(
			s.FontSize(smallFontSize),
			s.FontWeight(func() s.Weight {
				if activeFn() {
					return 600
				}
				return 400
			}),
			s.TextColor(func() s.Color {
				if activeFn() || hovered.Get() {
					return a.currentPalette().text
				}
				return a.vibrancyInk(false)
			}),
			s.SingleLine(true),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
		)
		if badge != nil {
			badge()
		}
	})
}

func (a *App) gitCollapsibleHeader(title string, countFn func() int, openSig *ui.Signal[bool], onToggle func()) {
	hovered := ui.NewSignal(false)
	ui.ButtonBase().Role(ui.RoleButton).Label(title).
		Style(
			s.Width(s.Fill),
			s.Height(24),
			s.Padding(0, 6),
			s.Gap(4),
			s.Radius(radiusSmall),
			s.Align(s.Center),
			s.Justify(s.Start),
			s.NoShrink(true),
			s.Background(func() s.Color {
				if hovered.Get() {
					return a.currentPalette().glassHover
				}
				return s.Transparent
			}),
		).OnHover(hovered.Set).OnClick(onToggle).Children(func() {
		chromeIconDynamic(func() chromeIcon {
			if openSig.Get() {
				return symChevronDown
			}
			return symChevronRight
		}, 10, func() s.Color { return a.currentPalette().muted })
		ui.Text(title).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.SingleLine(true),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
		)
		ui.Text(func() string {
			return fmt.Sprint(countFn())
		}).Style(
			s.FontSize(refChipFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.NoShrink(true),
		)
	})
}

func (a *App) gitLocalBranchesSection() {
	r := &a.review
	ui.Show(func() bool {
		r.revSig.Get()
		return len(r.refs.Local) > 0
	}, func() {
		a.gitCollapsibleHeader(locales.GitLocalBranches(), func() int {
			r.revSig.Get()
			return len(r.refs.Local)
		}, r.localOpenSig, func() {
			r.setLocalOpen(!r.localOpenSig.Peek())
		})
		ui.Show(r.localOpenSig, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []review.BranchInfo {
					r.revSig.Get()
					return r.refs.Local
				}, func(b review.BranchInfo) string {
					return b.Name
				}, func(b review.BranchInfo) {
					a.gitBranchRowView(b, false)
				})
			})
		})
	})
}

func (a *App) gitRemoteBranchesSection() {
	r := &a.review
	ui.Show(func() bool {
		r.revSig.Get()
		return len(r.refs.Remote) > 0
	}, func() {
		a.gitCollapsibleHeader(locales.GitRemoteBranches(), func() int {
			r.revSig.Get()
			return len(r.refs.Remote)
		}, r.remoteOpenSig, func() {
			r.setRemoteOpen(!r.remoteOpenSig.Peek())
		})
		ui.Show(r.remoteOpenSig, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []review.BranchInfo {
					r.revSig.Get()
					return r.refs.Remote
				}, func(b review.BranchInfo) string {
					return b.Name
				}, func(b review.BranchInfo) {
					a.gitBranchRowView(b, true)
				})
			})
		})
	})
}

func (a *App) gitBranchRowView(b review.BranchInfo, remote bool) {
	r := &a.review
	h := &a.history
	activeFn := func() bool {
		h.revSig.Get()
		return r.sectionSig.Get() == gitSectionHistory && h.scope == review.LogRef && h.ref == b.Name
	}
	hovered := ui.NewSignal(false)
	ui.Row().Key(b.Name).
		Style(
			s.Width(s.Fill),
			s.Height(gitRefRowHeight),
			s.Padding(0, 8, 0, 14),
			s.Gap(6),
			s.Radius(radiusControl),
			s.Align(s.Center),
			s.NoShrink(true),
			s.Background(func() s.Color {
				switch {
				case activeFn():
					return a.currentPalette().glassSelected
				case hovered.Get():
					return a.currentPalette().glassHover
				default:
					return s.Transparent
				}
			}),
		).Label(b.Name).Tooltip(b.Name).
		OnHover(hovered.Set).
		OnClick(func() {
			a.openGitHistory(review.LogRef, b.Name)
		}).
		ContextMenu(func(m *ui.Menu) {
			a.refContextMenu(m, b.Name, b.Current)
		}).
		Children(func() {
			if remote {
				chromeIconBound(symRemote, 12, func() s.Color {
					if activeFn() {
						return a.activeAccent()
					}
					return a.currentPalette().muted
				})
			} else if b.Current {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(a.activeAccent))
			} else {
				chromeIconBound(symGit, 11.5, func() s.Color {
					if activeFn() {
						return a.activeAccent()
					}
					return a.currentPalette().muted
				})
			}
			ui.Text(b.Name).Style(
				s.FontSize(smallFontSize),
				s.FontWeight(func() s.Weight {
					if b.Current || activeFn() {
						return 600
					}
					return 400
				}),
				s.TextColor(func() s.Color {
					if activeFn() || b.Current || hovered.Get() {
						return a.currentPalette().text
					}
					return a.vibrancyInk(false)
				}),
				s.SingleLine(true),
				s.Grow(1),
				s.Shrink(1),
				s.MinWidth(0),
			)
			if !remote && (b.Ahead > 0 || b.Behind > 0) {
				ui.Text(fmt.Sprintf("↑%d ↓%d", b.Ahead, b.Behind)).Style(
					s.FontSize(refChipFontSize),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				)
			}
		})
}

func (a *App) gitTagsSection() {
	r := &a.review
	h := &a.history
	ui.Show(func() bool {
		r.revSig.Get()
		return len(r.refs.Tags) > 0
	}, func() {
		a.gitCollapsibleHeader(locales.GitTags(), func() int {
			r.revSig.Get()
			return len(r.refs.Tags)
		}, r.tagsOpenSig, func() {
			r.setTagsOpen(!r.tagsOpenSig.Peek())
		})
		ui.Show(r.tagsOpenSig, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []review.TagInfo {
					r.revSig.Get()
					return r.refs.Tags
				}, func(t review.TagInfo) string {
					return t.Name
				}, func(t review.TagInfo) {
					activeFn := func() bool {
						h.revSig.Get()
						return r.sectionSig.Get() == gitSectionHistory && h.scope == review.LogRef && h.ref == t.Name
					}
					hovered := ui.NewSignal(false)
					ui.Row().Key(t.Name).Style(
						s.Width(s.Fill),
						s.Height(gitRefRowHeight),
						s.Padding(0, 8, 0, 14),
						s.Gap(6),
						s.Radius(radiusControl),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color {
							switch {
							case activeFn():
								return a.currentPalette().glassSelected
							case hovered.Get():
								return a.currentPalette().glassHover
							default:
								return s.Transparent
							}
						}),
					).Label(t.Name).Tooltip(t.Name).
						OnHover(hovered.Set).
						OnClick(func() {
							a.openGitHistory(review.LogRef, t.Name)
						}).
						ContextMenu(func(m *ui.Menu) {
							a.refContextMenu(m, t.Name, false)
						}).
						Children(func() {
							chromeIconBound(symTag, 11.5, func() s.Color { return a.currentPalette().warning })
							ui.Text(t.Name).Style(
								s.FontSize(smallFontSize),
								s.SingleLine(true),
								s.Grow(1),
								s.Shrink(1),
								s.MinWidth(0),
								s.TextColor(func() s.Color {
									if activeFn() || hovered.Get() {
										return a.currentPalette().text
									}
									return a.vibrancyInk(false)
								}),
							)
							ui.Text(t.Short).Style(
								s.Font("monospace"),
								s.FontSize(refChipFontSize),
								s.TextColor(func() s.Color { return a.currentPalette().muted }),
								s.NoShrink(true),
							)
						})
				})
			})
		})
	})
}

func (a *App) gitStashesSection() {
	r := &a.review
	h := &a.history
	ui.Show(func() bool {
		r.revSig.Get()
		return len(r.refs.Stashes) > 0
	}, func() {
		a.gitCollapsibleHeader(locales.GitStashes(), func() int {
			r.revSig.Get()
			return len(r.refs.Stashes)
		}, r.stashesOpenSig, func() {
			r.setStashesOpen(!r.stashesOpenSig.Peek())
		})
		ui.Show(r.stashesOpenSig, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []review.StashInfo {
					r.revSig.Get()
					return r.refs.Stashes
				}, func(st review.StashInfo) string {
					return st.Ref
				}, func(st review.StashInfo) {
					selectedFn := func() bool {
						return st.Hash == h.selectedSig.Get()
					}
					hovered := ui.NewSignal(false)
					ui.Row().Key(st.Ref).Style(
						s.Width(s.Fill),
						s.Height(gitRefRowHeight),
						s.Padding(0, 8, 0, 14),
						s.Gap(6),
						s.Radius(radiusControl),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color {
							switch {
							case selectedFn():
								return a.currentPalette().glassSelected
							case hovered.Get():
								return a.currentPalette().glassHover
							default:
								return s.Transparent
							}
						}),
					).Label(st.Subject).Tooltip(st.Ref + " · " + st.Subject).
						OnHover(hovered.Set).
						OnClick(func() {
							a.selectCommit(review.Commit{
								Hash:    st.Hash,
								Short:   st.Short,
								Subject: st.Subject,
								When:    st.When,
							}, "")
						}).
						Children(func() {
							chromeIconBound(symStash, 11.5, func() s.Color { return a.currentPalette().muted })
							ui.Text(stashDisplaySubject(st.Subject)).Style(
								s.FontSize(smallFontSize),
								s.SingleLine(true),
								s.Grow(1),
								s.Shrink(1),
								s.MinWidth(0),
								s.TextColor(func() s.Color {
									if selectedFn() || hovered.Get() {
										return a.currentPalette().text
									}
									return a.vibrancyInk(false)
								}),
							)
							ui.Text(st.Ref).Style(
								s.Font("monospace"),
								s.FontSize(refChipFontSize-1),
								s.TextColor(func() s.Color { return a.currentPalette().muted }),
								s.NoShrink(true),
							)
						})
				})
			})
		})
	})
}

func (a *App) gitWorktreesSection() {
	r := &a.review
	ui.Show(func() bool {
		r.revSig.Get()
		return len(r.worktrees) > 1
	}, func() {
		a.gitCollapsibleHeader(locales.WorktreesLabel(), func() int {
			r.revSig.Get()
			return len(r.worktrees)
		}, r.wtSectionOpenSig, func() {
			r.setWorktreesSectionOpen(!r.wtSectionOpenSig.Peek())
		})
		ui.Show(r.wtSectionOpenSig, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []review.Worktree {
					r.revSig.Get()
					return r.worktrees
				}, func(wt review.Worktree) string {
					return wt.Path
				}, func(wt review.Worktree) {
					title := wt.Branch
					if title == "" {
						title = locales.DetachedAt(wt.Head)
					}
					hovered := ui.NewSignal(false)
					ui.Row().Key(wt.Path).Style(
						s.Width(s.Fill),
						s.Height(gitRefRowHeight),
						s.Padding(0, 8, 0, 14),
						s.Gap(6),
						s.Radius(radiusControl),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color {
							if hovered.Get() {
								return a.currentPalette().glassHover
							}
							return s.Transparent
						}),
					).Label(title).Tooltip(shortenProjectPath(wt.Path)).
						OnHover(hovered.Set).
						OnClick(func() {
							if !wt.Current {
								a.openWorktree(wt.Path)
							}
						}).
						Children(func() {
							chromeIconBound(symWorktrees, 11.5, func() s.Color {
								if wt.Current {
									return a.activeAccent()
								}
								return a.currentPalette().muted
							})
							ui.Text(title).Style(
								s.FontSize(smallFontSize),
								s.FontWeight(func() s.Weight {
									if wt.Current {
										return 600
									}
									return 400
								}),
								s.SingleLine(true),
								s.Grow(1),
								s.Shrink(1),
								s.MinWidth(0),
								s.TextColor(func() s.Color {
									if wt.Current || hovered.Get() {
										return a.currentPalette().text
									}
									return a.vibrancyInk(false)
								}),
							)
							if wt.Current {
								ui.Text(locales.CurrentWorktree()).Style(
									s.FontSize(refChipFontSize),
									s.TextColor(a.activeAccent),
									s.NoShrink(true),
								)
							}
						})
				})
			})
		})
	})
}

func stashDisplaySubject(subject string) string {
	for _, prefix := range []string{"WIP on ", "On "} {
		if rest, ok := strings.CutPrefix(subject, prefix); ok {
			if _, msg, found := strings.Cut(rest, ": "); found && msg != "" {
				return msg
			}
		}
	}
	return subject
}

func (a *App) refContextMenu(m *ui.Menu, name string, isCurrent bool) {
	m.Item(locales.GitViewBranchHistory()).OnClick(func() {
		a.openGitHistory(review.LogRef, name)
	})
	if !isCurrent {
		m.Item(locales.GitCompareWithBranch()).OnClick(func() {
			a.compareWithBranch(name)
		})
	}
	m.Separator()
	m.Item(locales.GitCopyBranchName()).OnClick(func() {
		a.copyText(name)
		a.tell(toast{tone: toneInfo, title: locales.CopiedToClipboard(), detail: name})
	})
}
