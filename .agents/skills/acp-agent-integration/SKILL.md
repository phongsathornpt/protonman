---
name: acp-agent-integration
description: Comprehensive operational guide and reference for integrating, configuring, and troubleshooting Agent Client Protocol (ACP) coding agents (Protonman, OpenCode, Cline, Claude Code, Antigravity) with JSON-RPC stdio daemons, multi-agent profiles, and error diagnosis.
---

# Agent Client Protocol (ACP) Integration Guide

This skill provides the contract, commands, and operational troubleshooting playbook for running and integrating coding agents over the Agent Client Protocol (ACP).

---

## 1. Protocol Architecture

ACP (Agent Client Protocol) is an open JSON-RPC 2.0 stdio protocol used by IDEs, editors (such as Zed), and desktop frontends (such as Protonman Desktop) to drive AI coding agents.

```text
Editor / Desktop Frontend (Client)
             |
             | JSON-RPC 2.0 over stdin / stdout
             v
   Coding Agent Process (Daemon / Server)
```

### Key Handshake & Lifecycle Methods
- `initialize`: Client negotiates protocol version (e.g. `protocolVersion: 1`), capabilities, and client metadata.
- `session/new`: Spawns or initializes a new session bound to workspace root `cwd` and optional `additionalDirectories`.
- `session/prompt`: Sends user message/prompt and streams incremental text or tool calls.
- `session/cancel`: Signals cancellation of an active prompt turn.
- Reverse requests: Agent requests client confirmation via `permission/request` or user input via `question/ask`.

---

## 2. Agent Compatibility & Command Matrix

| Agent | ACP Support | Command | Arguments | Configuration Details |
|---|---|---|---|---|
| **Protonman** | **Native** | `protonman` | `["--acp"]` | Native ACP daemon. Supports extensions: `_protonman/session/context`, `_protonman/session/memory`, `_protonman/session/runtime`, `_protonman/session/skills`. |
| **Google Antigravity** | **Native** | `agy` | `["acp"]` | Native `agy acp` stdio server (v1.6.1+). Advertises 3 `authMethods` (`oauth-personal`, `gemini-api-key`, `agent-platform`), `auth.logout`, `session/list`, `session/resume`, `session/fork`, `image`/`audio`/`embeddedContext`, and `mcpCapabilities.http`. Supports `--login` for interactive Google login. |
| **Claude Code** | **Adapter Required** | `claude-agent-acp` | `[]` | Install via `npm install -g @agentclientprotocol/claude-agent-acp` (replaces deprecated `@zed-industries/claude-*-acp`). Uses Claude Code login or `ANTHROPIC_API_KEY`. |
| **Codex** | **Adapter Required** | `codex-acp` | `[]` | Install via `npm install -g @agentclientprotocol/codex-acp` (replaces deprecated `@zed-industries/codex-acp`). Wraps `@openai/codex`; supports ChatGPT login, `OPENAI_API_KEY`, or `CODEX_API_KEY`. |
| **Cline** | **Native** | `cline` | `["--acp"]` | Native `--acp` flag in Cline CLI (`cline --acp`) for editor integration. |
| **OpenCode** | **Native** | `opencode` | `["acp"]` | Native `acp` subcommand (`opencode acp`), as implemented by the official OpenCode Zed extension. |

---

## 3. Configuration & Profile Specifications

### Protonman Desktop Configuration
ACP agent profiles are persisted in `~/.protonman/config.json` under `preferences["acp.agents.v1"]`:

```json
{
  "preferences": {
    "acp.agents.v1": [
      {
        "id": "protonman",
        "displayName": "Protonman",
        "command": "protonman",
        "args": ["--acp"]
      },
      {
        "id": "cline",
        "displayName": "Cline",
        "command": "cline",
        "args": ["--acp"]
      },
      {
        "id": "opencode",
        "displayName": "OpenCode",
        "command": "opencode",
        "args": ["acp"]
      }
    ]
  }
}
```

### Environment Variable Override
To launch Protonman Desktop with specific agents from shell or CI:
```bash
PROTONMAN_ACP_AGENTS_JSON='[
  {"id":"protonman","displayName":"Protonman","command":"protonman","args":["--acp"]},
  {"id":"cline","displayName":"Cline","command":"cline","args":["--acp"]},
  {"id":"opencode","displayName":"OpenCode","command":"opencode","args":["acp"]}
]' bin/protonman-desktop
```

---

## 4. Troubleshooting & Diagnostic Playbook

### Common Connection Failures

#### 1. Flag Not Defined (`flags provided but not defined: -acp`)
- **Symptom**: Agent card displays an orange dot (`Retrying`) with error `Connection failed · exit status 2: flags provided but not defined: -acp`.
- **Cause**: The CLI does not have native ACP support (e.g. running `agy --acp`).
- **Fix**: Remove the entry or replace the command with the proper ACP server or bridge.

#### 2. Executable Not Found (`executable file not found in $PATH`)
- **Symptom**: Agent card shows `Start failed · exec: "<cmd>": executable file not found in $PATH`.
- **Cause**: Binary is not installed or the directory (e.g. `/opt/homebrew/bin` or `~/.local/bin`) is missing from `$PATH`.
- **Fix**: Specify the full absolute binary path in the `Command` editor (e.g. `/opt/homebrew/bin/cline`).

#### 3. Hanging Handshake / Non-JSON Output
- **Symptom**: Card remains stuck in `Starting <Agent>…` until handshake timeout.
- **Cause**: Subprocess printed banner text or prompted for interactive login before JSON-RPC initialize.
- **Fix**: Ensure the agent is logged in before starting the ACP daemon, or verify arguments suppress interactive prompts.

#### 4. macOS Code Signing / AMFI Kill (`signal: killed` or `initializeACP failed: EOF`)
- **Symptom**: Agent card displays `Connection failed · signal: killed` (or `initializeACP failed: EOF` in console logs), and `log show --predicate 'process == "kernel"'` shows `CODE SIGNING: cs_invalid_page ... denying page sending SIGKILL`.
- **Cause**: On macOS Apple Silicon (arm64), Node/Bun packaged CLIs (e.g. `cline` or standalone binaries) may lose code signature validity during npm install or bundle generation. AMFI kills the binary on launch via SIGKILL before it can write to stderr.
- **Fix**: Re-sign the executable ad-hoc with `codesign`:
  ```bash
  codesign -s - -f "$(which cline)"
  # Also re-sign embedded binaries if using npm/nvm:
  codesign -s - -f ~/.nvm/versions/node/$(node -v)/lib/node_modules/cline/bin/.cline
  codesign -s - -f ~/.nvm/versions/node/$(node -v)/lib/node_modules/cline/node_modules/@cline/cli-darwin-arm64/bin/cline
  ```

#### 5. Method Not Found: `session/list` (`ACP error -32601`)
- **Symptom**: Console logs show `[superviseAgent <id>] refreshSessions failed: ACP error -32601: "Method not found": session/list`, and card status reads `Connected · session list unavailable`.
- **Cause**: `session/list` is a Protonman ACP extension for server-side session enumeration. Third-party agents (such as Cline or OpenCode) only implement the standard ACP lifecycle (`initialize`, `session/new`, `session/prompt`, `session/cancel`).
- **Impact & Fix**: Non-fatal. The agent is successfully connected. Protonman Desktop falls back to local session state, and the agent is ready to spawn sessions via `session/new`. No fix is required.

### Manual Verification in Terminal
To test whether an agent executable correctly implements ACP JSON-RPC over stdio:

```bash
# Send an initialize request
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"test-client"}}}' | <command> <args>
```

A healthy ACP agent will reply immediately on stdout with:
```json
{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,...}}
```
