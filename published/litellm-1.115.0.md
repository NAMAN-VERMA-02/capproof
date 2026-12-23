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
