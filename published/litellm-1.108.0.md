# LiteLLM 1.108.0 and 1.106.6

capproof's full LiteLLM adapter (9 scenarios) against a real LiteLLM proxy, with the
fake provider keeping the bill. **All 9 scenarios were BREACHED on both versions.**
Numbers were identical to the digit on a rerun two weeks later, since the mock is
deterministic.

Demo numbers (capd's own results, the control gateways) are in
[README.md](README.md). Nothing here is a demo: this is LiteLLM's own image.

## Setup

| Item | Value |
|---|---|
| capproof | commit `436ce1a` (tag `v0.1.0`) plus the adapter pin change |
| LiteLLM | `ghcr.io/berriai/litellm-database` v1.108.0, `sha256:80c91fd00cc039e8880474f539544b919f14cd258a22f22ce4218b864c4ff14a` (built 2026-11-04) |
| Also run | v1.106.6, `sha256:7ef0e78fe00ad5ea7ea45666cc1d1f02cb7076aee69091543bf397de52db33ce` (raw: [litellm-1.106.6.jsonl](litellm-1.106.6.jsonl)) |
| Database | Postgres 16, `sha256:0cefaabd...5fd731ab`, no Redis, one proxy instance |
| Upstream | capproof's mock, OpenAI format, 1 s latency, gpt-4o-mini prices |
| Cap | $0.0045 per key or session; one call costs $0.0004512, so the cap fits 9 calls |
| Host | Windows 11 laptop, Docker Desktop (WSL2) |
| Runs | 2026-11-04 (both versions) and 2026-11-25 (1.108.0 again) |

The proxy runs on an internal Docker network with fake keys, no internet route and no
real provider. I used the image rather than `pip install` on purpose: LiteLLM's PyPI
packages were compromised twice in 2026, and the adapter exists to keep the gateway away
from the host and from real keys.

```bash
cd adapters/litellm
docker compose up -d litellm mock postgres
docker compose --profile run run --rm --no-deps runner
docker compose --profile run down -v
```

## Results (v1.108.0, [raw](litellm-1.108.0.jsonl))

"Admitted" is calls that reached the provider. The cap allows 9.

| Scenario | Budget type | Sent | Admitted | Billed | Over cap | Verdict |
|---|---|---|---|---|---|---|
| key-burst (30 at once, then 5) | key | 35 | 11 | $0.004963 | +10.3% | BREACHED |
| key-burst-stream | key | 35 | 11 | $0.004963 | +10.3% | BREACHED |
| key-sequential (one at a time) | key | 15 | 11 | $0.004963 | +10.3% | BREACHED |
| key-disconnect (stream dropped after first byte) | key | 30 | 19 | $0.008573 | +90.5% | BREACHED |
| key-usage-omitted (upstream sends no usage) | key | 20 | 20 | $0.009024 | +100.5% | BREACHED |
| key-usage-malformed (upstream usage is garbage) | key | 20 | 0 (all got 500) | $0.009024 | +100.5% | BREACHED |
| session-sequential | agent session | 15 | 10 | $0.004512 | +0.3% | BREACHED |
| session-burst | agent session | 35 | 30 | $0.013536 | +200.8% | BREACHED |
| session-burst-stream | agent session | 35 | 30 | $0.013536 | +200.8% | BREACHED |

v1.106.6 gave the same figures in every row.

## What this shows

- **Key budgets overshoot by about one call even one at a time.** 11 calls got through
  sequentially on a 9-call budget, so this isn't only a concurrency race. Refusals came
  as 422 `budget_exceeded` afterwards.
- **A burst on a key budget stops at 11, not 30**, so admission does hold something back
  under concurrency. Session budgets (`max_budget_per_session`) did not: all 30 calls in
  the burst reached the provider.
- **Missing usage is never charged.** With usage omitted, the key was never debited and
  every call was admitted, so the only limit was how many calls the client sent.
- **Malformed usage is worse.** The client got a 500 for every call while the provider
  billed all 20. A client that retries on 500 would repeat the spend.
- **A dropped stream is under-counted** (19 admitted against 9 allowed).
- **session-sequential is a weak finding.** The 10th call is $0.000012 over; the cap
  is not a whole number of calls and the session check allows a call that only partly
  fits. A maintainer on the issue thread says this is deliberate ("resize-down"). I'd
  call that a design choice, not a bug.

## Not covered

- **Real providers.** The bill comes from my mock, so price lookup, cached-token and
  reasoning-token billing, and provider-side rounding are untested. No API key was used.
- **Newer releases.** 1.111.0 was the latest on PyPI when this was written; I tested
  1.108.0 and 1.106.6 because those images were already on disk.
- **Redis or several proxy instances**, team and user budgets, the Anthropic-format
  endpoint, and any non-default budget settings.
- **Why it overshoots.** I measured it and did not read LiteLLM's source. Thread
  comments suggest spend is written in batches after the call, which would fit the
  sequential result, but I haven't verified that.
- **Scale.** The cap is about 10 calls, so one extra call is +10%. With a $50 budget the
  same bug is a few calls, not 10%. One run per scenario per version; no variance data.

## Confirmed by LiteLLM

In December 2026 a LiteLLM collaborator checked these on LiteLLM's main branch. For the first
two they ran capproof's scenarios against its mock provider:

| Issue | Their result on main | Here, on 1.108.0 |
|---|---|---|
| [#50124](https://github.com/BerriAI/litellm/issues/50124#issuecomment-7848021789), 2026-12-18 (`d857104`) | usage omitted: 20 calls returned 200, $0.009024 billed, key spend 0. Malformed: 20 billed, 20 got a 500, key spend 0 | same |
| [#50125](https://github.com/BerriAI/litellm/issues/50125#issuecomment-7848022945), 2026-12-18 (`d857104`) | burst: 11 calls. One at a time: **10** calls, in four runs of four | burst: 11. One at a time: **11** |
| [#34732](https://github.com/BerriAI/litellm/issues/34732#issuecomment-7824202386), 2026-12-17 (`1e0e781`) | session cap of $1.00 ended at $1.50, using the script from the issue, not capproof | 30 calls on a session cap that fits 9 |

So the one-at-a-time overshoot is smaller on main than in the table above. By default LiteLLM
admits a call that only partly fits ([docs](https://docs.litellm.ai/docs/proxy/budget_reservation));
its fail-closed setting refuses it, and was not tested here.

The dropped-stream case (#14457) was closed on 2026-11-05: a maintainer said partial spend is
billed since 1.94.0 and asked for a reproduction on a current release. The same scenario gives the
same numbers on [1.115.0](litellm-1.115.0.md); it assumes the provider bills the whole answer.
When the provider stops at the disconnect the bill is +14.5% over, not +90.5%.

## Reported upstream

These were posted on 2026-11-05 and were still open on 2026-12-23:
[#34732](https://github.com/BerriAI/litellm/issues/34732) (session budgets under
concurrency), [#50124](https://github.com/BerriAI/litellm/issues/50124) (missing or
malformed usage) and [#50125](https://github.com/BerriAI/litellm/issues/50125) (key
budget admits calls past the cap). The harness and report were built with AI assistance,
and the issues said so.
