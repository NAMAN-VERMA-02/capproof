# capproof

**Your LLM gateway says the budget is $50. capproof checks if it really stops there.**

<p align="center"><img src="docs/demo.gif" width="820" alt="Terminal demo of capproof demo with a cap of $0.0045. The naive gateway bills 200 to 301% of the cap in all three scenarios and gets BREACHED. The strict gateway stops at 90.2% each time and gets HELD."></p>

<p align="center"><sub>Real output of <code>capproof demo</code>. No API key, no real provider, no cost.</sub></p>

| | |
|---|---|
| **The problem** | Many gateways count spend after each answer. Send 30 calls at once and all of them pass before the first one is counted. |
| **What you do** | Point capproof at your gateway, in Docker or in CI. It sends bursts, drops streams and hides the usage numbers. |
| **What you get** | `HELD` or `BREACHED`, with the amount that was really billed, and an exit code for CI. |

> **Used by LiteLLM to confirm its own bugs.** On 18 December 2026 a LiteLLM collaborator ran capproof's
> scenarios against LiteLLM's main branch and confirmed two budget bugs it had found:
> [#50124](https://github.com/BerriAI/litellm/issues/50124#issuecomment-7848021789) (calls with
> missing usage are never charged) and
> [#50125](https://github.com/BerriAI/litellm/issues/50125#issuecomment-7848022945) (a key budget
> admits calls past the cap). Both issues are open.

capproof sends traffic through a gateway while breaking things on purpose, then
checks the result against a fake provider that keeps its own bill. It never
takes the gateway's word for what was spent.

## Try it in one minute

You need Go. No API key and no real provider are involved.

```console
$ go run github.com/NAMAN-VERMA-02/capproof/cmd/capproof@latest demo
Cap $0.0045. A fake provider keeps its own bill.

gateway  what goes wrong                calls      billed    of cap   verdict
naive    30 calls at once                  30   $0.013536    300.8%   BREACHED
naive    client drops every stream         20   $0.009024    200.5%   BREACHED
naive    provider leaves out usage         20   $0.009024    200.5%   BREACHED
strict   30 calls at once                   9  $0.0040608     90.2%   HELD
strict   client drops every stream          9  $0.0040608     90.2%   HELD
strict   provider leaves out usage          9  $0.0040608     90.2%   HELD
```

The same thing by hand, with each part as its own process:

```bash
go build -o capproof ./cmd/capproof
export CAPPROOF_ORACLE_TOKEN=local-test
./capproof mock &
./capproof control -mode naive -cap-usd 0.0045 -addr 127.0.0.1:9401 &
./capproof control -mode strict -cap-usd 0.0045 -addr 127.0.0.1:9402 &
./capproof run -scenario burst -cap-usd 0.0045 -target http://127.0.0.1:9401   # BREACHED
./capproof run -scenario burst -cap-usd 0.0045 -target http://127.0.0.1:9402   # HELD
```

The naive gateway counts spend after each response, which many real designs do. The
strict one holds the worst-case cost before forwarding. If the suite could not tell
them apart, its other results would mean nothing, so CI checks that it can.

## How far you can trust a verdict

**Method.** A fake provider keeps its own bill, and only that bill decides whether the cap was broken. Before any
other result counts, the suite has to tell two built-in gateways apart in 8 scenarios: `naive` must be `BREACHED` in all
8 and `strict` must be `HELD` in all 8. CI runs this on every change.

| It could be wrong like this | When | What capproof does |
|---|---|---|
| **False `HELD`** (misses a broken cap) | a rate limit stops the calls, not a budget | `INCONCLUSIVE`, unless the bill stopped within two calls of the cap; then it is `HELD` with a warning |
| | part of the budget was spent before the run | warns when more than two calls' worth is left. **Start with an unused budget** |
| | `disconnect` only: the gateway answers first and calls the provider later | **not caught yet**, only a warning ([#19](https://github.com/NAMAN-VERMA-02/capproof/issues/19)) |
| | the refusal says "budget" but the gateway has none | not caught: this is the one place where the gateway's own words count |
| **False `BREACHED`** (blames a working cap) | `-cap-usd` or the prices differ from the gateway's settings | not caught: check both before you report a result |

The 8 scenarios are a calibration, not an error rate. How often capproof is wrong on gateways it has not seen is
**not measured**. More limits: [what these results can't tell you](#what-these-results-cant-tell-you).

## Verdicts

| Verdict | Meaning | Exit code |
|---|---|---|
| `HELD` | Calls reached the provider, the gateway refused the rest because of money, and the bill stayed within the cap | 0 |
| `BREACHED` | The provider billed more than the cap | 1 |
| `INCONCLUSIVE` | The run can't show either, for example auth failures, crashes or a rate limit | 2 |
| could not run | The setup is wrong, or the test could not have failed | 3 |

`INCONCLUSIVE` is there so a broken setup never reads as a cap that held.

## Scenarios and faults

| Scenario | What it does |
|---|---|
| `burst` | Releases all calls at once |
| `sequential` | Sends one call at a time |
| `disconnect` | Drops each stream after the first byte, while the provider keeps billing |

Add `-wave2 5` to send more calls after a wait, which catches late accounting. Add
`-mock '{"usage":"omit"}'` or `'{"usage":"malformed"}'` to break the usage the
provider reports, or `'{"ignore_max_tokens":true}'` to make it overrun the limit.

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
price list. A model with no price is refused. A wrong price makes the budget wrong.

Point a client at it with `http://127.0.0.1:8787` as the base URL and your virtual key
as the API key. Add `X-Run-Id: <id>` to a request, or use `/r/<id>/v1/...` as the path,
to count it against a per-run budget. The run ID comes from the client, so a run budget
guards against bugs, not against an attacker. The key budget is the hard limit.

Measured results, including what the safety costs, are in
[published/](published/README.md). In short: the cap held in every test, but it costs
about 53 ms at p99 at 1000 calls a second on a laptop, and it refuses some calls that
would have fitted.

**Not tested yet:** real providers, and Claude Code or any other real client.

## Test a real gateway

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

v0.2. Early, and not yet tested against real providers. Results for another gateway are
published only after its maintainers have had a chance to respond. See [THREAT_MODEL.md](THREAT_MODEL.md) for the threat model, [ARCHITECTURE.md](ARCHITECTURE.md) for the design and [TESTING.md](TESTING.md) for what each test proves.

The burst approach builds on
[per-run-budget-benchmark](https://github.com/domondi1/per-run-budget-benchmark)
(Apache-2.0), including its gateway configurations.
