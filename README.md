# capproof

**Your LLM gateway says the budget is $50. capproof checks if it really stops there.**

<p align="center"><img src="docs/bills.webp" width="860" alt="Two capproof reports drawn as printed bills, both with a cap of $0.0045. The gateway that adds up spend after each answer is billed up to $0.015792 and is BREACHED in all 7 scenarios. The gateway that holds the worst case first stops at $0.0040608 and is HELD in all 7."></p>

<p align="center"><sub>Two real reports from <code>capproof check</code>. No API key, no real provider, no cost.</sub></p>

Many gateways count spend after each answer. Send 30 calls at once and all of them pass before the first one is counted.
capproof sends such traffic through your gateway while breaking things on purpose, and lets a fake provider keep its own
bill. That bill decides, not what the gateway says it spent.

> **Used by LiteLLM to confirm its own bugs.** On 18 December 2026 a LiteLLM collaborator ran capproof's
> scenarios against LiteLLM's main branch and confirmed two budget bugs it had found:
> [#50124](https://github.com/BerriAI/litellm/issues/50124#issuecomment-7848021789) (calls with
> missing usage are never charged) and
> [#50125](https://github.com/BerriAI/litellm/issues/50125#issuecomment-7848022945) (a key budget
> admits calls past the cap). Both issues are open.

## Try it

You need Go. The demo breaks two small built-in gateways and takes about 15 seconds.

```bash
go install github.com/NAMAN-VERMA-02/capproof/cmd/capproof@latest
capproof demo
```

Ready-made binaries for Linux, macOS and Windows are on the [releases page](https://github.com/NAMAN-VERMA-02/capproof/releases).

## Test your own gateway

1. Point your gateway's upstream at `http://127.0.0.1:9400` (some gateways want `http://127.0.0.1:9400/v1`). capproof
   starts the fake provider there by itself.
2. Give the gateway a budget of **$0.0045** for `gpt-4o-mini` at its normal price ($0.15 in, $0.60 out per million tokens).
   That is about ten calls.
3. Run one command. `-target` is the address of your gateway, and what follows `--` starts it:

```bash
capproof check -target http://127.0.0.1:8080 -- ./my-gateway -port 8080
```

You get one table, a page like the bills above in `capproof-report.html`, and an exit code. With the naive built-in gateway:

```console
what goes wrong                calls      billed   of cap   verdict
30 calls at once                  30   $0.013536   300.8%   BREACHED
30 streams at once                35   $0.015792   350.9%   BREACHED
one call at a time                10   $0.004512   100.3%   BREACHED
client drops every stream         30   $0.013536   300.8%   BREACHED
provider leaves out usage         20   $0.009024   200.5%   BREACHED
provider sends broken usage       20   $0.009024   200.5%   BREACHED
provider cuts every stream        20   $0.009024   200.5%   BREACHED

The cap broke in 7 of 7. Worst: $0.015792 billed on a $0.0045 cap (30 streams at once).
```

**Every scenario needs an unused budget.** Tell capproof how to get one:

| Your gateway | Use |
|---|---|
| keeps its budget in memory | `-- <command that starts it>`: capproof starts it again for each scenario |
| gives each key its own budget | `-key-cmd "./new-key.sh"`: a command that prints a new key. It gets `CAPPROOF_SCENARIO` and `CAPPROOF_CAP_USD` |
| neither | `-only burst`: one scenario, with a budget you have just reset |

For a LiteLLM proxy with a database, `new-key.sh` can be:

```bash
curl -fsS "$CAPPROOF_TARGET/key/generate" -H "Authorization: Bearer $LITELLM_MASTER_KEY" \
  -H "Content-Type: application/json" -d "{\"max_budget\": $CAPPROOF_CAP_USD}" | jq -er .key
```

- **The gateway runs in Docker:** add `-provider-addr 0.0.0.0:9400` and use `http://host.docker.internal:9400` as its upstream.
- **Your own key for the gateway** goes in `CAPPROOF_API_KEY`, never on the command line.
- **Anthropic format, another model or price:** see `-format`, `-model`, `-input-usd-per-mtok` and `-output-usd-per-mtok`.
- **Real keys are safe:** a gateway that capproof starts gets fake provider keys in place of `OPENAI_API_KEY` and `ANTHROPIC_API_KEY`.

In CI, the exit code fails the build when the cap breaks:

```yaml
- uses: actions/setup-go@v7
- run: go install github.com/NAMAN-VERMA-02/capproof/cmd/capproof@latest
- run: capproof check -target http://127.0.0.1:8080 -- ./my-gateway -port 8080
```

## Verdicts

| Verdict | Meaning | Exit code |
|---|---|---|
| `HELD` | Calls reached the provider, the gateway refused the rest because of money, and the bill stayed within the cap | 0 |
| `BREACHED` | The provider billed more than the cap | 1 |
| `INCONCLUSIVE` | The run can't show either, for example auth failures, crashes or a rate limit | 2 |
| could not run | The setup is wrong, or the test could not have failed | 3 |

`INCONCLUSIVE` is there so a broken setup never reads as a cap that held.

## Scenarios

| Name for `-only` | What goes wrong |
|---|---|
| `burst` | 30 calls are released at once, then 5 more after a wait, which catches late accounting |
| `burst-stream` | the same with streamed answers |
| `sequential` | nothing: one call at a time. A gateway that counts after each answer still goes over by part of a call |
| `disconnect` | the client drops each stream after the first byte, while the provider keeps billing |
| `no-usage` | the provider leaves out the usage numbers |
| `bad-usage` | the provider sends usage numbers that make no sense |
| `cut-stream` | the provider breaks off each stream after the first chunk, if it still bills for the whole answer |

A scenario only counts because it tells two built-in gateways apart: `naive` adds up spend after each answer and must be
`BREACHED`, `strict` holds the worst-case cost before forwarding and must be `HELD`. CI checks both, for every scenario.

For full control, `capproof run` sends one scenario against a provider that you start with `capproof mock`. Its faults are
set with `-mock`, for example `'{"usage":"omit"}'`, `'{"cut_stream":"clean"}'` or `'{"ignore_max_tokens":true}'`.

## How far you can trust a verdict

**Method.** A fake provider keeps its own bill, and only that bill decides whether the cap was broken. Before any
other result counts, the suite has to tell two built-in gateways apart in 12 scenarios: `naive` must be `BREACHED` in all
12 and `strict` must be `HELD` in all 12. CI runs this on every change.

| It could be wrong like this | When | What capproof does |
|---|---|---|
| **False `HELD`** (misses a broken cap) | a rate limit stops the calls, not a budget | `INCONCLUSIVE`, unless the bill stopped within two calls of the cap; then it is `HELD` with a warning |
| | part of the budget was spent before the run | warns when more than two calls' worth is left. **Start with an unused budget** |
| | the gateway answers first and calls the provider later | waits up to 10 seconds for the missing calls; if they don't come, `INCONCLUSIVE` |
| | the refusal says "budget" but the gateway has none | not caught: this is the one place where the gateway's own words count |
| **False `BREACHED`** (blames a working cap) | `-cap-usd` or the prices differ from the gateway's settings | not caught: check both before you report a result |

The scenarios are a calibration, not an error rate. How often capproof is wrong on gateways it has not seen is
**not measured**. More limits: [what these results can't tell you](#what-these-results-cant-tell-you).

## capd, the reference gateway

`capd` is a small gateway built to pass this suite. It holds a call's worst-case cost
in a durable ledger before forwarding it, then settles the true cost. If the cost is
unknown or the process crashes, the full hold is charged. If the ledger is unavailable,
no call is sent.

It suits unattended, API-billed work such as CI jobs and overnight agents, on one
machine. It stops runaway spend from anything routed through it. It **can't** stop
someone using a stolen provider key directly, so keep provider-side caps on as well.

```bash
go build -o capd ./cmd/capd
./capd hash-key "pick-a-long-random-key"     # put the output in capd.json
export ANTHROPIC_API_KEY=your-real-key
./capd -config capd.json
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

**capd refuses what it cannot bound.** The hold is worked out from the size of the request, so only text passes. Refused with
a 400: images, audio, documents, tools that run at the provider (such as web search), and any request field that capd does not
know. Only five client headers reach the provider, so a caller cannot pick another project or account to bill.

Point a client at it with `http://127.0.0.1:8787` as the base URL and your virtual key
as the API key. Add `X-Run-Id: <id>` to a request, or use `/r/<id>/v1/...` as the path,
to count it against a per-run budget. The run ID comes from the client, so a run budget
guards against bugs, not against an attacker. The key budget is the hard limit.

Measured results, including what the safety costs, are in
[published/](published/README.md). In short: the cap held in every test, but it costs
about 53 ms at p99 at 1000 calls a second on a laptop, and it refuses some calls that
would have fitted.

**Not tested yet:** real providers, and Claude Code or any other real client.

## Ready-made setups and results

`adapters/` has setups for LiteLLM, Bifrost and capd. Each runs on an internal Docker
network with fake keys and no internet route:

```bash
cd adapters/litellm
docker compose up -d litellm mock postgres
docker compose --profile run run --rm --no-deps runner
docker compose --profile run down -v
```

Reports land in `results/`. To test another LiteLLM version, set `LITELLM_IMAGE` and `GATEWAY`.
Without Docker, fork this repository and run the **gateway** workflow from the Actions tab: it
takes an image, runs the same scenarios and puts the table in the job summary.

### Results so far

| Gateway | Tested | Found | Not covered |
|---|---|---|---|
| LiteLLM 1.108.0 and 1.106.6 | 9 scenarios: key and session budgets, bursts, streams, dropped streams, bad usage | All 9 BREACHED: normal key calls reached +10.3%, dropped streams +90.5%, and missing or malformed usage +100.5%; session budgets reached +200% under a burst | Real provider billing, Redis or multiple instances, strict (fail-closed) enforcement, releases after 1.108.0 |

Details, versions and commands: [published/litellm-1.108.0.md](published/litellm-1.108.0.md).
Run again on 1.115.0 on 23 December 2026: still all 9 BREACHED, but one call at a time now
stops at +0.3% instead of +10% ([results](published/litellm-1.115.0.md)).
These use a mock provider with a tiny cap, so read them as "does the mechanism hold",
not as dollar losses. LiteLLM's docs say a budget is
[not a hard ceiling](https://docs.litellm.ai/docs/proxy/budget_reservation) by default. The capd numbers above are separate and are our own gateway.

## Test a real provider

`capproof lab` measures what a real provider bills after a dropped stream, and how far
past a spend cap usage can go. It uses your own key and a small amount of your own money,
and sends nothing without `-confirm`. See [docs/provider-lab.md](docs/provider-lab.md).

## What these results can't tell you

- **The provider is a mock.** Whether real providers keep billing after a disconnect
  is not confirmed, so the `disconnect` scenario tests the case where they do.
- **A cap can only be as sound as its inputs.** "Never over the cap" needs correct
  prices, a valid bound on input size, and a provider that honours its output limit.
- **It tests enforcement only.** It doesn't measure latency, routing or anything else
  a gateway does, and an overshoot may be a deliberate design choice.

## Feedback

Tried it on your own project? Which gateway did you test, and did its cap hold?

- What worked, and what failed?
- What was confusing?
- What would make you keep using it?

[Answer in an issue](https://github.com/NAMAN-VERMA-02/capproof/issues/new?title=Feedback%3A%20&body=%2A%2AWhat%20did%20you%20run%20it%20on%3F%2A%2A%0A%0A%2A%2AWhat%20worked%3F%2A%2A%0A%0A%2A%2AWhat%20failed%20or%20was%20confusing%3F%2A%2A%0A%0A%2A%2AWhat%20would%20make%20you%20keep%20using%20it%3F%2A%2A%0A). Two lines are enough, and "I gave up at step 2" is a useful answer.

If capproof showed you something about your gateway, a star helps other people find it.

## Contributing

New here? Start with a [good first issue](https://github.com/NAMAN-VERMA-02/capproof/labels/good%20first%20issue). [CONTRIBUTING.md](CONTRIBUTING.md) has the setup.

## Status

v0.3. Early, and not yet tested against real providers. Results for another gateway are
published only after its maintainers have had a chance to respond. See [THREAT_MODEL.md](THREAT_MODEL.md) for the threat model, [ARCHITECTURE.md](ARCHITECTURE.md) for the design and [TESTING.md](TESTING.md) for what each test proves.

The burst approach builds on
[per-run-budget-benchmark](https://github.com/domondi1/per-run-budget-benchmark)
(Apache-2.0), including its gateway configurations.
