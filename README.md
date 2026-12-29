# Lutine

Lutine turns Terraform and OpenTofu plans into one pull request review.
The CLI groups repeated changes, flags risks and masks sensitive values locally.

**[Open a sample review](https://lutine.dev/sample-review.html)** · [Quick start](#quick-start) · [GitHub Actions](#use-it-in-github-actions) · [GitLab CI](#use-it-in-gitlab-ci) · [Atlantis](examples/atlantis/README.md)

## Example

A pull request releases a new API gateway version in two production regions.
In one of them, it also adds an S3 permission and changes a webhook token.

Terraform prints a separate plan for each region. Lutine writes one review,
with the risks first. This is a shortened copy:

> ### 🔴 Plan Review — `CRITICAL` risk
>
> - 🔴 **`multi-region-prod-change`**: Modifies `nomad_job` across 2 production regions simultaneously (`eu-west-1`, `us-east-1`)
> - 🟠 **`security-boundary-change`**: 1 IAM/policy/network boundary resource(s) modified
>
> **`nomad_job`** in `prod-eu-west-1` and `prod-us-east-1`
> ```diff
> -        image = "ghcr.io/acme/api-gateway:v2.4.0"
> +        image = "ghcr.io/acme/api-gateway:v2.5.0"
> ```
>
> **`aws_iam_policy`** in `prod-eu-west-1`
> ```diff
> -        "s3:GetObject"
> +        "s3:GetObject",
> +        "s3:ListBucket"
> ```
>
> **`vault_generic_secret`** in `prod-eu-west-1`
> - `data_json`: `[SENSITIVE]` → `[SENSITIVE:changed]`

- The risk is critical because the gateway could restart in both regions at once.
- The image change is the same in both regions, so it appears once.
- You can see that the token changed, but not its value.

## Quick start

Install with Homebrew on macOS or Linux, or [download a binary](https://github.com/lutine-dev/lutine/releases).

```bash
brew install lutine-dev/tap/lutine
```

From a checkout or unpacked release, run the sample and open `preview.html`
in a browser. It works offline.

```bash
lutine render --format html --out preview.html testdata/*.json
```

### Try it on your own plan

Save a plan with `terraform plan -out=plan.tfplan`. For OpenTofu, use `tofu`
in both commands.

```bash
terraform show -json plan.tfplan | lutine render --format html --out preview.html
```

Omit `--format html --out preview.html` to print Markdown.

**Keep the saved plan and raw JSON private.** Inspect the review before
sharing it. Lutine [can miss unmarked secrets](docs/security-model.md#limits-of-unmarked-secret-detection).

<details>
<summary>Run with Docker</summary>

```bash
terraform show -json plan.tfplan \
  | docker run --rm -i --network=none ghcr.io/lutine-dev/lutine:0.1.13 \
    render --format html > preview.html
```

</details>

<details>
<summary>Instructions for coding agents (AGENTS.md or CLAUDE.md)</summary>

```text
Create the plan with its output hidden, then review it before applying.
  terraform plan -out=plan.tfplan > /dev/null &&
    terraform show -json plan.tfplan | lutine render --fail-on high

Read only the review. Keep the plan and raw JSON private.
On exit 2, stop and ask about the high or critical findings.
On any other error, stop and fix it. On success, check the intended changes.
Only apply the reviewed plan with approval. Review again after edits.
```

Enforce the same threshold in CI.

</details>

## Use it in GitHub Actions

Add these steps after `terraform plan -out=plan.tfplan`. The PR job needs
`pull-requests: write` and either `jq` or `python3`.

```yaml
- run: terraform show -json plan.tfplan > "$RUNNER_TEMP/plan.json"
- uses: lutine-dev/lutine@fea93eb1839eef736d9523c9ff7215ba6c2f95cd # v0.1.13
  with:
    plans: ${{ runner.temp }}/plan.json
    fail-on: critical
```

Lutine updates the same comment on each push and fails this job on critical risk.
[Protect the rules](docs/security-model.md#protect-your-ci-rules) for required checks.
For [matrix jobs](examples/github-actions/terraform-plan-review.yml), upload
only scrubbed plans and review them together.

### GitHub Action inputs

- `plans` takes one path or glob per line. Use `name=path` for duplicate filenames.
- `github-comment: "false"` skips the comment. The default Markdown review still appears in the log and job summary.

See [all inputs and outputs](action.yml) and the [example risk rules](examples/.lutine.yaml).

### Pinning and verifying

Pin the action to a commit as above to build from source. A release tag or `version`
input selects a binary. The action reuses an exact version match or verifies
the download against `checksums.txt`.

Verify release provenance with `gh attestation verify <archive> --repo lutine-dev/lutine`.
For Docker, use `oci://ghcr.io/lutine-dev/lutine:0.1.13` in place of `<archive>`.

## Use it in GitLab CI

From v0.1.13, `--gitlab-comment` posts the review on the merge request and
updates it on each push. Add this to the script of a merge request pipeline,
after `terraform plan -out=plan.tfplan`.

```bash
terraform show -json plan.tfplan | lutine render \
  --gitlab-comment \
  --project prod-eu-west-1 \
  --repo "$CI_MERGE_REQUEST_PROJECT_PATH" \
  --pr "$CI_MERGE_REQUEST_IID" \
  --fail-on critical
```

The [example pipeline](examples/gitlab-ci/terraform-plan-review.gitlab-ci.yml)
plans several regions in parallel and reviews them together.

### GitLab token

Create one of these tokens and save it as the CI/CD variable `GITLAB_TOKEN`.
`CI_JOB_TOKEN` can't write comments.

| Token | What to select |
| --- | --- |
| Fine-grained personal access token | Access to this project only. On the **Group and project** tab, **Work Item**: Create, Read and Update. On the **User** tab, **User**: Read |
| Legacy personal access token | The `api` scope |
| Project access token | The `api` scope and the Reporter role. On gitlab.com, this needs Premium |

GitLab counts merge request comments as work items. Lutine reads the user to
tell its own comment from one that somebody else copied. Without **Update** or
**User**: Read, the first comment works and the next push fails.

Mask the variable, and don't protect it: merge request pipelines don't get
protected variables unless both branches are protected. Everyone who can push
a branch can read the token, so create it from an account that only has the
Reporter role on this project. Pipelines of forks don't get it, and the job
fails there.

## Project

The CLI is in early beta under [Apache 2.0](LICENSE). The optional
[self-hosted server](https://lutine.dev/server/) has a separate commercial license.

[Send feedback](https://github.com/lutine-dev/lutine/issues) with a made-up plan that reproduces the problem.

[Architecture](docs/architecture.md) · [Security model](docs/security-model.md) · [Report a vulnerability](SECURITY.md) · [Contributing](CONTRIBUTING.md)
