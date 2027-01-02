# Changelog

## Unreleased

- A key passed with `-H` is now redacted when the gateway repeats it. Before, it could end up in the report, so check
  reports that you have shared if you pass keys this way.

## v0.3.0

### New
- `capproof check` tests your own gateway with one command. It starts the fake provider, runs seven scenarios with a fresh
  budget each, and gives a table, a report page and an exit code. Before, this took three programs, a token and one command
  per scenario.
- The report page says why the cap broke: which kinds of calls your gateway does not count, with the proof, a replay of
  the run, one change to make, and an estimate for your own budget. `-compare` shows what a fix changed.
- A new fault: the provider cuts the stream before the usage arrives (`cut_stream`). A user on r/golang asked for it.

### Fixed verdicts
Two results could read `HELD` when they should not.
- A rate limit that stopped the calls counted as a budget (#18). `HELD` now needs a bill close to the cap, or a refusal that names a budget.
- In `disconnect`, a gateway that answered first and called the provider later passed (#19). It is now `INCONCLUSIVE`, or `BREACHED` if the late calls arrive in time.

### capd: security, please upgrade
capd works out its hold from the size of a request. Some requests cost more than their size shows, and passed.
- Images, audio, documents, provider-side tools and unknown request fields are now refused.
- Only five client headers are forwarded. Before, `OpenAI-Project` and others crossed.
- A request body must arrive within 60 seconds, also before the login and on the free routes.
- The hold covers the prompt that a provider adds for tools.
- A provider that cannot be reached no longer uses up the budget (#20).
- Starting capd a second time no longer charges the open calls of the running one (#24).

### Also in this version, by contributors
- capd: two keys with the same name are refused (#30), and refused calls no longer count against `usd_per_minute` (#31), by @henrivalle.
- capd: model lists go to the configured provider and keep their query string (#32), by @Lazarus-coder.
- capd: prompts with `<`, `>` or `&` no longer grow when streaming (#42), by @namanraii.
- capd: the port and the ledger are claimed before open holds are charged (#43), by @Aditya27-02.
- Docs: the overshoot numbers for LiteLLM were corrected (#28), and a bug form, support page and FAQ were added (#34, #35, #37), by @lw-liuwang and @zaiduuxd.

### Upgrading
- **capd:** clients that send images or documents get a 400 now. A key name with a colon in it is refused: rename the key, which starts its budget from zero.
- **`capproof run`:** the JSON report has new fields: `budget_refusals`, `refused`, and every call with its times (`calls`, `bill`). Some runs that were `HELD` are now `INCONCLUSIVE`.
- Everything else works as before.
