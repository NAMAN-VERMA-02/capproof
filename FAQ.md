# Frequently asked questions

## What does capproof test?

capproof checks whether an LLM spend cap still holds when things go wrong. It sends traffic through a gateway while breaking things on purpose, then compares the result against its own bill.

## Do I need an API key to try it?

No. The demo in the [README](README.md) uses Go with a fake provider, so no API key and no real provider are involved.

## What do the verdicts mean?

- HELD (exit code 0): calls reached the provider, the gateway refused the rest because of money, and the bill stayed within the cap.
- BREACHED (exit code 1): the provider billed more than the cap.
- INCONCLUSIVE (exit code 2): the run cannot show either result, for example because of auth failures, crashes or a rate limit.
- Could not run (exit code 3): the setup is wrong, or the test could not have failed, so the result should not be read as a cap that held.

## Which scenarios are included?

`capproof check` runs seven of them, listed in the [README](README.md#scenarios). See [TESTING.md](TESTING.md) for what each test proves.

## Can I test a real gateway?

Yes, with [`capproof check`](README.md#test-your-own-gateway). For three gateways nothing has to be set up by hand: the `adapters` directory has setups for LiteLLM, Bifrost and capd, each on an internal Docker network with fake keys. Follow the adapter guide for the gateway you want to test, and check the published results before comparing numbers.

## Can I test a real provider?

That is what the provider lab is for. Read [docs/provider-lab.md](docs/provider-lab.md) first, and be careful with real keys and real spend.

## What can these results not tell me?

The provider in the main suite is a mock, and a cap can only be as sound as its inputs, such as prices and bounds on input size. capproof tests enforcement, not latency or routing. See [THREAT_MODEL.md](THREAT_MODEL.md) for the full picture.

## How do I contribute?

Start with [CONTRIBUTING.md](CONTRIBUTING.md) and look for a good first issue. Keep each pull request focused and explain how you tested it.
