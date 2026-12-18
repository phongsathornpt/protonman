# Protonman Desktop

Protonman Desktop is a native Gio frontend for the existing Protonman runtime. It does not embed a second agent loop. The Desktop starts or connects to `protonman --acp` and drives sessions through Agent Client Protocol (ACP) JSON-RPC over stdio.

## Architecture

```text
protonman-desktop-gio (Gio)
  UI + reducer-owned presentation state
            |
            | ACP JSON-RPC / stdio
            v
      protonman --acp
            |
   sessions / models / tools
   memory / goals / TODO
   subagents / permissions / MCP
```

The CLI runtime remains the source of truth for execution. Desktop-owned state is limited to presentation state and client preferences such as the MCP server definitions supplied to ACP sessions.

## ACP agent

Desktop drives exactly one supervised ACP process: `protonman --acp`.
`PROTONMAN_BINARY` overrides the bundled Protonman executable for local
development. There is no multi-agent selection, no third-party ACP support,
and no `PROTONMAN_ACP_AGENTS_JSON` override: Proton Desktop and the Proton CLI
are the only supported runtime.

## Session behavior

Desktop can keep multiple ACP sessions visible while work continues in the background. Session lifecycle is projected as `queued`, `running`, `waiting_permission`, `waiting_user`, `paused`, `completed`, or `failed`.

If the ACP subprocess exits, Desktop reconnects with bounded retry behavior and resumes known sessions. An interrupted in-flight prompt is never replayed automatically because a tool may already have produced side effects before the disconnect.

## Projects and folders

Desktop navigation is project-first. A project is a Desktop-owned collection of
folders; conversations remain owned by the Protonman ACP process and are shown
inside a multi-project sidebar tree. Each project expands and collapses
independently; the active project is auto-expanded and explicit per-project
expansion choices are remembered. A global Pinned section at the top collects
pinned conversations across projects. Search and status filters switch the
sidebar to a flat cross-project result list, with project context shown on each
session row. Existing sessions are migrated into a project derived from their
workspace path.

A project can contain multiple folders. The primary folder is sent as ACP
`cwd`; remaining available folders are sent as `additionalDirectories` only
when the connected agent advertises that session capability. Agents without
that capability receive the primary folder only, and Desktop reports this when
creating the session. Folder paths are retained in Desktop preferences when a
checkout is temporarily unavailable, but Desktop refuses to execute a session
until its primary folder exists again.

Desktop calls optional ACP session-list and session-resume methods only when
the agent advertises those capabilities. Agents without session listing use
Desktop's locally retained sessions.

Project identity is separate from Protonman's workspace key. Workspace-keyed
runtime state such as memories and checkpoints remains unchanged by the
project navigation layer.

## Appearance

The desktop theme system uses Catppuccin palettes: System (follows OS
appearance, Latte in light mode and Mocha in dark mode), Latte, Frappe,
Macchiato, and Mocha. The accent color is Catppuccin Mauve (`#8839ef` in Latte,
`#cba6f7` in Mocha). Legacy persisted values migrate on read: `macos-light` and
`slate-light` resolve to Latte; `macos-dark` and `slate-dark` resolve to Mocha.
Theme choices are applied immediately from settings and saved to preferences.

## Workspace shell

The main pane uses a compact unified workspace header spanning the conversation
and the right activity bar. The sidebar owns the Protonman brand, project
identity, and conversation tree, with a quiet footer for Settings and the live
ACP connection state; the header owns the active conversation title/workspace,
agent and connection state, settings, and the activity-bar toggle
(`Cmd/Ctrl+I`). While the selected session is busy the header replaces the
connection pill with a `Working` status indicator.

The window uses client-side decorations: the OS title bar is disabled and the
workspace header provides the drag region plus minimize, maximize/restore, and
close controls. macOS uses left-aligned traffic lights over the sidebar and
reserves the sidebar/workspace title strips for dragging; other platforms use
right-aligned header controls. Double-clicking a title drag region toggles
maximize/restore.

The vertical dividers beside the sidebar and docked right bar are draggable
splitter handles with a horizontal-resize cursor. Users can widen or narrow the
left and right panes (sidebar 180–360dp, right bar 280–520dp); the conversation
column takes the remaining space and always keeps at least 420dp.

### Right activity bar

The right bar is a flat side panel flush with the window edge. Its Overview
header shows the `Overview` title, a three-dot menu that opens `Customize
Sections` with checkmarks to show or hide the `Tools`, `Terminal`, and
`Inspector` sections, and maximize/close controls. There is no panel-wide
search field.

The Overview page presents `Review` (with aggregate diff line stats when
available), `Terminal` (starts a new session terminal), and `Plugins` quick
actions. Recent tool rows follow directly beneath the quick actions with no
separate `Tools` heading; the `Tools` title lives once on the Review view
header row. Terminal and Inspector stay collapsible sections with muted title
pills; empty or hidden sections are omitted; expanded sections show up to four
recent items and a `See all` action only when more items exist. The `Inspector`
section previews the active goal, task plan progress, and memory and skill
counts, linking into the matching Inspector tab.

Every focused view replaces the overview with its own single compact header row
rather than stacking a tab strip above the content. Headers use dedicated
maximize/restore icons, and below 304dp the `Overview` back button and terminal
`+ New` action collapse to icon-only controls so the selector keeps usable
width:

- `Review` (`tools`): `Overview` back button, the `Tools` title, an
  All/Running/Failed filter dropdown with counts, maximize/close; lists session
  tool calls with duration, inline output/diff detail, copy, and Show in
  transcript.
- `Terminal`: `Overview` back button, a terminal selector dropdown (status dot
  and title), `+ New`, a kebab action menu (Restart, Clear, Kill, Close
  terminal; Kill is disabled for exited shells), maximize/close; the PTY
  viewport starts directly below with VT rendering, keyboard input,
  copy/paste, bounded scrollback, and resize.
- `Inspector`: `Overview` back button, a Plan/Memory/Skills dropdown,
  maximize/close; embeds the existing Plan (Goal + Task Plan), Memory, and
  Skills panels.

Layout state is persisted per session in desktop preferences (open state,
width, active view, tool filter, section collapse and visibility state, active
terminal, inspector tab, expanded tools). New sessions start closed; the first
live tool activity during a busy turn auto-opens the overview unless the user
explicitly closed the bar. Terminal processes and scrollback are runtime-only
and never persisted; session deletion and app shutdown terminate their process
trees. The local terminal is separate from ACP reverse-request terminal
handlers used by the agent.

The active session's Goal and TODO progress are shown in the Overview
inspector previews rather than as a separate strip under the workspace header,
matching the Phase 1 reference layout. The Goal is not repeated inside the
composer.

## Composer context

The desktop composer uses a compact options toolbar along the bottom of the
composer for model, reasoning effort, permission mode, and skills, with the
editor above it. The desktop composer supports file and directory `@` mentions
plus delegated-agent mentions for `strength`, `agility`, and `intelligence`
(universal is never offered as a child agent). Agent mentions appear as
removable chips above the editor while the prompt keeps the existing
requested-subagent directive.

The `Skills` control opens a picker backed by the existing
`protonman/session/skills/toggle` control, showing active state and descriptions
for discovered skills.

Images can be attached with the toolbar picker, by pasting from the clipboard,
or by dragging and dropping onto either the conversation timeline or the
composer. Hovering either drop target fades in one shared borderless overlay
over the conversation pane with a short ease-out transition: a soft radial
primary spotlight is centered on the conversation column and fades to
transparent at the edges without drawing any frame, the composer dissolves its
own rings into a soft tinted surface, and a single borderless hint card floats
in the center of the conversation pane (collapsing to a single-line capsule on
narrow panes) reading
"Drop images anywhere / Release to attach to your message in the timeline or
composer". Both routes feed the same composer attachment pipeline (dropping on
the timeline attaches images to the next prompt). All paths share one bounded
image pipeline: attachments
render as removable thumbnail chips, are validated against Protonman's image
size and dimension limits, allow up to four images per prompt, are deduplicated
per batch, clean up temporary clipboard/drop files, and persist with each
session draft. Partial batch failures report a concise summary without
discarding valid images. Image-only prompts are supported.

Clipboard paste is available on macOS, Linux, and Windows and classifies mixed
clipboard content as local image files, then raw image data, then plain text;
unsupported file lists fall back to text. The toolbar picker uses the native
file dialog on macOS and Windows, and `zenity`/`kdialog` on Linux.

External drag-and-drop is supported on macOS (AppKit pasteboard) and Linux (X11
XDND and Wayland `wl_data_device`), with hit-test targets and hover overlays for
both the timeline and composer. On Windows, drag-and-drop is not part of this
slice; the toolbar picker and clipboard paste remain available there. Native
drop support lives in the vendored `third_party/gioui` fork pinned from the root
`go.mod`; see `third_party/gioui/PATCHES.md` for the upstream base and patched
files.

## Settings

Settings opens as a centered modal with sidebar navigation for General, Authentication, Model Providers, MCP Integrations, and About. The modal is fluid up to 1024x760 and collapses its master-detail editors into list-to-editor drill-in navigation below 820dp.

General exposes the Catppuccin theme swatches. Authentication shows the ACP auth/status state and reported accounts, lets the user refresh status, sign in with any advertised authentication method, and sign out when the agent advertises logout. Terminal methods launch the configured agent invocation in an interactive terminal and query auth/status when it exits; the top bar also surfaces a Sign in action whenever the agent reports `unauthenticated`. Provider and MCP editors keep explicit Save/Cancel actions. Saving a provider keeps its editor open, shows Saving… while the write is in flight and Saved after success, and leaves failures inline so Save can be pressed again; the API key field clears after a successful save. Leaving a dirty editor, switching tabs, closing the modal, or pressing Escape surfaces an inline Stay/Discard unsaved-changes bar first. MCP arguments and environment variable names are edited as readable line-based text and converted back to the stored string lists; environment values are still read from the Protonman process environment and never persisted. Reconnect ACP remains in a sticky footer on the MCP page.

## Permissions

ACP reverse requests are rendered inline and added to a cross-session permission inbox. Permission decisions are returned using the original JSON-RPC request ID and ACP permission option ID.

Permission and question requests share unified structured request cards with
monospace command blocks, copy actions, and clear primary/secondary actions.
Question cards follow the Antigravity interaction model: the current question
renders above the composer as a flat numbered list, with the recommended answer
listed first and labeled `(Recommended)`, an inline `Other (write your answer)`
row as the last option, and right-aligned Skip / Submit (or Next/Back for
multi-question interviews) controls. The header carries collapse and close
actions; collapsing leaves just the question line, while close cancels the
questionnaire. The composer stays editable while a question is open and sending
a new message automatically declines and supersedes the open question. Digit
keys select options (or focus the Other field), arrow keys move between bundled
questions, Enter advances or submits, and Escape skips/declines. Permission
modes are Ask (default), Plan (read-only), and Always Approve.

## Tool and subagent activity

Tool calls are normalized into reducer-owned timeline items keyed by `toolCallId`
rather than appended as raw log text. Consecutive tool calls and delegated-agent
updates are grouped into collapsible Activity cards in the transcript. Cards
open expanded by default, summarize operations in the reference phrasing
(`Explored N files`, `ran N commands`, `edited N files`) with elapsed time, and
render nested steps with a left border and per-step timing. Legacy persisted
`Historical tool <name> result:` messages replayed during `session/load` are
recognized as historical tool items: they render as standalone compact
disclosure rows with a one-line monospace preview, expanding inline to
tab-aligned output instead of raw assistant prose.
Delegated agents are rendered as STRENGTH, AGILITY, and INTELLIGENCE
participants from structured Protonman ACP updates. Child sessions' tool-call
updates are projected as nested progress steps with step counts under the
owning subagent instead of being mixed into the parent transcript. Live
thinking, activity summaries, and the Working indicator use a subtle animated
shimmer while work is in progress.

Assistant responses render fenced code blocks as compact bordered cards with a
copy overlay, and blockquote groups as primary-tinted callout cards. When the
transcript is scrolled away from the end, a bottom fade and floating
jump-to-bottom control appear centered above the composer without shifting the
transcript layout.

## Goal, TODO, and memory

Desktop reads durable session context through typed Protonman ACP extensions:

- `protonman/session/context` for active Goal and revisioned TODO state
- `protonman/session/memory` for workspace memory and global preferences
- `protonman/session/memory/forget` to permanently remove wrong or harmful memory

The inspector is hidden by default and can be opened from the shared workspace
header or Cmd/Ctrl+I; when visible it docks beside the conversation if space
allows and otherwise takes over the pane. It shows a persistent session summary
header with goal/TODO progress, active model/reasoning, permission mode, and
agent/connection status above its Plan, Memory, and Skills tabs. The Plan tab shows the Goal and Task Plan only;
model/reasoning/mode controls live in the composer, so the inspector does not
duplicate a runtime editor. Memory inspection is read-only. Opening the
inspector does not record memory usage or trigger extraction.

Forgetting is a separate capability because it changes future model behavior. The
workspace key is resolved server-side from the session, so a client can only
forget memory for the workspace its session is bound to. Workspace scope is the
default; global scope must be requested explicitly because it changes
cross-project behavior.

## ACP protocol coverage

Desktop is a full ACP v1 client for the pinned schema baseline. It advertises client capabilities for filesystem read/write, terminals, plan updates, form and URL elicitation, notices, compaction, boolean config options, terminal authentication where the platform supports interactive terminals, and subagents. It handles reverse requests for permissions, filesystem access, terminals, and elicitation, and sends `session/cancel` and `$/cancel_request` as protocol notifications.

Session lifecycle uses standard ACP methods when advertised: `session/new`, `session/load`, `session/resume`, paginated `session/list`, `session/delete`, `session/close`, `session/options`, `session/set_title`, `session/set_mode`, `session/set_config_option`, and `session/update` subtrees (message/thought/tool content including diff/terminal/session variants, plans, modes, config options, notices, usage, available commands, session info updates, compaction, subagents, and session-directed messages). Authentication uses `authenticate`, `auth/status`, `logout`, and `auth/status_update`, with both agent and terminal auth methods exposed in the Authentication settings page; URL elicitations handle `elicitation/complete`.

## Runtime controls

Desktop updates runtime settings through standard ACP methods when available:

- `session/set_config_option` for select and boolean (`type: "boolean"`) options such as model, reasoning, low concurrency, permission mode, and auto-approve
- `session/set_mode` for session modes
- `session/options` for standard runtime/config discovery and refresh

Protonman-specific controls continue to use underscore-prefixed extensions when ACP has no equivalent: `_protonman/session/runtime`, `_protonman/session/context`, `_protonman/session/memory`, `_protonman/session/skills`, and provider-scoped `_protonman/session/set_model` for cross-provider moves. Provider/model and low-concurrency changes rebuild future-turn conversation state through the CLI composition root. Runtime changes are rejected while that session has an active prompt.

## MCP integrations

Desktop can persist client-owned stdio MCP definitions containing:

- name
- command
- argument list
- environment variable names

Environment values are never persisted; they are resolved from the Protonman process environment when ACP payloads are built. The definitions are sent using standard ACP `mcpServers` fields on `session/new`, `session/load`, and `session/resume`. Updating MCP configuration for existing sessions requires an explicit ACP reconnect. Desktop refuses that reconnect while any session is active so a running tool call is not interrupted just to apply configuration.

## Native notifications

Native desktop notifications are not yet implemented by the Gio client. Permission,
completion, and failure events remain visible in the session timeline and permission
inbox; notification parity is tracked separately.

## UI glyphs

Desktop chrome icons are Gio vector paths rendered from the shared `uikit` icon
set, including request-card status indicators, todo state, and option
selection controls. Portable Unicode is limited to punctuation and text hints;
no external font asset is downloaded or bundled. IBM Plex Sans and JetBrains
Mono are embedded for UI and code text; Thai text falls back to installed
Sukhumvit Set, Thonburi, or Noto Sans Thai faces in both proportional and
monospace roles.

## Build

Desktop is guarded by the `desktop` build tag so normal CLI builds do not acquire GUI dependencies.
The package remains importable without the tag for tooling compatibility, but
`gioui.Run` returns an explicit build-tag error until the desktop binary is
built with `-tags desktop`.

```sh
make test-desktop
make test-architecture-desktop
make desktop
make desktop-run
make desktop-gio
make desktop-gio-run
./bin/protonman-desktop-gio --version
```

The desktop binary supports `--version` and `--help` without starting the GUI,
so release smoke checks can verify the embedded tag without a display.

Release packaging builds the CLI/TUI and Desktop from the same Git tag/version
so the bundled ACP runtime and UI stay aligned. Desktop packages are published
as `protonman-desktop_<version>_<os>_<arch>.tar.gz` containing
`protonman-desktop-gio`, `run.sh`, and `libexec/protonman`; macOS also publishes
a `protonman-desktop_<version>_darwin_arm64.dmg` containing `Protonman.app`
(`Contents/MacOS/protonman-desktop-gio` plus
`Contents/MacOS/libexec/protonman`) and an `Applications` shortcut.

Linux desktop bundles also contain `dev.protonman.desktop` and its scalable SVG
icon; the desktop binary is linked with Gio app ID `dev.protonman.desktop` so
GNOME Wayland app_id and X11 WM_CLASS match the launcher entry. The canonical
app icon source is `packaging/linux/dev.protonman.desktop.svg`; Linux installs
use it directly, and macOS embeds `packaging/macos/AppIcon.icns` (generated from
that SVG) as `Contents/Resources/AppIcon.icns`.

Install the desktop app through the release installer with
`install.sh --desktop`, which creates the `protonman-desktop` launcher against
the bundled runtime. On Linux this also installs the GNOME/XDG application
entry and icon. On macOS you can instead open the DMG and drag `Protonman.app`
onto `Applications`. `scripts/package_macos_dmg.sh` builds and ad-hoc signs the
nested executables and `Protonman.app`, verifies the signature and DMG, and
`protonman-desktop-gio --version` reports `Protonman Desktop <version>` from
both the raw binary and the app bundle. Ad-hoc signing protects bundle
integrity but does not provide Developer ID trust or notarization, so Gatekeeper
may still require first-launch approval in System Settings → Privacy &
Security. For local development, `make install-desktop` installs the same
desktop launcher and Linux GNOME integration.

Sessions are also retained in Desktop's local session index. Newly created
sessions appear immediately and are resumed through the Protonman ACP process
after reconnect.

## Scope

The current Desktop milestone covers durable task/session UX, permissions, structured activity, workspace grouping, Goal/TODO/Memory inspection, runtime controls, MCP integrations, reconnect behavior, and portable desktop chrome. Native notifications remain a follow-up item.

Scheduled routines, remote runtime/SSH/sandbox targets, and a richer workspace runtime inspector remain follow-up work.
