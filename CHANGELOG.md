# Changelog

## 0.3.2

- Redesigned the Git page into a full-stage **Git Workspace** inspired by Fork, JetBrains Git Log, and Sublime Merge, with a dedicated Liquid Glass **Repository Navigator** sidebar (branch status card with upstream `↑↓` tracking and clickable uncommitted shortcut, Workspace views, and collapsible Local Branches, Remotes, Tags, Stashes, and Worktrees with context menus).
- Added a native vector **DAG Commit Graph** (`internal/app/commitgraph.go`) with smooth Bezier swimlanes, hollow merge nodes, a highlighted `HEAD` node, color-coded ref badges (`HEAD`, local, remote, tag), commit search (message, author, or hash), branch/ref scope filtering, a virtual `Working Tree` status row, and a resizable **Commit Inspector** with clickable hash copy, diff stats, clickable parent-commit navigation, and filterable flat/tree changed files alongside the diff viewer.
- Added a dedicated full-height **Changes & Review Workspace** featuring a `44px` summary/control bar (roomy Review / Uncommitted / Branch switcher, inline branch picker, progress bar, total `+A −D` stats, and batch review actions), a filterable flat/tree changed file list, and a summary overview card.
- Extended the read-only Git data layer (`internal/review`: `ReadRefs`, `BranchesFromRefs`, `LogFiltered` excluding internal `refs/perch/review/` snapshots, and enriched `CommitDetail` metadata, all keeping `GIT_OPTIONAL_LOCKS=0`), and added full English and Simplified Chinese locales.

## 0.3.1

- Fixed Dark Mode freezing in Light appearance after mount by registering Perch's light and dark theme pairs via `Context.SetThemes` (restoring automatic macOS system appearance and in-app Light/Dark/System switching), made paper grain reactive across theme and appearance changes, and applied appearance updates before refreshing windows.
- Added direct single-file opening (`⌘O` Open File…, `⌘⌥O` Open Folder…, Welcome screen button, Command Palette, drag-and-drop onto Welcome and Main windows, and standalone opening for macOS Finder double-click / Open With outside open workspaces) with atomic saves, `⌘⇧T` reopen, image/SVG support, and proper traffic-light clearance when the sidebar is hidden.
- Added macOS default file associations (**Settings → File Types**) via pure-Go Launch Services integration (`internal/fileassoc`), expanded `CFBundleDocumentTypes` for Markdown, Go, YAML, JSON, TOML, TypeScript, Python, Rust, Shell, SQL, HTML/CSS, and more, plus custom extension support and automatic restoration of prior default handlers when toggled off.
- Replaced the tab bar's raw-text `+` button with a geometrically centered native SF Symbol (`plus` / Lucide SVG fallback) at unified `28px` control height with its `⌘N` shortcut tooltip.

## 0.3.0

- Migrated the entire UI to MyGo 1.0 retained signal architecture and shipped the **Tahoe Editorial** Liquid Glass redesign: full-height translucent sidebar, compact `42px` horizontal pill tab bar, `30px` breadcrumb bar, frosted bottom-right Micro-HUD, and spring motion tokens.
- Redesigned Preferences as a top-centered native macOS icon-toolbar window and introduced 6 dual-mode themes (**Alabaster**, **Editorial**, **Nordic**, **Rosé**, **Matcha**, **Noir**) with live theme previews and accent color swatches (legacy `perch`/`paper`/`warm` settings migrate automatically).
- Added built-in zero-dependency Go (`go/format`) and JSON formatting, LSP `textDocument/formatting` (`⌘⇧I`, single-step undo), and a redesigned managed Language Servers center grouped into Built-in, Ready, Recommended one-click install, and collapsible More Languages.
- Added smart `⌘N` Untitled Scratchpad (works with or without an open folder, inline language bar, paste auto-detection, clickable Micro-HUD language switcher, smart filename extension on save) plus `⌘⌥N` inline file-tree create and rename.
- Added Inline Diff Lens (`⌘⌥D`), unified `⌘K` Command Palette (`@`/`#`/`:`/`>` prefixes), optional code minimap, bracket pair colors, and smooth caret.
- Included community contributions: Open in Browser for HTML files (`#6`), tab context menu close-all crash fix (`#7`), and expanded tool `PATH` for Git commands with ref-resilient Git metadata fallback when clean filters are missing (`#8`).
- Introduced the new **Obsidian Silver Titanium** optical bar prism app icon (`resources/icon.png` and embedded Retina `internal/app/assets/icon-128.png`).

## 0.2.3

- Replaced the legacy external update dialog with a native inline software update experience inside **Settings → Updates** (live status card, Markdown release notes, download progress bar, one-click restart to update, automatic check/download preferences, and a built-in `perch` CLI PATH toggle).
- Redesigned the Settings center into 5 balanced pages (**Appearance**, **Editor & Reading** with a live Go typography preview, **Language Servers**, **Shortcuts**, and **Updates**) with clean three-layer tonal depth, unified pill controls, and aligned icon-first navigation.
- Introduced Perch's new obsidian Liquid Glass `P` flagship app icon (`resources/icon.png`), embedded Retina UI icon, matching geometric monochrome brand mark, and a new default **Perch** theme (Obsidian & Sapphire in Dark, Optical Crystal & Sapphire in Light) alongside **Paper** and **Warm**.
- Updated `README.md`, `README.zh-CN.md`, and all light/dark repository screenshots to showcase the latest interface and shortcuts.

## 0.2.2

- Added `perch` CLI support for opening folders, files, and exact `file:line[:col]` locations (`perch .`, `perch path/to/file:120:5`, multiple arguments, `-g`/`--goto`, `--`, `--cwd`, `-h`/`--help`, `-v`/`--version`), with UTF-8 column conversion, symlink-aware deepest-window matching, automatic Git repository root discovery (including worktrees and submodules), and async session-restore protection.
- Added **Perch → Install 'perch' Command in PATH** / **Uninstall 'perch' Command from PATH** menu actions on macOS, Linux, and Windows, installing a non-blocking launcher script without overwriting third-party binaries.
- Unified macOS Dock/Finder drag-and-drop routing with the same smart project-root discovery, symlink matching, and empty-window reuse while preserving literal filenames containing colons.

## 0.2.1

- Added native zero-webview in-app auto-updater powered by MyGo (`plugins/updater/native`) with Ed25519 signature verification and binary delta updates via GitHub Releases.
- Added **Check for Updates…** to the `Perch` application menu and a dedicated **Updates** page in Settings with automatic check and background download toggles, plus a subtle update indicator badge when a newer release is available.

## 0.2.0

- Native macOS Liquid Glass UI with live-switchable Glass, Sidebar, and Solid materials, SF Symbols, unified 32px controls, elastic tabs with overflow menu, and live `.git/HEAD` branch pill.
- Terminal-grade floating island split panes (`⌘D` right / `⌘⇧D` down) with autonomous per-pane tab strips, Quick Open on new splits, shared file buffers, directional focus (`⌘⌥←/→/↑/↓`), Zoom (`⌘⇧↩`), proportional Equalize (`⌘⇧=`), cascade `⌘W`, and drag-to-split.
- Built-in LSP diagnostics and completion (`⌃Space` and typing) with lazy server startup and idle shutdown.
- Markdown 3-mode (Preview / dual-island Split / Source), Table of Contents jump, and caret whole-word highlighting.
- Compact directory tree and Hide Reviewed filter in Git Changes, diff layout toggle, project search path filters, linked Git worktree switcher, and macOS Dock drag-and-drop open.
