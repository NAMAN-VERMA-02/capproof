# capd, the reference gateway

`capd` is a small gateway built to pass this suite. It holds a call's worst-case cost
in a durable ledger before forwarding it, then settles the true cost. If the cost is
unknown or the process crashes, the full hold is charged. If the ledger is unavailable,
no call is sent.

It suits unattended, API-billed work such as CI jobs and overnight agents, on one
machine. It stops runaway spend from anything routed through it. It **can't** stop
someone using a stolen provider key directly, so keep provider-side caps on as well.

```bash
go install github.com/NAMAN-VERMA-02/capproof/cmd/capd@latest
capd hash-key "pick-a-long-random-key"     # put the output in capd.json
export ANTHROPIC_API_KEY=your-real-key
capd -config capd.json
```

A minimal `capd.json`:

```json
{
  "anthropic_url": "https://api.anthropic.com",
  "keys": [{
    "name": "ci",
    "sha256": "<output of hash-key>",
    "budget_usd": "50",
    "run_budget_usd": "5",
    "max_run_steps": 200,
    "usd_per_minute": "2"
  }],
  "prices": {
    "your-model-id": {"input": "3", "output": "15", "cache_write": "6", "cache_read": "0.3"}
  }
}
```

Prices are in dollars per million tokens, and you must copy them from the provider's
price list. A model with no price is refused. A wrong price makes the budget wrong. If a model costs more for long
prompts, use the higher price.

## Every `capd.json` setting

Unknown fields are rejected, so a misspelt field stops capd instead of
silently meaning no budget.

| Setting | Default | Meaning |
|---|---|---|
| `listen` | `127.0.0.1:8787` | Address capd serves on. Loopback unless you deliberately expose it. |
| `db` | `capd.db` | Path of the SQLite budget ledger. |
| `synchronous` | `FULL` | Ledger durability: `FULL` or `NORMAL`. See the warning below. |
| `openai_url` | — | Upstream for `/v1/chat/completions`. At least one of this and `anthropic_url` must be set. |
| `anthropic_url` | — | Upstream for `/v1/messages`. |
| `keys` | required | The virtual keys (below). At least one. |
| `prices` | required | Per-model prices (below). At least one model; an unpriced model is refused. |
| `bytes_per_token` | `1` | Input tokens are bounded by request bytes divided by this. See the warning below. |

Per key, in `keys`:

| Setting | Default | Meaning |
|---|---|---|
| `name` | required | Unique key name; budgets are stored by name. No colon. |
| `sha256` | required | SHA-256 of the virtual key, from `capd hash-key`. The key itself is never stored. |
| `budget_usd` | required | Total budget for this key, in dollars; must be above zero. |
| `run_budget_usd` | — (key budget) | Budget per run ID, for requests that carry one. |
| `max_run_steps` | — (no limit) | Maximum calls per run ID. |
| `usd_per_minute` | — (no limit) | Spend rate limit for this key. |

Per model, in `prices` (dollars per million tokens, copied from the
provider's price list):

| Setting | Default | Meaning |
|---|---|---|
| `input` | required | Input token price; must be above zero. |
| `output` | required | Output token price; must be above zero. |
| `cache_write` | 2× `input` | Cache-write token price. |
| `cache_read` | `input` | Cache-read token price. |

Two warnings:

- **`bytes_per_token` above 1** makes more calls fit under the cap, and
  the cap is then only as good as that guess: 1 is provable (tokens
  cannot exceed bytes), anything higher assumes the provider tokenizes
  no denser than that. Raise it only with evidence.
- **`synchronous: NORMAL`** is faster, but a power failure can lose the
  latest ledger entries, so a hold written just before the crash may
  not be there on restart. `FULL` fsyncs every reservation before the
  call is sent.

**capd refuses what it cannot bound.** The hold is worked out from the size of the request, so only text passes. Refused with
a 400: images, audio, documents, tools that run at the provider (such as web search), and any request field that capd does not
know. Only five client headers reach the provider, so a caller cannot pick another project or account to bill.

Point a client at it with `http://127.0.0.1:8787` as the base URL and your virtual key
as the API key. Add `X-Run-Id: <id>` to a request, or use `/r/<id>/v1/...` as the path,
to count it against a per-run budget. The run ID comes from the client, so a run budget
guards against bugs, not against an attacker. The key budget is the hard limit.

Measured results, including what the safety costs, are in
[published/](../published/README.md). In short: the cap held in every test, but it costs
about 53 ms at p99 at 1000 calls a second on a laptop, and it refuses some calls that
would have fitted.

**Not tested yet:** real providers, and Claude Code or any other real client.

## What clients see when capd refuses

These are the statuses capd itself returns. The code is in `error.type`, and also in `error.code` on the OpenAI route. A provider response that capd forwards keeps the provider's own status.

| Status | Code | Meaning |
|---|---|---|
| 400 | `invalid_run_id` | The run ID has unsupported characters or is too long. |
| 400 | `invalid_request_error` | The body is unreadable, or the request cannot be bounded or read. |
| 400 | `unknown_model` | The model has no configured price, so capd cannot bound its cost. |
| 401 | `authentication_error` | The virtual key is missing or unknown. |
| 402 | `budget_exceeded` | What is left of the key or run budget is less than this call could cost. A retry does not help, but a call with a smaller `max_tokens` may still fit. |
| 404 | `not_found` | The route is unknown, or no upstream is configured for that API. |
| 408 | `invalid_request_error` | The request body arrived too slowly. |
| 413 | `invalid_request_error` | The request body is too large. |
| 429 | `velocity_limit` | Spend per minute is over this key's limit. `Retry-After` is sent when waiting can help. |
| 429 | `budget_held` | In-flight calls hold the rest of this budget. Retry shortly; `Retry-After: 5` is sent. |
| 429 | `step_limit` | This run has made too many calls. A retry does not help. |
| 502 | `upstream_error` | The provider could not be reached, or the upstream request could not be built. |
| 503 | `ledger_unavailable` | The budget ledger is unavailable, so the call was not sent. |
