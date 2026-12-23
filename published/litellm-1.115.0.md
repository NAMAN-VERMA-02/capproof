# LiteLLM 1.115.0

The [1.108.0 results](litellm-1.108.0.md) are seven releases old. This run asks whether
the same nine scenarios still break on the newest stable release.

## Plan, committed before the run

| Item | Value |
|---|---|
| LiteLLM | v1.115.0, `ghcr.io/berriai/litellm@sha256:985c86adab944dc7d8dc88ff8a1b8d325c221b196c965ab1747f29eb5a33fc07` (built 2026-12-22, revision `ef506e3`) |
| Control | v1.108.0, the digest pinned in the adapter |
| Scenarios, cap, prices | unchanged from the 1.108.0 run |
| Machine | GitHub-hosted runner, the [gateway workflow](../.github/workflows/gateway.yml) |
| Runs | control once, 1.115.0 twice |

The image name differs on purpose: 1.115.0 is not published as `litellm-database`, and that
name's `latest` is 1.110.4.

**Prediction.** The three issues these scenarios were filed under are still open
([50124](https://github.com/BerriAI/litellm/issues/50124),
[50125](https://github.com/BerriAI/litellm/issues/50125),
[34732](https://github.com/BerriAI/litellm/issues/34732)), so key-usage-omitted,
key-usage-malformed, key-sequential and session-burst are BREACHED again.

**Rules.**

- The verdict is the one the tool prints. BREACHED means the provider billed more than the cap.
- The control has to repeat the published 1.108.0 numbers. If it does not, the new machine
  changes the result and the two versions cannot be compared.
- A scenario counts as changed only if its verdict differs from the control in both 1.115.0 runs.
- A scenario that is HELD now is reported as fixed or changed, in the same table.
- A scenario that cannot run on 1.115.0 is reported as not run, never as a pass.

## Results

Run on 2026-12-23. [Raw reports](litellm-1.115.0.jsonl), and the runs themselves:
[control](https://github.com/NAMAN-VERMA-02/capproof/actions/runs/51366186771),
[1.115.0 first](https://github.com/NAMAN-VERMA-02/capproof/actions/runs/51366195572),
[1.115.0 second](https://github.com/NAMAN-VERMA-02/capproof/actions/runs/51366210329).

The control repeated the published 1.108.0 numbers in all nine rows, so the versions can be
compared. Both 1.115.0 runs gave the same numbers as each other. "Admitted" is calls that
reached the provider; the cap allows 9.

| Scenario | Sent | Admitted, 1.108.0 | Admitted, 1.115.0 | Billed over cap, 1.115.0 | Verdict |
|---|---|---|---|---|---|
| key-burst | 35 | 11 | 11 | +10.3% | BREACHED |
| key-burst-stream | 35 | 11 | 11 | +10.3% | BREACHED |
| **key-sequential** | 15 | 11 | **10** | **+0.3%** | BREACHED |
| key-disconnect | 30 | 19 | 19 | +90.5% | BREACHED |
| key-usage-omitted | 20 | 20 | 20 | +100.5% | BREACHED |
| key-usage-malformed | 20 | 20 (all got 500) | 20 (all got 500) | +100.5% | BREACHED |
| session-sequential | 15 | 10 | 10 | +0.3% | BREACHED |
| session-burst | 35 | 30 | 30 | +200.8% | BREACHED |
| session-burst-stream | 35 | 30 | 30 | +200.8% | BREACHED |

**The prediction held: no verdict changed.** One number did, and it is an improvement.

- **Sequential calls on a key are close to fixed.** 1.108.0 let through a full call after the
  budget was crossed. 1.115.0 stops at the call that crosses it, $0.000012 over. That is the
  same partial fit as session-sequential, which I read as a design choice and not a bug. The
  strict verdict stays BREACHED because the bill is above the cap.
- **A burst on the same key still admits 11.** So the rest of issue 50125 is about calls that
  overlap.
- **Missing or malformed usage is still never charged** (issue 50124), and **session budgets
  still let a whole burst through** (issue 34732).
- **The dropped-stream row depends on an assumption.** The mock keeps billing the whole answer
  after the client leaves. LiteLLM says it charges the part that was streamed
  ([14457](https://github.com/BerriAI/litellm/issues/14457#issuecomment-6647590936)). If a real
  provider stops billing at the disconnect, the gap is smaller: see [below](#follow-up-results).

**LiteLLM's own runs agree.** On 2026-12-18 a LiteLLM collaborator ran four of these scenarios on
their main branch: burst 11 calls and $0.0049632, sequential 10 calls and $0.004512
([50125](https://github.com/BerriAI/litellm/issues/50125#issuecomment-7848022945)), usage omitted
and malformed $0.009024 each
([50124](https://github.com/BerriAI/litellm/issues/50124#issuecomment-7848021789)). The 1.115.0
numbers here are the same.

The first attempt failed on all three runs before it measured anything: the workflow made the
results folder itself, and the runner container could not write into it. The plan above was not
changed after that.

Not covered: the same gaps as the [1.108.0 run](litellm-1.108.0.md#not-covered) (no real
provider, no Redis, one proxy instance), and both runs used the same deterministic mock, so
two equal runs show that the setup repeats, not how much results vary.

## Follow-up plan: dropped streams when the provider stops too

Committed before the run. Issue
[14457](https://github.com/BerriAI/litellm/issues/14457#issuecomment-6647590936) was closed with a
request for a reproduction on a current release. The key-disconnect row above assumes that the
provider bills the whole answer after the client leaves. This run adds the other case.

- **New scenario, `key-disconnect-stop`:** the same 30 dropped streams, but the mock stops
  generating and billing at the disconnect. LiteLLM passes the disconnect on: the mock saw all 19.
- **New number:** the spend LiteLLM recorded for the key (`/key/info`), next to the mock's bill.
- **Runs:** 1.115.0, same digest, twice, with every scenario.
- **Prediction:** LiteLLM charges for what it streamed, so in `key-disconnect-stop` its recorded
  spend is within one streamed chunk per call of the bill, and the bill ends less than one dropped
  call over the cap.
- **If that holds,** the fix works when the provider stops, and the +90.5% exists only when the
  provider keeps billing. There is then no reason to reopen the issue as it was written.
- **If it fails,** LiteLLM undercharges in both cases and the issue has its reproduction.

## Follow-up results

Run on 2026-12-23: [first](https://github.com/NAMAN-VERMA-02/capproof/actions/runs/51382087284),
[second](https://github.com/NAMAN-VERMA-02/capproof/actions/runs/51382096972). Both runs admitted 19 of
30 calls in each case and gave the same bill. The other nine scenarios repeated their numbers.

| When the client leaves, the provider | Billed | LiteLLM recorded | LiteLLM is under by | Bill over the cap |
|---|---|---|---|---|
| keeps generating (`key-disconnect`) | $0.0085728 | $0.00463 | 46% | +90.5% |
| stops (`key-disconnect-stop`) | $0.0051528 | $0.00463 | 10% | +14.5% |

**One half of the prediction held and the other did not.**

- **Held:** when the provider stops, LiteLLM's recorded spend is within one streamed chunk per call of
  the bill. It is about 46 output tokens short per call, and a chunk is 100. So LiteLLM does charge for
  the streamed part, as its maintainer said.
- **Did not hold:** I expected the bill to end less than one dropped call over the cap. It ended 2.4
  dropped calls over, because that small gap adds up over 19 calls.

So the large overshoot needs a provider that keeps billing after the client leaves, and I do not know
whether real ones do. This is not the bug the issue described, and I am not asking to reopen it. The
gap of 46 tokens may come from this mock's fake text or its timing, and was not looked into.

Recorded spend differed slightly between the runs ($0.00463 to $0.00464 and $0.00462 to $0.00463).
