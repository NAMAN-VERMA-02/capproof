# Support

Thanks for using capproof. This guide explains where to look for help and what details make a report easier to act on.

## Before opening an issue

- Read the README and the documentation in the `docs` directory.
- Check `ARCHITECTURE.md` and `THREAT_MODEL.md` for design and trust boundary questions.
- Check `CONTRIBUTING.md` and `TESTING.md` if your question is about building or contributing.
- Search existing issues to see whether the problem has already been reported.

## Opening an issue

If you still need help, open an issue and include:

- Your operating system and Go version, from `go version`, if you built from source.
- The capproof version or commit you are using.
- The command you ran and the relevant configuration, with API keys and private data removed.
- What you expected to happen and what happened instead.
- Clear steps that reproduce the problem, ideally with sample data that does not reveal real spend or credentials.
- Relevant error messages or logs, with private information removed.

Please do not include API keys, tokens, billing details, or other private data in a public issue.

## Security reports

Do not report security vulnerabilities in a public issue. Follow the process in `SECURITY.md` instead. The same goes for results about someone else's gateway: its maintainers get a chance to respond first.
