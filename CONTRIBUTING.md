# Contributing to capproof

Pick an issue labelled [`good first issue`](https://github.com/NAMAN-VERMA-02/capproof/labels/good%20first%20issue),
leave a comment that you are taking it, and start. You don't have to wait for a reply.
Something broke when you tried the tool? An issue saying what you ran and what you saw is just as useful as code.

## Setup

You need Go 1.26 or newer. No API key, no Docker and no real provider for anything below.

```bash
git clone https://github.com/NAMAN-VERMA-02/capproof
cd capproof
go test ./...
go run ./cmd/capproof demo     # naive must be BREACHED, strict must be HELD
gofmt -l . && go vet ./...     # both should print nothing
```

Only the gateway setups in `adapters/` need Docker. [ARCHITECTURE.md](ARCHITECTURE.md) explains the parts and
[TESTING.md](TESTING.md) says what each test proves.

## Rules

- **Never let a broken setup read as a cap that held.** If a run can't show either, the verdict is `INCONCLUSIVE`.
- **Don't post results about someone else's gateway in public** before its maintainers have had a chance to respond.
  Tell me through a [private report](SECURITY.md) instead.
- One topic per pull request, with a test that fails without your change.
- Ask in the issue before adding a dependency.
- AI tools are fine. Say so in the pull request, and be ready to explain every line.

GitHub holds the checks on your first pull request until I approve them, so run the tests locally first.
