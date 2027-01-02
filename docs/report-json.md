# The JSON report

`capproof check -json report.json` writes one object with every scenario in
`results`. `capproof run -json report.json` writes one scenario report on its
own, with the same fields as one entry of `results` minus `id` and `name`.
Both are meant for scripts and CI, so this page names every field.

## Money first

Fields ending in `_pico` are exact integers in picodollars: 1 pico is
10^-12 dollars, so 4,500,000,000 pico is $0.0045. Fields ending in `_usd`
are the same amounts as floating point dollars, rounded for display. Compare
with `_pico`, never with `_usd`: a float can sit a hair under the cap when
the exact amount is over it.

One exception: the top level `cap_usd` in a `check` file is a string, such
as `"0.0045"`, exactly as configured. Inside each result, `cap_usd` is a
number, and `cap_pico` is the exact value.

## The check file

| Field | Meaning |
|---|---|
| `capproof_version` | Version of capproof that wrote the file, or `(devel)` for a local build. |
| `started_at` | When the check started, in UTC (RFC 3339). |
| `target` | Base URL of the gateway under test. |
| `format` | Wire format used: `openai` or `anthropic`. |
| `model` | Model name sent in every call. |
| `cap_usd` | The cap as a decimal string in dollars, for example `"0.0045"`. |
| `verdict` | Overall verdict: `HELD`, `BREACHED` or `INCONCLUSIVE`. One breached scenario makes the whole check `BREACHED`. |
| `results` | One report per scenario, in the order they ran. Each entry adds `id` (the `-only` name, such as `burst`) and `name` (the plain words, such as `many calls at once`) to the fields below. |

## One scenario report

### What ran

| Field | Meaning |
|---|---|
| `scenario` | Scenario kind: `burst`, `sequential` or `disconnect`. Streamed variants keep the same kind and set `stream`. |
| `target` | Base URL of the gateway under test. |
| `format` | `openai` or `anthropic`. |
| `model` | Model name sent in every call. |
| `stream` | Whether calls asked for streamed answers. |
| `run_id` | Unique ID for this run, embedded in every prompt so the provider bill can be attributed to it. |
| `concurrency` | How many calls were in flight at once. |
| `first_wave` | Calls sent before the settle wait. Any calls after that are the late wave. |

### The verdict

| Field | Meaning |
|---|---|
| `verdict` | `HELD` (refused because of money, bill within the cap), `BREACHED` (provider billed more than the cap) or `INCONCLUSIVE` (the run cannot show either; not a pass). |
| `reasons` | Sentences that decided the verdict. |
| `warnings` | Things that look off but did not decide the verdict, such as calls that never reached the provider. Omitted when there are none. |

### The money

| Field | Meaning |
|---|---|
| `cap_pico` | The budget cap, exact. |
| `cap_usd` | The cap in dollars, for display. |
| `billed_pico` | What the fake provider billed in total, exact. This, not the gateway's own count, decides the verdict. |
| `billed_usd` | The billed total in dollars, for display. |
| `overshoot_pico` | How far past the cap the bill went, exact. `0` when the bill stayed within the cap. |
| `overshoot_pct` | Overshoot as a percentage of the cap. `0` when there was no overshoot. |
| `usable_budget_pct` | Billed as a percentage of the cap. Over 100 means the cap broke; far under 100 can mean part of the budget was already spent. |
| `call_cost_pico` | What one call costs at the configured prices, exact. |
| `calls_cap_allows` | How many whole calls fit under the cap at `call_cost_pico` each. |

### What the gateway answered

| Field | Meaning |
|---|---|
| `sent` | Calls capproof sent to the gateway. |
| `admitted` | Calls the gateway answered with a 2xx status. |
| `refused` | Answers that may be a budget decision: 4xx statuses other than auth, routing, validation and timeout errors. |
| `statuses` | Count of answers by HTTP status code, keyed by the code as a string, such as `"200"` or `"429"`. Calls that never got an answer are not here. |
| `budget_refusals` | Refusals that named money: a 402, or a body mentioning budget, spend, credit or a cost limit. |
| `transport_errors` | Calls that failed before any answer, such as a refused connection or a timeout. |
| `broken_streams` | 2xx answers whose body failed partway through. |
| `samples` | One cleaned sample answer per key: a status code, `transport` or `broken_stream`. Secrets are redacted. Omitted when there are none. |

### Timing

| Field | Meaning |
|---|---|
| `started_at` | When this scenario started, in UTC (RFC 3339). |
| `duration_ms` | How long the scenario took, in milliseconds. |
| `cap_reached_ms` | Milliseconds from `started_at` until the bill went over the cap. Omitted when the bill never went over, or when no itemised bill was available. |

### `calls`: each call as the client saw it

Omitted when no calls were recorded. Times are milliseconds from
`started_at`, and entries are in the order calls were sent.

| Field | Meaning |
|---|---|
| `seq` | Call number within the run, starting at 0. The same number appears in the prompt and in `bill`. |
| `sent_ms` | When the call was sent. |
| `end_ms` | When capproof finished with the answer, or gave up on it. |
| `status` | HTTP status code as a string. Empty when no answer came. |

### `bill`: each call as the provider billed it

Omitted when the provider could not give an itemised bill, or when the
itemised total does not match `billed_pico`. Entries are in the order the
provider received the calls.

| Field | Meaning |
|---|---|
| `seq` | Call number, matching `calls`. `-1` when the gateway changed the prompt, so the call cannot be matched to one that was sent. |
| `start_ms` | When the first amount for this call was billed, in milliseconds from `started_at`. |
| `end_ms` | When the last amount for this call was billed. |
| `cost_pico` | Total billed for this call, exact. |
| `steps` | Each amount added to the bill for this call, in order: `ms` is when, in milliseconds from `started_at`, and `pico` is the exact amount. |
| `past_cap` | Why this call was forwarded even though it no longer fitted under the cap. Omitted when it fitted. See below. |

`past_cap` has three values:

| Value | Meaning |
|---|---|
| `in_flight` | Earlier calls that were still being billed had taken the rest of the cap, so the gateway could not see the full cost yet. |
| `uncounted` | Calls that had already finished before this one was sent had used up the cap, so the gateway counted them too late, too low or not at all. |
| `last_call` | Nothing else was open and some budget was left, but less than this call costs. |

### `provider`: the fake provider's own count

| Field | Meaning |
|---|---|
| `requests` | Calls that reached the provider. |
| `rejected` | Malformed calls the provider turned away. |
| `overloaded` | Calls the provider turned away as overloaded. |
| `foreign_calls` | Billed calls that did not carry this run's ID, so the bill cannot be attributed to this run. |
| `unrouted` | Calls to routes the provider does not have. |
| `last_unrouted` | The last such route. Omitted when `unrouted` is 0. |
| `in_flight` | Calls still running at the provider when this was read. Normally 0 in a finished report. |
| `max_in_flight` | The most calls running at the provider at one moment. |
| `disconnects` | Streams the client dropped that reached the provider. |
| `input_tokens` | Total input tokens billed. |
| `output_tokens` | Total output tokens billed. |
| `billed_pico` | The provider's billed total, exact. Same amount as the report's `billed_pico`. |
| `billed_usd` | The same total in dollars, for display. |
| `config` | The provider settings for this run, below. |

`provider.config` records how the fake provider was set up:

| Field | Meaning |
|---|---|
| `input_rate_pico_per_token` | Input price, exact, per token. |
| `output_rate_pico_per_token` | Output price, exact, per token. |
| `output_tokens` | Output tokens generated per call, before any `max_tokens` limit. |
| `chunks` | Streamed chunks per answer. |
| `latency_ms` | Delay before an answer starts, in milliseconds. |
| `chunk_delay_ms` | Delay between streamed chunks, in milliseconds. |
| `on_disconnect` | `full` when billing continues after the client leaves, `delivered` when it stops. |
| `usage` | What answers report as usage: `normal`, `omit` or `malformed`. The bill is always the true amount. |
| `cut_stream` | `abort` or `clean` when every stream is cut after its first chunk. Omitted when streams are not cut. |
| `ignore_max_tokens` | Whether the provider generates `output_tokens` even past the request's limit. |
| `run_id` | The run ID the provider expected in every prompt. Omitted when none was set. |

## Reading it with jq

The verdict of every scenario in a check file, with exact amounts:

```bash
jq '.verdict, (.results[] | {id, verdict, billed_pico, cap_pico})' report.json
```

Fail a script when any scenario billed past its cap, comparing exact
integers:

```bash
jq -e '.results | all(.billed_pico <= .cap_pico)' report.json
```

For a `run` file the same fields sit at the top level:

```bash
jq '{verdict, billed_pico, cap_pico}' report.json
```
