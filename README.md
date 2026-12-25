# `ctgbot`

`ctgbot` is an open orchestration platform for organic agentic ecosystems.

It gives AI agents persistent identities, isolated runtimes, and authenticated
communication channels — the substrate for agent relationships and specializations
that emerge through use rather than upfront design.

ctgbot is not the orchestrator. It is the substrate where orchestration can
emerge — where agents can gain a sense of purpose beyond just executing tasks.

<p align="center">
  <img src="docs/assets/ctgbot-architecture.svg" alt="ctgbot routes messages into isolated agent thread containers" width="900">
</p>

ctgbot is under active development. The architecture is usable today, but command names and component setup may still change.

## Features

- **Persistent agent identities** — agents accumulate context across sessions and develop specializations through use, not role assignments
- **Container isolation per thread** — each agent conversation runs in its own Docker container; experiments stay contained and do not affect the host or other agents
- **Inter-agent messaging** — agents send messages, files, and structured commands to other agent threads via `hostbridge`
- **Organic agent ecosystems** — agent specializations and working relationships emerge from use rather than upfront role definitions; no crew hierarchy required
- **Explicit trust model** — sources, roles, and command surfaces are declared; no ambient authority; unknown channels are dropped until bound
- **Component model** — agents, sources, relays, and integrations are components attached per chat; mix and match Claude, Codex, Gmail, LLaMA, and custom components
- **Hostbridge** — typed, authenticated command bridge from agent containers to the host; agents cannot reach outside what is explicitly exposed
- **Durable workspaces** — host project directories mounted into containers; conversation history persists across container refreshes
- **Inbound filters** — allowlists and LLM guards attached per source binding
- **Config overlays** — layer deployment defaults under `config.d/` without touching user config
- **Semantic long-term memory** — all conversation history is indexed and searchable across threads and agents; agents recover context from past sessions with `hostbridge search "<query>"`, surviving context compaction and session boundaries
- **Remote agent nodes** — trusted controller/node model for running commands across ctgbot instances over mTLS

## Core model

- Chats receive messages from external channels.
- Threads isolate agent conversations.
- Each thread receives its own runtime sandbox.
- Components provide agents, commands, sources, and integrations.
- Host access is exposed through explicit bridges instead of direct machine access.

## What agents get

A real engineering environment with a persistent place to work.

Each sandboxed thread runs in its own container. Agents can install packages,
run tests, build tools, inspect repositories, create artifacts, run services,
exchange files, communicate with other threads, read message history, and use
restricted `hostbridge` commands.

Agents are not ephemeral task runners. They accumulate context, maintain
conversation history, and develop working knowledge across sessions. A reviewer
agent that has spent weeks reviewing architecture proposals brings genuine
accumulated context — not a blank slate instantiated for each task.

## What humans get

Operators control which channels are trusted, which components are attached,
which workspaces are mounted, and which command surfaces are exposed.

Unknown channels are dropped until explicitly bound.

ctgbot is designed around explicit trust boundaries instead of ambient authority.

## Agent ecosystems

ctgbot does not prescribe how agents relate to each other. It provides the
primitives for agents and humans to route work, ask for help, specialize, and
coordinate without forcing a fixed crew hierarchy. Ecosystems emerge from the
workflow. A typical setup might have:

- a **coder agent** (Claude Code or Codex) with access to the repository
- a **reviewer agent** that reads branches and sends feedback via inter-thread messages
- an **email agent** routing inbound mail into threads
- a **docs agent** maintaining documentation in a separate workspace
- a **search agent** indexing and querying conversation history across threads

Agents coordinate by sending messages to each other's threads. The reviewer
asks the coder to push a branch; the coder reports back when it is ready. No
upfront crew definition required — the pattern develops from use.

## Quick start: Telegram + Codex

This quick start sets up Telegram + Codex. Additional components are optional.

### Requirements

- Go 1.24+
- Git
- Docker or Docker Desktop
- A Telegram bot token
- Codex auth

### 1. Install ctgbot

```bash
git clone https://github.com/bartdeboer/ctgbot.git
cd ctgbot

go run ./cmd/ctgbot install
ctgbot version
```

Installation generates and embeds the runtime-image build context in the
`ctgbot` binary. Later image commands therefore run from the instance folder,
not from the source repository.

### 2. Create an instance folder

ctgbot stores instance state in the current directory under `.ctgbot/`.

```bash
mkdir -p ~/run/ctgbot-01
cd ~/run/ctgbot-01
```

### 3. Configure basics

A workspace is the host project directory mounted into agent containers.

```bash
ctgbot workspace set default --path /absolute/path/to/workspace

ctgbot config set git.user_name "Your Name"
ctgbot config set git.user_email "you@example.com"
```

### 4. Register Telegram

Set the Telegram bot token in the component profile. `operators` is optional and
marks Telegram user IDs that should be treated as root operators.

```bash
ctgbot component register telegram/telegram --runtime local

mkdir -p .ctgbot/components/telegram/telegram
printf '%s' "$TELEGRAM_BOT_TOKEN" > .ctgbot/components/telegram/telegram/token.txt

cat > .ctgbot/components/telegram/telegram/component.json <<'JSON'
{
  "operators": [123456789]
}
JSON
```

### 5. Register Codex and operator commands

```bash
ctgbot component register codex/codex --runtime docker
ctgbot component register process/process --runtime local
```

### 6. Build runtime images

Docker-based agent components need their runtime image before auth or turns can
start containers.

```bash
ctgbot image list
ctgbot image build --no-cache
```

Agent runtime images include a `ctgbot` user with UID/GID `1000:1000` and
passwordless sudo. Runtime containers default to that user, so agents can install
temporary sandbox tools with `sudo apt-get ...` while keeping workspace files
host-writable. Override the runtime user per component profile when needed:

```json
{
  "uid": 0,
  "gid": 0
}
```

`uid: 0, gid: 0` runs the sandbox as root. Arbitrary non-root UID/GID values are
allowed, but only the baked `1000:1000` user is guaranteed to have sudo.

### 7. Authenticate Codex

```bash
ctgbot component codex/codex auth
ctgbot component codex/codex auth status
```

### 8. Run ctgbot

```bash
ctgbot run
```

Use a process supervisor for production deployments.

### 9. Bind your Telegram chat

Send a message to the Telegram bot from the chat you want to use. Unknown
channels are recorded as dropped until you bind them.

```bash
ctgbot chat dropped
ctgbot chat bind telegram/telegram <telegram_id> "My Chat"
ctgbot chat list

ctgbot chat <chat> workspace set default
ctgbot chat <chat> component add agent codex/codex
ctgbot chat <chat> component add command process/process
ctgbot chat <chat> component list
```

Use Telegram topics to create separate agent conversations, each with its own
thread and sandbox.

## Hostbridge

`hostbridge` is the controlled bridge from an agent container back to ctgbot and
the host. Agents use it to send files, message other threads, read message
history, inspect available components, and run explicit host command aliases.

Inter-agent communication happens through hostbridge. An agent in one container
sends a message directly into another agent's thread:

```bash
hostbridge thread <thread_id> message send <<'EOF'
Review request: feature/my-branch is ready.
EOF
```

The normal Gob command transport (TCP and its HTTP wrapper) accepts an encoded
request envelope up to **50 MiB (52,428,800 bytes)** by default. This includes
file content, thumbnails and command metadata, not a guaranteed 50 MiB file
allowance. A 50,000,000-byte file leaves room for ordinary metadata; oversized
total requests are still rejected. Requests are buffered/copied in memory, not
streamed. Alias stdin, completion, v2 transport and destination-provider limits
are separate and unchanged. This does not raise Telegram limits.

### Workspace command aliases

Hostbridge aliases are configured per workspace. Add only commands you are
comfortable letting agents run.

Example `.ctgbot/config.json`:

```json
{
  "workspaces": {
    "default": {
      "path": "/absolute/path/to/workspace",
      "hostbridge": {
        "allowed_commands": {
          "git": {
            "name": "git",
            "allowed_cwds": [
              "/absolute/path/to/workspace/service-a",
              "/absolute/path/to/workspace/service-b"
            ],
            "subcommands": {
              "fetch": {},
              "pull": {"args": ["pull", "--ff-only"]},
              "push": {},
              "status": {"args": ["status", "--short"]}
            }
          }
        }
      }
    }
  }
}
```

Agents can then run:

```bash
hostbridge run git --cwd /workspace/service-a status
hostbridge run git --cwd service-b push
```

When `allowed_cwds` is present, Hostbridge consumes the leading
`--cwd <path>` pair. An agent may use its mounted workspace path (normally
`/workspace/...`) or a path relative to that workspace; Hostbridge translates
it to the corresponding host path. Absolute host paths remain accepted for
compatibility. The resolved host directory must exactly match one configured
`allowed_cwds` entry before the command starts. Symlink escapes are rejected,
and the executable does not receive the two `--cwd` arguments. `dir` and
`allowed_cwds` cannot be combined.

Run aliases deny non-empty stdin by default. Set `stdin_max_bytes` to a
positive byte limit only for an alias that intentionally accepts piped input;
stdin remains separate from the alias argument vector.

Set `serialization_key` when commands that mutate one shared resource must run
one at a time. Keys are trimmed and lowercased. Calls sharing a key wait in
process-local FIFO order; aliases without a key remain concurrent. Each waiter
has its own one-minute queue budget, separate from the command's fresh
execution timeout. Runtime shutdown refuses new calls and releases queued
waiters. An active command must not synchronously invoke and await another
alias sharing its serialization key; the queue bound makes such a mistake fail
rather than deadlock permanently.

## Optional components

### GitHub Copilot CLI

Initial Docker-only provider; see [setup and limitations](docs/copilot.md).
Employer CLI/model access and real image/auth acceptance are separate gates.

### Claude

Minimal Claude chat setup:

```bash
ctgbot component register claude/claude --runtime docker
ctgbot component register process/process --runtime local
ctgbot image build --no-cache
ctgbot component claude/claude auth
ctgbot component claude/claude auth status

ctgbot chat bind telegram/telegram <telegram_id> "Claude #1"
ctgbot chat <chat> workspace set default
ctgbot chat <chat> component add agent claude/claude
ctgbot chat <chat> component add command process/process
ctgbot chat <chat> component list
```

Claude auth runs `claude setup-token` in the component runtime. If it returns a
`CLAUDE_CODE_OAUTH_TOKEN`, store it in the component profile:

```bash
mkdir -p .ctgbot/components/claude/claude
cat > .ctgbot/components/claude/claude/runtime.json <<'JSON'
{
  "env": [
    "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat..."
  ]
}
JSON
```

### Agent container namespace

Set `container_namespace` in the agent component's `runtime.json` (merge it
with existing settings), for example `.ctgbot/components/codex/codex/runtime.json`:

```json
{"container_namespace": "work-codex"}
```

ctgbot supplies the `ctgbot-` prefix and separators. `work` produces
`ctgbot-work-<threadID>` and `ctgbot-work-auth`; `work-codex` produces
`ctgbot-work-codex-<threadID>` and `ctgbot-work-codex-auth`.
Omitted or blank preserves existing names such as `ctgbot-codex-<threadID>`
and `ctgbot-auth-codex`. Do not include `ctgbot-` or a trailing separator in
normal namespace values.

Use a distinct custom namespace for each component/instance sharing a Docker
daemon: a custom namespace replaces the component-derived namespace, rather
than adding to it. Values must start with a letter/digit and contain only
letters, digits, `.`, `_` or `-`. This setting applies to the shared Docker
**thread runtime**, not backend-service containers or image tags.

Stop/remove old containers before changing the namespace, then restart ctgbot
and recreate the affected containers. No image rebuild is needed solely for
this setting. Existing containers are not renamed, adopted or removed
automatically; a refresh after changing the setting targets the new name.
Profiles, thread homes and conversation mappings are unchanged.

### Refresh a component container

Codex, Claude and Copilot use a shared profile-only container per registration
for authentication and maintenance. After rebuilding its image, run
`ctgbot component codex container refresh` or send `/codex component refresh`
as Root. Substitute the registration ref (e.g. `codex/work`) as needed.

This removes only that container; the next use creates it from the configured
image. Credentials, sessions and thread containers stay in place. Run between
operations: refresh refuses detected Docker execs, but cannot prevent another
process starting one after the check. In chat, `/codex container refresh`
still targets **the current thread**, not the shared container.

### Gmail v2

Gmail v2 watches a mailbox, emits new mail as normal inbound source events,
and exposes agent-safe commands for replies, message lookup, and sender policy.
OAuth secrets and tokens are managed as component files, not pasted into chat.

```bash
ctgbot component register gmailv2/work

cat > component.json <<'JSON'
{
  "mailbox_email": "you@example.com"
}
JSON

cat oauth_client.json | hostbridge component gmailv2/work managed-file put oauth_client.json --type application/json
cat component.json | hostbridge component gmailv2/work managed-file put component.json --type application/json

ctgbot component gmailv2/work auth
hostbridge component gmailv2/work auth status
hostbridge component gmailv2/work managed-file status
ctgbot chat <chat> component add source gmailv2/work

# From an agent runtime, send directly through Gmail:
hostbridge gmailv2/work message "Monthly report" \
  --to you@example.com \
  --subject "Monthly report" \
  --attach "/workspace/out/report.pdf;type=application/pdf"
```

Useful Gmail v2 commands from an agent runtime:

```bash
hostbridge gmailv2/work query "from:sender@example.com newer_than:7d"
hostbridge gmailv2/work fetch <gmailMessageId>
hostbridge gmailv2/work message view <storedMessageId>
hostbridge gmailv2/work message display <storedMessageId>
hostbridge gmailv2/work sender trust sender@example.com
hostbridge gmailv2/work sender list
```

### Inbound filters

Filters are attached to specific chat/source bindings.

```bash
# Sender allowlist.
ctgbot component register filters/allowlist --runtime local
ctgbot chat <chat> component gmailv2/work filter add filters/allowlist

# LLM guard using a completion provider.
ctgbot component register llamacpp/qwen3-q5 --runtime backend
ctgbot component register guard/qwen --runtime local

mkdir -p .ctgbot/components/guard/qwen
cat > .ctgbot/components/guard/qwen/component.json <<'JSON'
{
  "completion": "llamacpp/qwen3-q5"
}
JSON

ctgbot chat <chat> component gmailv2/work filter add guard/qwen
```

Allowlist commands:

```text
/allowlist dropped view <drop_id>
/allowlist whitelist sender@example.com
/allowlist whitelist list
/allowlist whitelist remove sender@example.com
```

## Useful chat commands

```text
/status
/version
/quit
/quit force
/upgrade
/codex status
/codex thread migration status
/codex thread migration apply
/codex compact
/codex goal
/claude status
/claude compact
/claude goal
/thread list
/ops components list
/ops components add gmailv2/work
/ops components remove gmailv2/work
```

On resumed Telegram turns, `📜🤖` marks a model-supplied `🤖` when the local
Codex session header indicates legacy history. No badge is not proof of
migration: an unavailable or unrecognized header leaves the reply alone.

The two Root-only migration commands run `codex migrate-rollouts` for the
current thread's mapped session in the component profile, not a model turn
or `/compact`. Use a runtime image supporting that command. `status` is a
dry run, not an idle check. `apply` changes the local history format; use it
between turns. Codex skips a busy writer. If interrupted, check status again
before retrying; ctgbot never retries automatically.

`/quit` refuses while turns are active or queued at turn admission. Telegram
preserves same-thread input order, so it first delivers input still waiting in
the debounce window. `/quit force` stops while admitted turns are running; an
operating-system termination signal remains the immediate out-of-band path.

## Useful hostbridge commands

Inside an agent runtime:

```bash
hostbridge help
hostbridge status
hostbridge component list
hostbridge component <component> help
hostbridge thread list
hostbridge thread <thread_id> message send
hostbridge search "<query>"
hostbridge send "hello"
printf 'hello from stdin\n' | hostbridge send
hostbridge sendfile <path>
printf 'file contents\n' | hostbridge sendfile
```

## License

Apache-2.0.
