# How Lutine builds a review

Your runner keeps the state, locks and cloud credentials. Lutine reads the
JSON from `terraform show -json` or `tofu show -json` on that runner.
It can produce a complete review locally.

## From plan to review

| Package | What it does |
| --- | --- |
| [plan](../pkg/plan) | Reads resource changes, drift, outputs and plan metadata. Drops variables, configuration, prior state and planned values. |
| [scrub](../pkg/scrub) | Masks sensitive values on both sides of a change and scans for [unmarked secrets](security-model.md#limits-of-unmarked-secret-detection). |
| [semantic](../pkg/semantic) | Compares embedded JSON, YAML and HCL. Separates formatting changes from changes to values. |
| [dedup](../pkg/dedup) | Groups matching changes across projects and lists each affected target. |
| [risk](../pkg/risk) | Flags changes such as database replacements, IAM edits and simultaneous production rollouts. |
| [bundle](../pkg/bundle) | Packages the diffs, findings and project summaries with a [review hash](security-model.md#plan-identity). |
| [render](../pkg/render) | Writes a Markdown comment (55,000 bytes by default) or a standalone HTML file. |

## Reuse a review

Save the combined review as `bundle.v1.json`. You can render it again without
the original plans or send it to a server with `lutine push --bundle`.

```bash
lutine render --format json --out bundle.v1.json testdata/*.json
lutine render --bundle bundle.v1.json --format html --out review.html
```

`--bundle` uses the saved repository, pull request, commit, author and risk
findings. It rejects raw plan inputs and uses only `defaults` from the
[config file](../examples/.lutine.yaml). Only load bundles from trusted jobs.

## Review several projects together

`--fail-on` covers only the inputs to one command. Two medium-risk plans
can form a critical rollout when reviewed together.

- In **one job**, pass all plans to `lutine render`. Use
  `--plan eu=eu/plan.json` if filenames repeat.
- In **[matrix jobs](../examples/github-actions/terraform-plan-review.yml)**,
  run `lutine scrub` on each worker. Collect the `scrubbed-plan.v1` files
  and run `lutine render --fail-on high *.scrubbed.json` once.
- **[Atlantis](../examples/atlantis/README.md)** runs each project separately.
  Use `lutine push --aggregate --project <name>` to combine projects on the
  [optional review server](https://lutine.dev/server/).

Check the inferred regions and environments. Customize `regions.overrides` and
`environments` in `.lutine.yaml`, or pass `--region` and `--env` to `scrub`
or `push --aggregate`.

## Server checks

The server's `Lutine plan review` check is informational. High, critical and
incomplete reviews can finish with a neutral result. Require `Lutine plan approval`
to gate merges and run `lutine verify` before applying. `report-policy` records
policy results and `report-apply` records what happened during apply.
