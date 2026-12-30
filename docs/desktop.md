# Protonman Desktop

Protonman Desktop is a pure-Go (`CGO_ENABLED=0`) **MyGo Native UI** frontend (`github.com/egoist/mygo v1.0.0-beta.19`, no external UI component library) for the existing Protonman runtime. It renders directly on the GPU (Metal on macOS, Vulkan on Linux, D3D11 on Windows) with no WebView, HTML, JS, or Swift/CGo bridge. The Desktop starts or connects to `protonman --acp` and drives sessions through Agent Client Protocol (ACP) JSON-RPC over stdio.

## Architecture

```text
protonman-desktop (MyGo Native UI, CGO_ENABLED=0)
  apps/desktop/internal/mygoui (pure native MyGo v1 Signal views + ui.Split + ui/command + ui/markdown + plugins/terminal)
  apps/desktop/internal/desktopview (framework-neutral viewmodel + RuntimeController port)
  apps/desktop/internal/controller (framework-neutral ACP state)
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

## ACP agents

Desktop drives the built-in supervised `protonman --acp` process by default, and
also supports optional local ACP CLI runtimes (**Antigravity** via `agy acp`,
**Claude Code** via `claude-agent-acp`, **Codex** via `codex-acp`), custom ACP
agent profiles saved in Desktop preferences, and `PROTONMAN_ACP_AGENTS_JSON`
overrides (`enabled` defaults to `true` when omitted; explicit `"enabled": false`
is respected). `PROTONMAN_BINARY` overrides the bundled Protonman executable
for local development.

Remote SSH host profiles and the remote directory picker remain implemented in
`apps/desktop/internal/ssh*` and `routes_remote.go`, while `SSHHostMenuEnabled`
is currently `false` in `viewmodel.go` to hide the SSH host switcher and Remote
settings tab in the UI.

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

The window uses a unified single-tier titlebar (`max(bar.Height, 44dp)`)
split across the three workspace panes with client-side decorations: traffic
lights on macOS (clearing the sidebar header, or the conversation header when
collapsed) or right-aligned window controls on Linux/Windows (clearing the
right pane header, or the conversation header when closed). The OS title bar
is disabled.

Each pane owns its header inside that single-tier strip:

- **Sidebar (252dp)**: `New Conversation`, `Home`, a collapsible
  `Pinned` list, a collapsible `Projects` tree with inline rename and delete
  confirmation, and a bottom-pinned Settings footer via `layout.DraggableSideNav`. Pressing `Cmd/Ctrl+K` or `Cmd/Ctrl+F` opens inline session search,
  and `F2` starts inline rename for the active session. The ACP connection
  status lives in the conversation header rather than the sidebar footer.
- **Conversation pane**: header drag region with the `session` title,
  `Home · agent · project · branch` breadcrumb (single-line ellipsis), a
  status pill (`Connected` / `Working` / `Sign in`), Settings button, and
  workspace pane toggle (`Cmd/Ctrl+I`), followed by the transcript and composer.
- **Right activity bar (360dp default)**: `overview` (active agent card for
  non-Protonman/multi-agent sessions, diff stats, Plugins shortcut, recent tool
  rows, Terminal launcher/list, Inspector preview for Goal/TODO/Memory/Skills,
  live Subagents stack, and clickable Skills toggles) and `terminal` (multiple
  interactive terminals per session via Ghostty `libghostty-vt` loaded via
  `purego` through `mygo/plugins/terminal`, wrapped around `terminalservice.Terminals`
  using `Options.Conn`). State is persisted per session; sessions open by default unless
  explicitly closed (`UserClosed`).

The vertical dividers beside the sidebar and workspace pane are draggable
splitter handles with a horizontal-resize cursor. Users can widen or narrow
the left and right panes (sidebar 180–360dp, right activity bar 280–640dp);
the conversation column takes the remaining space and always keeps at least
420dp.

The active session's Goal and TODO progress are shown in the inspector previews
rather than as a separate strip under the workspace header. The Goal is not
repeated inside the composer.

## Composer context

The desktop composer uses a compact options toolbar along the bottom of the
composer for model, reasoning effort, permission mode, and skills, with the
editor above it. The desktop composer supports file and directory `@` mentions plus
compatibility delegated-agent mentions (`strength`, `agility`, `intelligence`;
universal is never offered as a child agent) while the backend `_protonman/profiles`
and handoff contracts remain keyed to those profile IDs. Agent mentions appear
as removable chips above the editor while the prompt keeps the existing
requested-subagent directive.

The `Skills` control opens a picker backed by the existing
`protonman/session/skills/toggle` control, showing active state and descriptions
for discovered skills.

Images can be attached with the toolbar picker, by pasting from the clipboard,
or by dragging and dropping onto either the conversation timeline or the
composer. While a drag hovers either drop target, the conversation pane gains
the shared `primary/10` tint and the composer card highlights
with a `primary` border and `primary/15` surface tint; a centered image icon
and `Drop images to attach` label appear inside the highlighted card without
shifting layout. Both routes feed the same composer attachment pipeline (dropping on
the timeline attaches images to the next prompt). All paths share one bounded
image pipeline: attachments
render as removable thumbnail chips, are validated against Protonman's image
size and dimension limits, allow up to 8 images per prompt (`maxDraftAttachments`),
are deduplicated per batch, clean up temporary clipboard/drop files, and are
isolated per session draft. Partial batch failures report a concise summary without
discarding valid images. Image-only prompts are supported.

Clipboard paste is available on macOS, Linux, and Windows and classifies mixed
clipboard content as local image files, then raw image data, then plain text;
unsupported file lists fall back to text. The toolbar picker uses the native
file dialog on macOS and Windows, and `zenity`/`kdialog` on Linux.

External drag-and-drop, clipboard transfers, and native file dialogs are
provided directly by MyGo's desktop APIs (`mygo.Dialog.Open`,
`c.Clipboard().Data(...)`, `Element.OnFileDrop`).

## Settings

Settings opens as a centered modal with sidebar navigation for General, Agents
(Runtimes and Profiles sub-tabs), Authentication, Model Providers, MCP
Integrations, Permissions (Policy, Rules, and Safety sub-tabs), Projects, and
About. The Remote SSH tab is gated by `SSHHostMenuEnabled`. The modal is fluid
up to 1024x760 and collapses its master-detail editors into list-to-editor
drill-in navigation below 820dp.

General exposes the Catppuccin theme swatches. Authentication shows the ACP auth/status state and reported accounts, lets the user refresh status, sign in with any advertised authentication method, and sign out when the agent advertises logout. Terminal methods launch the configured agent invocation in an interactive terminal and query auth/status when it exits; the top bar also surfaces a Sign in action whenever the agent reports `unauthenticated`. Provider and MCP editors keep explicit Save/Cancel actions. Saving a provider keeps its editor open, shows Saving… while the write is in flight and Saved after success, and leaves failures inline so Save can be pressed again; the API key field clears after a successful save. Leaving a dirty editor, switching tabs, closing the modal, or pressing Escape surfaces an inline Stay/Discard unsaved-changes bar first. MCP arguments and environment variable names are edited as readable line-based text and converted back to the stored string lists; environment values are still read from the Protonman process environment and never persisted. Reconnect ACP remains in a sticky footer on the MCP page.

## Permissions

ACP reverse requests are rendered inline and added to a cross-session permission inbox. Permission decisions are returned using the original JSON-RPC request ID and ACP permission option ID.

Permission and question requests share unified structured request cards with
monospace command blocks, copy actions, and clear primary/secondary actions.
Question cards follow the reference interaction model: the current question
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

Environment values are never persisted; they are resolved from the Protonman process environment when ACP payloads are built. The definitions are sent using standard ACP `mcpServers` fields on `session/new`, `session/load`, and `session/resume`. Delegated child sessions intentionally receive an empty `mcpServers` array for credential and side-effect isolation. Updating MCP configuration for existing sessions requires an explicit ACP reconnect. Desktop refuses that reconnect while any session is active so a running tool call is not interrupted just to apply configuration.

## Native notifications

Native desktop notifications are not yet implemented by the desktop client. Permission,
completion, and failure events remain visible in the session timeline and permission
inbox; notification parity is tracked separately.

## UI glyphs

Desktop chrome icons are embedded SVG definitions rendered via `ui.ParseSVG`
from `internal/mygoui/icons.go`, including request-card status indicators,
todo state, and option selection controls. No external icon or font asset is
downloaded at runtime.

## Build

Desktop is guarded by the `desktop_mygo` build tag so normal CLI builds do not
acquire GUI dependencies. It builds with `CGO_ENABLED=0` and embeds no WebView.

```sh
make vet-desktop
make test-desktop
make test-architecture-desktop
make desktop
make desktop-run
make desktop-app
./bin/protonman-desktop --version
```

Release packaging bundles the SHA-256-verified `libghostty-vt` shared library
alongside the app so packaged builds never download at runtime:

- **macOS (`Protonman.app`):** `Contents/Resources/libghostty-vt.dylib` (ad-hoc
  signed via `PROTONMAN_GHOSTTY_VT_LIB` in `scripts/package_macos_dmg.sh`).
- **Linux tarball:** sibling `libghostty-vt.so` next to `protonman-desktop`
  (`libexec/` remains strictly `protonman`-only).

The desktop binary supports `--version` and `--help` without starting the GUI,
so release smoke checks can verify the embedded tag without a display.

Release packaging builds the CLI/TUI and Desktop from the same Git tag/version
so the bundled ACP runtime and UI stay aligned. Desktop packages are published
as `protonman-desktop_<version>_<os>_<arch>.tar.gz` containing
`protonman-desktop` and `libexec/protonman`; macOS also publishes
`protonman-desktop_<version>_darwin_arm64.app.tar.gz` (for in-app OTA updates)
and `protonman-desktop_<version>_darwin_arm64.dmg` containing `Protonman.app`
(`Contents/MacOS/protonman-desktop` plus
`Contents/MacOS/libexec/protonman`) and an `Applications` shortcut.

In-app OTA updates live under **Settings → About**. Background checks run
after startup delay (15s) and every 6 hours for clean release builds (disabled
for `dev` builds and when `PROTONMAN_DISABLE_UPDATE_CHECK=1`). Updates verify
both the detached Ed25519 `checksums.txt.sig` signature and archive SHA-256
digest fail-closed before extracting and probing both `protonman-desktop` and
`libexec/protonman` versions, then swap atomically with backup and rollback via
a detached helper process. Active sessions and running terminals block silent
restarts until explicitly confirmed.

Linux desktop bundles also contain `dev.protonman.desktop` and its scalable SVG
icon. The canonical app icon source is `packaging/linux/dev.protonman.desktop.svg`;
Linux installs use it directly, and macOS embeds `packaging/macos/AppIcon.icns`
as `Contents/Resources/AppIcon.icns`.

Install the desktop app through the release installer with
`install.sh --desktop`, which installs `protonman-desktop` alongside the
bundled `libexec/protonman` runtime (discovered automatically via `resolveACPBinaryFor`).
On Linux this also installs the GNOME/XDG application entry and icon. On macOS
you can instead open the DMG and drag `Protonman.app` onto `Applications`.
`scripts/package_macos_dmg.sh` builds and ad-hoc signs the nested executables
and `Protonman.app`, verifies the signature and DMG, and
`protonman-desktop --version` reports `Protonman Desktop <version>` from
both the raw binary and the app bundle. Ad-hoc signing protects bundle
integrity but does not provide Developer ID trust or notarization, so Gatekeeper
may still require first-launch approval in System Settings → Privacy &
Security. For local development, `make install-desktop` installs the same
desktop binary and Linux GNOME integration.

Sessions are also retained in Desktop's local session index. Newly created
sessions appear immediately and are resumed through the Protonman ACP process
after reconnect.

## Scope

The current Desktop milestone covers durable task/session UX, permissions, structured activity, workspace grouping, Goal/TODO/Memory inspection, runtime controls, MCP integrations, reconnect behavior, and portable desktop chrome. Native notifications remain a follow-up item.

Scheduled routines, remote runtime/SSH/sandbox targets, and a richer workspace runtime inspector remain follow-up work.
