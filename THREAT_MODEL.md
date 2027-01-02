# Threat model

capproof runs gateways it does not trust, so the gateway under test is treated as
the attacker. A gateway must not be able to:

| Attack | Defence |
|---|---|
| Reset or read the oracle to hide a breach | Oracle routes need a token only the runner holds |
| Fake successes, or delay real calls until the bill has been read | Successes above provider calls are INCONCLUSIVE, not HELD, in every scenario; the runner waits up to 10 seconds for late calls |
| Bill calls from another run into this one | Every prompt carries the run ID; billed calls without it are INCONCLUSIVE |
| Pass by failing: auth errors, crashes, dead ports | HELD requires calls reaching the provider, and either a bill within two calls of the cap or a refusal that names a budget |
| Forge output or plant escape codes in a terminal | Gateway text is stripped of control and bidi characters, and escaped in the report page |
| Get a secret published in a report | The API key, the oracle token and `-H` values of 8 characters or more are redacted; URLs with credentials are refused |
| Exhaust the runner | Per-call timeouts, bounded samples and headers |
| Reach the internet or the host | Containers run on an internal network with no real keys and privileges dropped |
| Spend real money when `check` starts it | It gets fake provider keys in place of `OPENAI_API_KEY` and `ANTHROPIC_API_KEY`. Keys under other names are not replaced |
| Carry a used budget into the next scenario | `check` starts it again or gets a new key each time, and stops if the old one still answers |

capd has the opposite problem: its callers may try to spend more than their budget.

| Attack on capd | Defence |
|---|---|
| Send something that costs more than its bytes: image, audio or document links, provider-side tools, a conversation kept on the server | Only known fields, text content and client-side tools are accepted |
| Repeat a field so that capd and the provider read different values | A repeated key at any depth is refused |
| Bill another project or account | Only five client headers are forwarded |
| Hold connections open without a key | The body must arrive within 60 seconds, counted from before the login |


## Limits

- **A report is self-reported.** Nothing signs it. Trust a result only after
  rerunning it: images are pinned by digest and every run prints its settings.
- **Oracle token in compose files.** It is a fixed test value, kept from the gateway
  by not passing it to that container. Do not reuse it. The mock generates a random
  token when none is set.
- **Control gateways are test fixtures.** They have no authentication and are not
  for production traffic.
- **The mock provider is not hardened for the internet.** It binds to loopback by
  default.
- **A gateway can lie about its reason.** One that calls a rate limit "budget exceeded" far below the cap gets HELD,
  with a warning about the unused budget.
- **The budget must be unused when the run starts.** Earlier spend is invisible to the oracle and can hide an overshoot.
- **Verdicts assume honest settings.** The `-cap-usd` value must match the budget
  configured on the gateway, and prices must match on both sides.
