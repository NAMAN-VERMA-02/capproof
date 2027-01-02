# capproof

**Your LLM gateway says the budget is $50. capproof checks if it really stops there.**

[![ci](https://github.com/NAMAN-VERMA-02/capproof/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/NAMAN-VERMA-02/capproof/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/NAMAN-VERMA-02/capproof)](https://github.com/NAMAN-VERMA-02/capproof/releases)
[![license](https://img.shields.io/github/license/NAMAN-VERMA-02/capproof)](LICENSE)

<p align="center"><img src="docs/replay.webp" width="900" alt="A replay in slow motion. 30 calls leave at the same moment. The line of forwarded money crosses the cap at the 10th call, long before the first call has finished. Beside it the provider's bill is printed line by line, with your cap drawn between the 9th and the 10th call."></p>

<p align="center"><sub>One moment from a real report: 30 calls sent at once, slowed down about 100 times. The cap is gone before the first answer is back.</sub></p>

Many gateways count spend after each answer. Send 30 calls at once, and all of them pass before the first one is counted.
capproof does that to your gateway on purpose, and tells you **which calls it does not count, when the cap broke, and what to
change**. No API key, no real provider, no cost.

> **Used by LiteLLM to confirm its own bugs.** On 18 December 2026 a LiteLLM collaborator ran capproof's
> scenarios against LiteLLM's main branch and confirmed two budget bugs it had found:
> [#50124](https://github.com/BerriAI/litellm/issues/50124#issuecomment-7848021789) (calls with
> missing usage are never charged) and
> [#50125](https://github.com/BerriAI/litellm/issues/50125#issuecomment-7848022945) (a key budget
> admits calls past the cap). Both issues are open.

## Try it

You need Go, or a [ready-made binary](https://github.com/NAMAN-VERMA-02/capproof/releases) for Linux, macOS or Windows.

```bash
go install github.com/NAMAN-VERMA-02/capproof/cmd/capproof@latest
capproof demo      # breaks two small built-in gateways, 15 seconds
```

## Test your own gateway

1. **Point its upstream at `http://127.0.0.1:9400`** (some gateways want `/v1` at the end). capproof starts the fake provider there.
2. **Give it a budget of $0.0045** for `gpt-4o-mini` at $0.15 in and $0.60 out per million tokens. That is about ten calls.
3. **Run one command.** What follows `--` starts your gateway:

```bash
capproof check -target http://127.0.0.1:8080 -- ./my-gateway -port 8080
```

A little over a minute later you have a table, the reason, an exit code for CI, and `capproof-report.html`.

<details>
<summary><b>What it prints</b></summary>

```console
what goes wrong                calls      billed   of cap   verdict
many calls at once                30   $0.013536   300.8%   BREACHED
many streams at once              35   $0.015792   350.9%   BREACHED
one call at a time                10   $0.004512   100.3%   BREACHED
client drops every stream         35   $0.015792   350.9%   BREACHED
provider leaves out usage         25    $0.01128   250.7%   BREACHED
provider sends broken usage       25    $0.01128   250.7%   BREACHED
provider cuts every stream        25    $0.01128   250.7%   BREACHED

The cap broke in 7 of 7 tests. Worst: $0.015792 billed on a $0.0045 cap (many streams at once).

Why, and how far each can go:
  Some calls are not counted: streams, answers without usage and answers with broken usage (no limit in this run)
  Calls at the same time do not see each other (as many calls as run at once)
  The last call may cost more than what is left (one call)
One change fixes this: reserve the worst case of a call, its input plus max_tokens, before you forward it, and
swap in the real cost when it ends, also after an error.
```

</details>

**Every scenario needs an unused budget.** If capproof cannot restart your gateway, tell it how to get one:

| Your gateway | Use |
|---|---|
| keeps its budget in memory | `-- <command that starts it>`: capproof starts it again for each scenario |
| gives each key its own budget | `-key-cmd "./new-key.sh"`: a command that prints a new key |
| neither | `-only burst`: one scenario, with a budget you have just reset |

<details>
<summary><b>LiteLLM</b></summary>

For a LiteLLM proxy with a database, which it needs for keys with a budget.

1. In its `config.yaml`, send the model to capproof:

```yaml
model_list:
  - model_name: gpt-4o-mini
    litellm_params:
      model: openai/gpt-4o-mini
      api_base: http://127.0.0.1:9400/v1   # LiteLLM in Docker: http://host.docker.internal:9400/v1
      api_key: anything
```

2. Save this as `new-key.sh` and run `chmod +x new-key.sh`. It needs `curl` and `jq`:

```bash
#!/bin/sh
curl -fsS "$CAPPROOF_TARGET/key/generate" -H "Authorization: Bearer $LITELLM_MASTER_KEY" \
  -H "Content-Type: application/json" -d "{\"max_budget\": $CAPPROOF_CAP_USD}" | jq -er .key
```

3. Run the check. With LiteLLM in Docker, add `-provider-addr 0.0.0.0:9400`:

```bash
export LITELLM_MASTER_KEY=your-master-key
capproof check -target http://127.0.0.1:4000 -key-cmd "./new-key.sh"
```

Tried like this on LiteLLM 1.108.0 in Docker, on 30 December 2026.

</details>

<details>
<summary><b>Docker, other models, your own key, CI</b></summary>

- **The gateway runs in Docker:** add `-provider-addr 0.0.0.0:9400` and use `http://host.docker.internal:9400` as its upstream.
- **Anthropic format, another model or price:** `-format`, `-model`, `-input-usd-per-mtok`, `-output-usd-per-mtok`.
- **Your own key for the gateway** goes in `CAPPROOF_API_KEY`, never on the command line.
- **Real provider keys are safe:** a gateway that capproof starts gets fake ones in place of `OPENAI_API_KEY` and `ANTHROPIC_API_KEY`.
- **In CI** use the composite action on an Ubuntu runner, after checking out and preparing your gateway:

```yaml
- uses: NAMAN-VERMA-02/capproof@<release-tag-or-commit>
  with:
    target: http://127.0.0.1:8080
    gateway: ./my-gateway -port 8080
```

Use a release tag or commit that contains the action. It builds capproof from that exact
version. The action sets up the latest stable Go for the job.
Point the gateway at the fake upstream `http://127.0.0.1:9400` and set its
budget and model prices to match: $0.15 input and $0.60 output per million tokens.
For other prices, a different provider bind address, or `-key-cmd`, use the CLI directly.
Optional inputs: `cap` (default `0.0045` dollars), `format` (`openai` by default),
`model` (`gpt-4o-mini`), and `scenarios` (a comma-separated list; empty runs all).
For an already-running gateway with an unused budget, omit `gateway` and select one scenario.

The gateway input is a trusted Bash startup command, run from the caller's workspace and
restarted for each scenario. Do not pass untrusted event data into this command.
The action fails on any nonzero check exit code and uploads the HTML report when one
is generated, even if the cap breaks. Its `exit-code`, `report-path`, and `artifact-id`
outputs expose the check result, intended local report path, and uploaded artifact ID
(if generated and uploaded).

</details>

## What the report tells you

One HTML file, no outside resources.

<p align="center"><img src="docs/counts.webp" width="860" alt="A tally sheet called What your gateway counts. One stroke is one call. Ordinary calls: the provider billed 10, the gateway counted all of them. Streams: 35 billed, none of them counted. Streams the client drops: 35 billed, none counted. The last column says how the run shows it."></p>

| Your question | On the page |
|---|---|
| Which calls does it not count? | the tally sheet above, with the proof for each kind of call |
| When did the cap break? | the replay: every call, the money on its way and the money billed |
| What do I change? | one change in pseudo code, with the lines marked that your gateway needs |
| What would it cost at my size? | an estimate for your budget, with its formula |
| Did my fix work? | run it again with `-compare capproof-report.html` |

## How it works

<p align="center"><img src="docs/how.svg" width="860" alt="capproof sends calls to your gateway, which has a budget of $0.0045. The gateway forwards them to a fake provider that capproof runs, and that sometimes leaves out usage or cuts a stream. The fake provider keeps its own bill. That bill decides whether the cap broke. Nobody asks the gateway what it spent."></p>

## Scenarios

| `-only` | What goes wrong |
|---|---|
| `burst` | many calls at once (30, or more with a larger cap) |
| `burst-stream` | the same with streamed answers |
| `sequential` | nothing: one call at a time |
| `disconnect` | the client drops each stream after the first byte, while the provider keeps billing |
| `no-usage` | the provider leaves out the usage numbers |
| `bad-usage` | the provider sends usage numbers that make no sense |
| `cut-stream` | the provider breaks off each stream after the first chunk, if it still bills the whole answer |

Each one ends with 5 late calls after a wait (`-settle`, 5 seconds). They tell a gateway that counts late from one that does
not count at all.

## Verdicts

| Verdict | Meaning | Exit code |
|---|---|---|
| `HELD` | the gateway refused calls because of money, and the bill stayed within the cap | 0 |
| `BREACHED` | the provider billed more than the cap | 1 |
| `INCONCLUSIVE` | the run can't show either: auth failures, crashes, a rate limit. **Not a pass** | 2 |
| could not run | the setup is wrong, or the test could not have failed | 3 |

<details>
<summary><b>How far you can trust a verdict, and when it can be wrong</b></summary>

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
**not measured**. More limits: [limits](#limits).

</details>

## Results so far

| Gateway | Result |
|---|---|
| LiteLLM 1.106.6, 1.108.0 | all 9 scenarios `BREACHED`: normal calls +10.3%, dropped streams +90.5%, missing usage +100.5%, session budgets +200% under a burst ([details](published/litellm-1.108.0.md)) |
| LiteLLM 1.115.0 | still all 9 `BREACHED`, but one call at a time now stops at +0.3% instead of +10% ([details](published/litellm-1.115.0.md)) |
| capd, our own | 7 of 7 `HELD` ([details, with what the safety costs](published/README.md)) |

The cap is tiny and the provider is fake: read this as "does the mechanism hold", not as dollar losses. LiteLLM's docs say
that a budget is [not a hard ceiling](https://docs.litellm.ai/docs/proxy/budget_reservation) by default. Results for another
gateway are published only after its maintainers have had a chance to respond.

## Also in this repository

| | |
|---|---|
| [`capd`](docs/capd.md) | a small gateway that passes this suite: it reserves the worst case of a call before forwarding it |
| [`docs/report-json.md`](docs/report-json.md) | every field in the `-json` report, for scripts and CI |
| [`adapters/`](adapters/README.md) | ready-made Docker setups for LiteLLM, Bifrost and capd |
| [`capproof lab`](docs/provider-lab.md) | measures what a real provider bills after a dropped stream, with your own key and a little of your own money |
| `capproof run` and `mock` | one scenario with every setting in your hands: `capproof run -h` |

## Limits

- **The provider is a mock.** Whether real providers keep billing after a disconnect
  is not confirmed, so the `disconnect` scenario tests the case where they do.
- **A cap can only be as sound as its inputs.** "Never over the cap" needs correct
  prices, a valid bound on input size, and a provider that honours its output limit.
- **It tests enforcement only.** It doesn't measure latency, routing or anything else
  a gateway does, and an overshoot may be a deliberate design choice.
- **Early:** v0.3, and not yet tested against real providers.

## Help and contributing

Tried it on your gateway? [Tell me what worked and where you got stuck](https://github.com/NAMAN-VERMA-02/capproof/issues/new?title=Feedback%3A%20&body=%2A%2AWhat%20did%20you%20run%20it%20on%3F%2A%2A%0A%0A%2A%2AWhat%20worked%3F%2A%2A%0A%0A%2A%2AWhat%20failed%20or%20was%20confusing%3F%2A%2A%0A%0A%2A%2AWhat%20would%20make%20you%20keep%20using%20it%3F%2A%2A%0A). Two lines are
enough, and "I gave up at step 2" is a useful answer. If capproof showed you something, a star helps other people find it.

New here? Start with a [good first issue](https://github.com/NAMAN-VERMA-02/capproof/labels/good%20first%20issue) and
[CONTRIBUTING.md](CONTRIBUTING.md). Design: [ARCHITECTURE.md](ARCHITECTURE.md), [TESTING.md](TESTING.md),
[THREAT_MODEL.md](THREAT_MODEL.md). What changed: [CHANGELOG.md](CHANGELOG.md).

The burst approach builds on [per-run-budget-benchmark](https://github.com/domondi1/per-run-budget-benchmark) (Apache-2.0),
including its gateway configurations.
