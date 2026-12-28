# Security model

**Keep saved plans and raw JSON on the runner.** Both can contain plaintext
secrets. Pipe `terraform show -json` or `tofu show -json` into Lutine and
inspect the result before posting a comment, uploading a file or enabling `push`.

## What Lutine masks

The [parser](../pkg/plan) drops `variables`, `configuration`, `prior_state`
and `planned_values`. The [scrubber](../pkg/scrub) then processes the changes.

| In the plan | In the review |
| --- | --- |
| Marked in `before_sensitive` **or** `after_sensitive` | Both sides are masked. Unchanged values show as `[SENSITIVE]`. |
| Sensitive value changed or unknown until apply | `[SENSITIVE:changed]` |
| Malformed sensitivity mask or short list mask | Lutine hides the affected node. |
| Scanner match | `[REDACTED:rule-id]`, with `:changed` for a detected rotation |
| Other scalar values with `--paranoid` | Type or length, such as `[number]` or `[string:12]` |

Lutine compares marked values in memory before masking them. It checks for
matching sensitive values at other list positions and under renamed keys.
It compares list changes by index, so removing one item can mark later
items as changed.

`--paranoid` still shows structure, keys, resource addresses, actions and
risk findings. Check those for private information too.

## Limits of unmarked secret detection

Mark sensitive variables and outputs with `sensitive = true`. The scanner
uses clues such as field names, token formats, command arguments, randomness
and repeated values. It checks embedded files, addresses and keys, and can
look inside base64, gzip and URL-encoded data.

### What the scanner can miss

- A short or ordinary phrase in a note, such as `"correct horse"`.
- A password under a misleading name like `build_id`, or a token that looks like a file hash.
- Credentials split across fields, encoded in an unfamiliar format or used in an unknown command.

The scanner can also hide harmless text, such as prose after `Password:`.
See the [redaction guide](https://lutine.dev/redaction/) for examples.

Of the [600 test cases](../pkg/scrub/testdata/cases.jsonl), 125 were written
separately and held back during development. The scanner got 110 of those
right on its first run.

## Keep plans out of CI logs and artifacts

- Limit access to plan logs. Lutine cannot mask text your runner already
  printed. [Atlantis can include it in failed comments](../examples/atlantis/README.md#what-still-shows-raw-plan-text).
- In [matrix jobs](../examples/github-actions/terraform-plan-review.yml),
  scrub each plan on its worker. Use `--paranoid` there if needed. Upload
  only the scrubbed files and delete saved plans when finished.
- Accept `scrubbed-plan.v1` files and prebuilt bundles only from trusted jobs.
  Lutine treats them as already scrubbed. Bundle validation checks the schema,
  hash, counts and risk level. It cannot establish who made the file.

## Protect your CI rules

A pull request can change the `.lutine.yaml` that Lutine loads from the
working directory. It could lower a risk rating or rename a production
environment to avoid detection.

1. Use `--config` (Action input `config`) with a trusted copy from the base
   branch or a separate policy repository. Unknown keys cause an error.
2. Require code owner review for `.lutine.yaml` and `.github/workflows/**`.
3. Set `--fail-on high` or `fail-on: high` in the protected workflow.
   `none` and `off` disable the threshold.

Your runner controls access to credentials. Give plan and apply jobs
separate roles if they need different permissions.

## Plan identity

| Field | What it identifies |
| --- | --- |
| `plan_hash` | The scrubbed review. Two plans that differ only in hidden values can share this hash. |
| `plan_digest` | The exact bytes of one project's `show -json` output. A new tool version can change those bytes even for the same saved plan. |

### Require an exact match before apply

`plan_digest` is off by default.

1. Supply the same secret key (at least 16 bytes) to the plan, policy and
   verification steps via `LUTINE_PLAN_DIGEST_KEY` or `--plan-digest-key-file`.
   Keep it on trusted runners. Never put the key in command arguments.
2. Pin the CLI versions. Use `lutine verify --require-digest` or set
   `require_digest: true` on the server.

The CLI produces a keyed HMAC-SHA256 digest. The job that combines scrubbed
plans preserves it without needing the key. Lutine also accepts legacy
`sha256:` digests, which lack that protection.

The digest covers JSON only. Verification and apply events record what the
runner reported. They cannot confirm live infrastructure state.

[Report a security issue privately](../SECURITY.md).
