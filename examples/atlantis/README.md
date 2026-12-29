# Review plans in Atlantis

Atlantis runs `plan` and `apply` and keeps its locks and credentials.
Lutine reads each saved plan inside the Atlantis container.
Atlantis posts the comment, so [repos.yaml](repos.yaml) works on GitHub and GitLab.
The combined review needs the Lutine server, which works with github.com only.

- Use [repos.yaml](repos.yaml) for one review per project.
- Use [repos-server.yaml](repos-server.yaml) for [one review across projects](#5-multi-project-pr-aggregation-with-lutine-server).
  Only the combined review can flag simultaneous changes across regions.

## 1. Build the Atlantis image

Put [lutine.tmpl](lutine.tmpl) and a trusted copy of
[.lutine.yaml](../.lutine.yaml) beside this Dockerfile. Pin the images by
digest because they handle raw plans.

```dockerfile
FROM ghcr.io/runatlantis/atlantis:v0.50.0@sha256:83570c831dd301871704b02375a20914a2d14cdb3192ea66170877e4aad05832
COPY --from=ghcr.io/opentofu/opentofu:1.13.13-minimal@sha256:2cacb6e552b6f985af5bd6f8b47f7ac23c4454c04c1d738f87f2477b7d9ee7dd /usr/local/bin/tofu /usr/local/bin/tofu
COPY --from=ghcr.io/lutine-dev/lutine:0.1.12@sha256:e57ada4c484637bd355bd027a220b5026666c10f588112e53e9358d0cd73e6b3 /lutine /usr/local/bin/lutine
COPY lutine.tmpl /etc/atlantis/templates/lutine.tmpl
COPY .lutine.yaml /etc/atlantis/.lutine.yaml
```

For Terraform, install `terraform` in place of `tofu`, update the workflow
commands and omit `--tf-distribution=opentofu` below.

## 2. Configure Atlantis

Mount [repos.yaml](repos.yaml) at `/etc/atlantis/repos.yaml` and start Atlantis.

```bash
atlantis server \
  --tf-distribution=opentofu \
  --repo-config=/etc/atlantis/repos.yaml \
  --markdown-template-overrides-dir=/etc/atlantis/templates
```

Keep `allowed_overrides: []` and the config outside the PR checkout.
This prevents a pull request from switching workflows or relaxing the rules.

## 3. Show only the review in plan comments

Keep Lutine last in the plan steps. The [template](lutine.tmpl) shows the
block between `LUTINE_START` and `LUTINE_END` and keeps the usual Atlantis
commands. Without the final block, Atlantis falls back to its normal output.

**Test with fake data first.** Restart Atlantis and comment `atlantis plan`
on a test PR. If the raw plan appears, check the template directory,
`.tmpl` extension and read permissions. Atlantis loads templates at startup
and can silently ignore an invalid override.

### What still shows raw plan text

| Where | What reviewers can see |
| --- | --- |
| Successful plan comment with the template | Review or server link, plus any Atlantis plan summary |
| Failed plan comment | All step output, including the raw plan if Lutine fails or the risk threshold trips |
| Atlantis job page | Live plan output |
| Apply and policy comments | Normal Atlantis output |

The [example config](../.lutine.yaml) sets `fail_on: critical`. To hide
plan output from failed comments on Atlantis v0.50.0, replace `- plan` with
this step.

```yaml
- run:
    command: tofu plan -input=false -no-color -out "$PLANFILE"
    output: hide
```

The job page still shows the output. This bypasses built-in workspace
selection, extra plan arguments, `env/<workspace>.tfvars` loading, plan
totals and no-change detection. Older versions may still post failures.

## 4. Test locally

From the Lutine repo root, check that the review ends with `LUTINE_END`.

```bash
lutine render --project prod-eu-west-1 --runner atlantis \
  --atlantis-markers testdata/prod-eu-west-1.json
```

## 5. Multi-project PR aggregation with Lutine Server

Use [repos-server.yaml](repos-server.yaml) in step 2 and keep the template.
Each project runs `lutine push --aggregate`. Atlantis links to the combined
review, which flags different commits or CLI versions across projects.

1. Create a repository token with `lutine-server token create --repo owner/name --name atlantis`.
2. Set `LUTINE_SERVER_URL` and `LUTINE_TOKEN` in the container. For an internal
   address, set `LUTINE_PUBLIC_URL` to the public HTTPS address for review links.
3. Set `LUTINE_PLAN_DIGEST_KEY` if you [require an exact plan match](../../docs/security-model.md#plan-identity).

Use trusted runners and authors. Code from a PR can access the container's
secrets. `lutine verify` cannot protect a compromised runner.

### If the server is down

By default, plan and apply both stop. `LUTINE_PUSH_FAIL_OPEN=1` allows a
failed upload with a warning. Apply still stops. Plan again after recovery.

For an emergency apply, follow the operator instructions at the end of
[repos-server.yaml](repos-server.yaml). Have a second reviewer check for
conflicts. Report every emergency apply after recovery so Lutine can flag
competing changes.
