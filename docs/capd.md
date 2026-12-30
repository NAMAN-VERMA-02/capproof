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
