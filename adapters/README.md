# Ready-made setups

This folder has setups for LiteLLM, Bifrost and capd. Each runs on an internal Docker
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

These run one scenario at a time with `capproof run`. For your own gateway, [`capproof check`](../README.md#test-your-own-gateway) is simpler.
