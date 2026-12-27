# Claude Code in Workngn Next

**Installed** means the server found a `claude` executable on its search path. Workngn does not launch it, check the account, offer Claude sign-in or send tickets to Anthropic. Claude requests are rejected even when an owner has unlocked Codex. Workngn will never switch a rejected request to another provider.

Use the [local demo](../README.md#try-a-local-review) for a task brief without a provider account. On a personal ticket, [manual handoff](manual-handoff.md) lets you review and copy a prompt, use Anthropic’s own application independently and paste an answer back for review. You control what leaves the workspace. A Claude agent assignment never connects an account or verifies a subscription. Workngn labels pasted answers as user supplied and unverified. Anyone with local workspace access can read saved prompts and answers. Keep credentials out of tickets and prompts.

## Why ticket runs are disabled

Anthropic distinguishes signing in to its unmodified CLI from an application offering Claude sign-in or routing requests for subscribers. Its rules restrict third-party use of personal subscription credentials, and hosting the CLI has separate commercial conditions. Workngn has no approved subscription workflow for this use. See [Claude Code licensing and authentication rules](https://code.claude.com/docs/en/legal-and-compliance).

A subscription can cover some personal uses of the Agent SDK or `claude -p`. That billing information alone does not establish permission to route tickets through an app. An API key can also take precedence over a subscription and incur separate charges. Workngn supports neither API billing nor cloud-provider fallback for Claude. See [subscription usage](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan) and [authentication precedence](https://support.claude.com/en/articles/12304248-manage-api-key-environment-variables-in-claude-code).

## What we checked

On macOS, the offline help for Claude Code 2.1.358 describes controls for built-in tools, MCP servers and session persistence. It also says that bare mode skips subscription login and that managed plugin hooks may remain active. Safe mode keeps authentication and some managed settings. These controls do not establish a tool-free, subscription-only request. See [programmatic use and bare mode](https://code.claude.com/docs/en/headless) and the [CLI reference](https://code.claude.com/docs/en/cli-reference).

Before enabling a provider, Workngn needs a supported authentication and billing path, isolation from personal settings and credentials, and a way to verify the exact account, model and allowed tools before sending text. A run would also require explicit owner approval of the data and cost, cancellation and a separate review of the result.
