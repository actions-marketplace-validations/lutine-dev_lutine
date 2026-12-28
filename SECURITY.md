# Security policy

**[Report a vulnerability privately on GitHub](https://github.com/lutine-dev/lutine/security/advisories/new).**
Keep details out of public issues and pull requests.

Include a minimal example with fake data, the output of `lutine version`,
your command and relevant settings, and what you expected and observed.
Never send real plans or credentials.

## High-priority reports

- Sensitive values in reviews or scrubbed plans, including `--paranoid` bypasses.
- Invalid or errored plans passing validation, or bypasses of `--fail-on`.
- Injection in Markdown, HTML or GitHub Actions output.
- Exposure or misuse of OIDC or GitHub tokens.

See the [security model](docs/security-model.md) for masking rules and limits.

## Response and support

We aim to acknowledge reports within 48 hours and provide an initial
assessment within five business days. Once we verify a fix, we coordinate
disclosure and credit you unless you prefer anonymity.

During the `v0.x` beta, we fix security issues on `main` and in the latest release.
