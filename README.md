# ccpulse

A status line for [Claude Code](https://docs.claude.com/en/docs/claude-code/statusline). It shows which account you are on, the model, how full the context window is, and how fast you are burning through your 5-hour and weekly limits. One Go binary, no runtime, no network calls.

```
 d***@example-corp.test Team·5x  │ Opus 5.5·med +T │ 󰍛 ▕███░░░░░░░▏ 34% │ 5h 22% 3h47m │ wk 21% ▼ 4d10h
 /…/src/Api │ main ●2 +1 ↑1
```

Close to a limit it gets louder, and tells you when you will hit 100% at the current rate:

```
 j***@personal-mail.test Max20x  │ Opus 5.5·high +T │ 󰍛 ▕████████▌░▏ 88% │ 5h 91% ▲ →100% 23m · 1h05m │ wk 74% 2d3h · Opus 82%
 /work/widget-lib │ cold
```

On a narrow terminal segments shrink first, then the least important ones drop out:

```
 d***@example-corp.test  │ O5.5·m │ 󰍛 34% │ 5h 22% 3h47m
```

## Why

- **Fast.** One process per refresh, about 4 ms end to end. Git status runs in the background and is cached, so a large repo never stalls the prompt.
- **Nothing leaves your machine.** No API calls, no keychain access. Everything comes from the JSON Claude Code pipes in and from `~/.claude.json`.
- **Account aware.** If you switch between work and personal accounts (or several `CLAUDE_CONFIG_DIR`s), the first thing on the line tells you which one you are in, with a colored badge per account. Emails are always masked.
- **Pace, not just percentages.** `▲` means you are using the window faster than the clock runs; `→100% 23m` is when you would run out at that rate. `▼` means you have room.
- **Configurable.** Every segment, color, icon, threshold and the layout itself live in one JSON file with a schema for editor completion.

## Install

macOS and Linux, amd64 and arm64:

```sh
curl -fsSL https://raw.githubusercontent.com/senrecep/ccpulse/main/install.sh | sh
```

The script downloads the release archive, checks its SHA-256 against `checksums.txt`, and puts `ccpulse` in `~/.local/bin`. Set `CCPULSE_INSTALL_DIR` to install elsewhere, `CCPULSE_VERSION=v0.1.0` to pin a version, and pass `--wire` (`... | sh -s -- --wire`) to also run `ccpulse install`.

With Go 1.23 or newer:

```sh
go install github.com/senrecep/ccpulse@latest
```

## Wiring it into Claude Code

```sh
ccpulse install
```

This sets `statusLine` in `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR/settings.json`) and leaves every other key alone. The old file is copied to `settings.json.ccpulse-backup-<time>` first. `--dry-run` prints the change without writing; `--settings PATH` targets another file. `ccpulse uninstall` puts back the status line you had before.

To do it by hand, add this to `settings.json`:

```json
{
  "statusLine": {
    "type": "command",
    "command": "/full/path/to/ccpulse",
    "padding": 0,
    "refreshInterval": 30
  }
}
```

`refreshInterval` keeps the reset countdowns moving while Claude Code is idle.

Nerd Font icons are on by default. Without a Nerd Font, set `"icons": "ascii"` or `"none"`.

## Commands

```
ccpulse                      render the status line from the JSON on stdin
ccpulse init [--force]       write the default config file
ccpulse config [--path]      print the effective config (or its path)
ccpulse doctor               check config, account detection and Claude Code wiring
ccpulse preview [name|file...] [--columns N]
                             render bundled demo payloads or your own JSON files
ccpulse install [--dry-run] [--settings PATH]
ccpulse uninstall [--settings PATH]
ccpulse --bench N            time N renders of the payload on stdin
ccpulse version
```

`preview` is the quickest way to try a config: edit, run `ccpulse preview --columns 90`, repeat. The bundled payloads are `api-key`, `full`, `minimal`, `narrow`, `near-limit`, `no-rate-limits`, `normal` and `worktree`.

## Configuration

The config file is the first of:

1. `--config PATH`
2. `$CCPULSE_CONFIG`
3. `$XDG_CONFIG_HOME/ccpulse/config.json`
4. `~/.config/ccpulse/config.json`

`ccpulse init` writes the defaults there. You only need the keys you want to change; everything else keeps its default. Objects merge key by key, lists replace the default list.

A broken config never breaks the status line. A syntax error falls back to the defaults; a bad value falls back to that key's default. `ccpulse doctor` lists both, plus keys it does not recognize (usually typos).

Add the schema line for completion and inline docs in editors that support JSON Schema:

```json
{
  "$schema": "https://raw.githubusercontent.com/senrecep/ccpulse/main/schema/config.schema.json",
  "icons": "ascii",
  "segments": {
    "git": { "show_counts": false },
    "five_hour": { "thresholds": [60, 80, 95] }
  }
}
```

More in [`examples/`](examples): `config.default.json` (every key with its default), `minimal.json`, `compact.json` and `powerline.json`.

### Segments

| id | shows | default |
|---|---|---|
| `account` | account badge: label, plan or auth type | on |
| `model` | model, effort, `+T` thinking, `»` fast mode, `1M` context | on |
| `context` | context window use with a bar | on |
| `five_hour` | 5-hour limit: percent, pace, ETA to 100%, reset | on |
| `weekly` | weekly limit, plus per-model weekly limits when high | on |
| `cost` | session cost and $/h (API, Bedrock, Vertex, gateways) | on |
| `omc` | oh-my-claudecode mode and running agents | on |
| `cwd` | working directory, clickable | on |
| `git` | branch, ●modified, +untracked, ↑ahead ↓behind, worktree | on |
| `cache` | prompt cache cold or about to expire | on |
| `session` | session duration, lines added and removed | off |
| `pr` | pull request number and review state | off |
| `vim` | vim mode | off |
| `output_style` | output style name | off |
| `session_name` | session name | off |
| `clock` | local time | off |
| `version` | Claude Code version | off |

A segment renders only when it is both listed in `layout.lines` and enabled. The default layout already lists the off-by-default ones, so turning one on is a single `"enabled": true`.

Every segment has these keys:

| key | meaning |
|---|---|
| `enabled` | render it when it appears in the layout |
| `priority` | under width pressure, lower priorities shrink and hide first; 100 or more never hides |
| `style` | color spec for its plain text |
| `icon` | icon override; `""` uses the icon set, `"none"` removes it |

### Width

Claude Code tells the status line nothing about the terminal width, so ccpulse reads `COLUMNS` (default 120) and keeps 4 columns spare. When a line is too long it first drops detail from segments in priority order (ETA, reset times, bar, plan), then hides whole segments, then drops the remaining detail (a masked email shrinks to `j***@…`), then cuts the line with `…`. The 5-hour segment is pinned once usage reaches `pin_above_pct`, so it stays visible when it matters most. Below `layout.single_line_below_columns` only `layout.single_line` is drawn.

### Colors

Color specs accept named ANSI colors (`red`, `bright_blue`), 256-color numbers (`208`), hex (`#e06c75`), the attributes `bold`, `dim`, `italic`, `underline`, and `bg:<color>`, separated by spaces: `"bold #e06c75"`. The palette roles are `muted`, `good`, `warn`, `high`, `critical`, `accent` and `separator`. Thresholds take one to three ascending numbers; with fewer than three, the last one is the critical level. A non-empty `NO_COLOR` turns all color off.

### Accounts

Run `ccpulse doctor` to see the key for the current account, then name it:

```json
{
  "accounts": {
    "00000000-0000-4000-8000-000000000001": { "label": "work", "color": "blue" },
    "00000000-0000-4000-8000-000000000002": { "label": "home", "color": "green" }
  }
}
```

Without an entry the label comes from `segments.account.label_fallback`: the basename of `CLAUDE_CONFIG_DIR` (`~/.claude-work` becomes `work`), then the masked email. Unmapped accounts get a stable color picked from the account id.

### Reference

Every key with its default. The schema in [`schema/config.schema.json`](schema/config.schema.json) has the same text.

#### `layout`

| key | default | description |
|---|---|---|
| `layout.lines` | see `examples/config.default.json` | Segment ids per output line, in display order. |
| `layout.padding` | `0` | Spaces added before each line (counted in the width budget). |
| `layout.separator` | `" │ "` | Text between segments. |
| `layout.single_line` | `["account", "model", "context", "five_hour"]` | Segment ids for narrow terminals. |
| `layout.single_line_below_columns` | `60` | Below this terminal width only single_line is rendered. |

#### `icons`

| key | default | description |
|---|---|---|
| `icons` | `"nerd"` | Icon set: Nerd Font glyphs, plain ASCII labels, or no icons. Env CCPULSE_ICONS overrides. One of `nerd`, `ascii`, `none`. |

#### `colors`

| key | default | description |
|---|---|---|
| `colors.enabled` | `true` | Emit ANSI colors. A non-empty NO_COLOR in the environment turns colors off. |
| `colors.palette` | see `examples/config.default.json` | Theme roles (muted, good, warn, high, critical, accent, separator) to color specs: named ANSI (red, bright_blue), 0-255, #rrggbb, plus bold/dim/italic/underline and bg:<color>. |

#### `privacy`

| key | default | description |
|---|---|---|
| `privacy.enabled` | `false` | Private mode for screen sharing. Env CCPULSE_PRIVATE=1 forces it on. The hide_* flags apply only in private mode. |
| `privacy.hide_email_domain` | `true` | Show 'acct' instead of a masked email such as j***@example.com. |
| `privacy.hide_links` | `true` | Do not emit OSC 8 hyperlinks (file paths, PR URLs). |
| `privacy.hide_org` | `true` | Show 'acct' instead of a label taken from the CLAUDE_CONFIG_DIR name, which often names an employer or client. |
| `privacy.hide_paths` | `true` | Show only the last directory name in cwd. |

#### `accounts`

| key | default | description |
|---|---|---|
| `accounts` | `{}` | Per-account label and badge color, keyed by oauthAccount.accountUuid or organizationUuid (see ccpulse doctor). |

#### `segments.account`

`enabled` `true`, `priority` `100`, `style` `"bold bright_white"`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.account.label_fallback` | `["map", "config_dir", "masked_email"]` | Label sources tried in order: the accounts map, basename of CLAUDE_CONFIG_DIR, masked email. |
| `segments.account.show_auth` | `true` | Show the provider for non-subscription auth (API, bedrock, vertex, foundry, gateway). |
| `segments.account.show_plan` | `true` | Show the subscription plan (Pro, Max5x, Team·5x, ...). |

#### `segments.cache`

`enabled` `true`, `priority` `10`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.cache.expiring_seconds` | `60` | A warm cache counts as expiring with less than this left. |
| `segments.cache.show_when` | `"cold_or_expiring"` | When to show prompt cache state. One of `cold_or_expiring`, `always`, `never`. |

#### `segments.clock`

`enabled` `false`, `priority` `14`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.clock.format` | `"15:04"` | Go time layout, e.g. 15:04 or 3:04PM. |

#### `segments.context`

`enabled` `true`, `priority` `100`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.context.bar` | `true` | Draw a bar before the percentage. |
| `segments.context.bar_width` | `10` | Bar cells. |
| `segments.context.metric` | `"auto_compact"` | auto_compact: Claude Code's used_percentage (measured against the auto-compact window). full_window: total_input_tokens / context_window_size. One of `auto_compact`, `full_window`. |
| `segments.context.thresholds` | `[50, 70, 85]` | 1-3 ascending percentages where warn / high / critical colors start (with fewer values the last is critical). |

#### `segments.cost`

`enabled` `true`, `priority` `40`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.cost.mode` | `"auto"` | auto shows cost only for non-subscription auth. One of `auto`, `always`, `never`. |
| `segments.cost.show_rate` | `true` | Append $/h after the first minute. |

#### `segments.cwd`

`enabled` `true`, `priority` `65`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.cwd.max_segments` | `2` | Directories kept by the short style. |
| `segments.cwd.osc8` | `true` | Make the path a clickable file:// link. |
| `segments.cwd.path_style` | `"repo_relative"` | repo_relative: path inside the git repo (short outside one). short: ~/…/last N dirs. full: ~-abbreviated full path. One of `repo_relative`, `basename`, `full`, `short`. |

#### `segments.five_hour`

`enabled` `true`, `priority` `60`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.five_hour.label` | `"5h"` | Text before the percentage. |
| `segments.five_hour.min_elapsed_minutes` | `15` | No pace before this many minutes have passed. |
| `segments.five_hour.min_elapsed_pct` | `10` | No pace before this share of the window has passed. |
| `segments.five_hour.pace_threshold` | `1.15` | used%/elapsed% ratio that counts as ahead; 2 minus this counts as behind. |
| `segments.five_hour.pin_above_pct` | `70` | Never hide this segment when usage is at or above this percentage. 0 turns pinning off. |
| `segments.five_hour.show_eta` | `true` | When ahead of pace, show the time until 100% at the current rate. |
| `segments.five_hour.show_pace` | `true` | Show ▲ / ▼ when usage runs ahead of / behind the clock. |
| `segments.five_hour.show_reset` | `true` | Show time until the window resets. |
| `segments.five_hour.thresholds` | `[90]` | 1-3 ascending usage percentages for warn / high / critical colors. |
| `segments.five_hour.usage_cache_max_age_minutes` | `15` | Ignore the usage cache when older than this. |
| `segments.five_hour.use_usage_cache` | `true` | When stdin has no rate_limits, fall back to ~/.claude.json cachedUsageUtilization (shown with ~). |

#### `segments.git`

`enabled` `true`, `priority` `55`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.git.cache_ttl_seconds` | `5` | Refresh git status in the background when the cache is older than this. |
| `segments.git.lock_stale_seconds` | `10` | Reclaim a refresh lock left behind by a crashed refresh after this long. |
| `segments.git.refresh_timeout_seconds` | `8` | Kill a background git status that runs longer than this. |
| `segments.git.show_ahead_behind` | `true` | Show ↑ahead ↓behind. |
| `segments.git.show_counts` | `true` | Show ●modified and +untracked counts. |
| `segments.git.show_worktree` | `true` | Show wt:<name> inside a Claude Code worktree. |

#### `segments.model`

`enabled` `true`, `priority` `70`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.model.short_names` | `{}` | Display name (without the 'Claude ' prefix) to replacement text. |
| `segments.model.show_1m` | `true` | Append 1M for 1M-token context windows. |
| `segments.model.show_effort` | `true` | Append ·effort (low, med, high, xhigh, max). |
| `segments.model.show_fast` | `true` | Append » in fast mode. |
| `segments.model.show_thinking` | `true` | Append +T when extended thinking is on. |

#### `segments.omc`

`enabled` `true`, `priority` `30`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.omc.agent_stale_minutes` | `120` | Ignore the subagent tracking file when older than this. |
| `segments.omc.modes` | see `examples/config.default.json` | Mode names to look for (<mode>-state.json). |
| `segments.omc.stale_minutes` | `30` | Ignore mode state files not written for this long. |
| `segments.omc.state_dirs` | `[]` | Extra .omc roots to search (each containing state/sessions/<id>). |

#### `segments.output_style`

`enabled` `false`, `priority` `16`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.output_style.hide_default` | `true` | Hide when the style is "default". |

#### `segments.pr`

`enabled` `false`, `priority` `24`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.pr.osc8` | `true` | Link the PR number to its URL. |
| `segments.pr.show_state` | `true` | Append the review state. |

#### `segments.session`

`enabled` `false`, `priority` `22`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.session.show_duration` | `true` | Session wall time. |
| `segments.session.show_lines` | `true` | Lines added / removed. |

#### `segments.session_name`

`enabled` `false`, `priority` `18`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.session_name.max_length` | `30` | Cut longer names with …. |

#### `segments.version`

`enabled` `false`, `priority` `12`, `style` `""`, `icon` `""`.


#### `segments.vim`

`enabled` `false`, `priority` `20`, `style` `""`, `icon` `""`.


#### `segments.weekly`

`enabled` `true`, `priority` `50`, `style` `""`, `icon` `""`.

| key | default | description |
|---|---|---|
| `segments.weekly.label` | `"wk"` | Text before the percentage. |
| `segments.weekly.min_elapsed_minutes` | `15` | No pace before this many minutes have passed. |
| `segments.weekly.min_elapsed_pct` | `10` | No pace before this share of the window has passed. |
| `segments.weekly.pace_threshold` | `1.15` | used%/elapsed% ratio that counts as ahead; 2 minus this counts as behind. |
| `segments.weekly.pin_above_pct` | `0` | Never hide this segment when usage is at or above this percentage. 0 turns pinning off. |
| `segments.weekly.scoped_min_pct` | `50` | Only show per-model limits at or above this percentage. |
| `segments.weekly.show_eta` | `true` | When ahead of pace, show the time until 100% at the current rate. |
| `segments.weekly.show_pace` | `true` | Show ▲ / ▼ when usage runs ahead of / behind the clock. |
| `segments.weekly.show_reset` | `true` | Show time until the window resets. |
| `segments.weekly.show_scoped_models` | `true` | Append per-model weekly limits from the usage cache, e.g. · Opus 63%. |
| `segments.weekly.thresholds` | `[90]` | 1-3 ascending usage percentages for warn / high / critical colors. |
| `segments.weekly.usage_cache_max_age_minutes` | `15` | Ignore the usage cache when older than this. |
| `segments.weekly.use_usage_cache` | `true` | When stdin has no rate_limits, fall back to ~/.claude.json cachedUsageUtilization (shown with ~). |

#### `relay`

| key | default | description |
|---|---|---|
| `relay.allow_remote` | `false` | Allow non-loopback hosts (plain HTTP, no TLS). |
| `relay.dedupe` | `true` | Send only when the field values changed for this session. |
| `relay.dial_timeout_ms` | `15` | TCP connect timeout. |
| `relay.enabled` | `false` | POST selected payload fields to a local HTTP endpoint on each change. |
| `relay.extra` | `{"hook_type": "StatusLine"}` | Constant keys added to the body. |
| `relay.fields` | see `examples/config.default.json` | Dotted stdin paths to send; the body key is the last path element. Nothing is sent while any field is missing. |
| `relay.query_from_env` | `{"chirp_session_id": "CHIRP_NOTIFICATION_ID"}` | Query parameter to environment variable; added only when the variable is set. |
| `relay.url` | see `examples/config.default.json` | http:// URL. Only loopback hosts unless allow_remote is true. |
| `relay.wait_ms` | `20` | How long to give the server to read the request before moving on. |

## Privacy

The full email address is never printed, in any configuration: `jane.doe@example.com` shows as `j***@example.com`, and a last check on every render masks it if some path slipped through. For screen sharing, set `privacy.enabled` or run Claude Code with `CCPULSE_PRIVATE=1`. Private mode, by default, replaces the email and any label taken from `CLAUDE_CONFIG_DIR` with `acct`, cuts the working directory down to its last name, and drops clickable links. Each part has its own `privacy.hide_*` switch.

ccpulse makes no network requests unless you turn on the relay (below), and then only to the address you configure.

## Where the data comes from

- **stdin.** Claude Code pipes a JSON object to the status line command on every refresh: model, context window, cost, rate limits, workspace, session, vim mode, output style and so on. ccpulse reads only the fields it shows. Anything missing is skipped quietly.
- **`~/.claude.json`** (or `$CLAUDE_CONFIG_DIR/.claude.json`): `oauthAccount` for the account id, masked email and plan, and `cachedUsageUtilization` for the usage fallback and per-model weekly limits. **These fields are undocumented internals of Claude Code and may change or disappear in any release.** When they do, the affected parts drop out and the rest of the line keeps working. Values taken from the cache are marked with `~`. If the file is half-written when ccpulse reads it, the last good read (with the email already masked) is used instead.
- **Environment.** `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`, `CLAUDE_CODE_USE_FOUNDRY`, `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN` decide what the account segment shows for non-subscription setups (`bedrock`, `vertex`, `foundry`, `gateway`, `API`).
- **git.** `git status --porcelain=v2 -b` runs in a detached background process and caches its result under the system temp directory; the status line reads the cache and never waits for git. Like any prompt that shows git status, this runs git inside whatever repo you are in. ccpulse passes `-c core.fsmonitor=false`, and git itself refuses repos owned by another user, but a repo you own with a hostile `.git/config` (for example a `filter` driver) can still run commands. Set `segments.git.enabled` to `false` if you open untrusted checkouts.

ccpulse keeps small cache files in `$TMPDIR/ccpulse-<uid>/`, a directory only your user can read. They are safe to delete.

## oh-my-claudecode

If you use [oh-my-claudecode](https://github.com/Yeachan-Heo/oh-my-claudecode), the `omc` segment shows the active mode (`ralph 3/7`, `autopilot`, ...) and how many subagents are running. It reads OMC's state files the same way OMC resolves them (`OMC_STATE_DIR`, a `.omc-workspace` marker, the git root, the working directory, `~/.omc`). Without OMC the segment stays empty and costs nothing.

## Relay

The relay forwards a few stdin fields to a local HTTP endpoint every time they change, for tools that want to know the current session and context size without being a status line themselves. It is off by default.

```json
{
  "relay": {
    "enabled": true,
    "url": "http://127.0.0.1:56747/chirp/hook/notification",
    "fields": ["session_id", "context_window.context_window_size"]
  }
}
```

The body is a flat JSON object keyed by the last part of each field path, plus `extra`. Nothing is sent while a field is missing. Only `http://` to a loopback address is allowed unless you set `allow_remote` (and then the data goes over plain HTTP). The request runs alongside rendering and is abandoned after `dial_timeout_ms` + `wait_ms`, so a dead endpoint costs a few milliseconds at most.

## Troubleshooting

Start with `ccpulse doctor`. It prints the config path and any problems in it, which account it detected (masked) and which key to use in `accounts`, whether `settings.json` points at ccpulse, and how long a render takes.

| Symptom | What to do |
|---|---|
| Boxes or question marks instead of icons | Your terminal font has no Nerd Font glyphs. Set `"icons": "ascii"`. |
| Line cut off or segments missing | Export `COLUMNS` in your shell profile so ccpulse knows the real width, or lower the priority of segments you care less about. |
| No 5h / wk segment | Claude Code sends rate limits only for subscription accounts, and only after the first response of a session. Until then ccpulse falls back to the usage cache in `~/.claude.json` when it is fresh (marked `~`). |
| Git info lags a few seconds | That is the cache. Tune `segments.git.cache_ttl_seconds`. |
| You want to see what it would render | Run `ccpulse preview`, or pipe a saved payload into `ccpulse`. |

## Alternatives

[ccstatusline](https://github.com/sirmalloc/ccstatusline) has an interactive TUI editor and many widgets. [ccusage](https://github.com/ryoppippi/ccusage) does deep cost and usage reporting from transcripts and has a status line mode. Both run on Node. ccpulse is narrower: one static binary, a fixed set of segments, and a focus on accounts and limit pace.

## License

MIT. See [LICENSE](LICENSE).
