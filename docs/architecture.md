# Architecture

## Design Goal

Solve **IaC plan review fatigue and blast-radius blindness** without forcing teams to migrate off their existing Terraform/OpenTofu runner (Atlantis, GitHub Actions, Spacelift, Scalr, Stategraph, HCP Terraform, or local CI).

The core architectural split is a **Zero-Secret-Egress trust boundary**:

1. **Local CLI (`Apache-2.0`, single static Go binary)** runs inside the user's CI/runner environment where raw plan JSON already exists. It scrubs secrets locally, parses embedded config blobs semantically, deduplicates identical diffs across projects/regions, evaluates deterministic risk rules, and emits a compact, scrubbed `bundle.v1.json`.
2. **Review Server & Web UI (commercial, self-hosted BYOC)** never touches raw state, raw plan files, or cloud credentials. It ingests only scrubbed `bundle.v1.json` and `scrubbed-plan.v1` artifacts to aggregate multi-project PR reviews, post GitHub Check Runs, verify apply integrity, and maintain immutable plan-to-apply audit trails.

## Data Pipeline

```text
[Any Runner: Atlantis | GitHub Actions | Spacelift | Stategraph | HCP]
   │  tofu/terraform show -json plan.tfplan
   ▼
[Local CLI — Apache-2.0]
   ├── 1. pkg/plan     Load JSON plan (drops variables, configuration, prior_state, planned_values)
   ├── 2. pkg/scrub    Fail-closed union masking (before_sensitive ∪ after_sensitive)
   │                   + scanner for unmarked secrets
   │                   + optional --paranoid structure-only leaf redaction
   ├── 3. pkg/semantic Canonicalize & diff embedded string blobs (JSON, HCL, YAML, text)
   │                   + HCL enclosing block path headers
   │                   + formatting-only noise detection
   ├── 4. pkg/dedup    Normalize region/project tokens, fingerprint diffs, collapse N targets -> 1 DiffGroup
   ├── 5. pkg/risk     Deterministic risk scoring (stateful destroys, security boundaries,
   │                   in-place workload restarts, simultaneous multi-region production edits)
   ├── 6. pkg/bundle   Assemble versioned bundle.v1.json + deterministic SHA-256 plan_hash
   └── 7. pkg/render   Budget-capped (<55 KB) Markdown PR comment OR offline single-file HTML preview
   │
   ├──▶ Compact PR Comment (works 100% standalone, no server required)
   └──▶ HTTPS POST /api/v1/bundles or /api/v1/plans (Optional Self-Hosted Lutine Review Server)
           ├── Unified multi-project PR diff viewer & server-side aggregation
           ├── GitHub Check Run risk & plan-approval gates
           ├── Plan-to-apply verification & partial-failure recovery ledger
           └── Immutable Plan → Approval → Policy → Apply compliance audit log
```

## Versioned Bundle Contract (`bundle.v1.json`)

Decoupling the CLI and server through a strict, versioned JSON schema (`pkg/bundle`) means:
- The **server performs zero Terraform/HCL parsing** and never requires cloud credentials.
- Any team can inspect the exact JSON payload (`render --format json`) before enabling `push`.
- `plan_hash` is computed deterministically over canonical `diff_groups`, `drift_groups`, `output_changes`, `risk_findings`, `paranoid` mode, and canonical `projects` (excluding transport metrics such as `raw_bytes`, `compact_bytes`, and `plan_digest`), giving a whitespace-independent identifier for the scrubbed review.
- Optional `v1` fields (`projects[].plan_digest`, `context.author`, `paranoid`, `incomplete`, and `deferred_changes`) support Phase 2/3 compliance audit trails, active-author attribution, and incomplete-plan gating without breaking `bundle.v1.json` compatibility. To prevent offline secret guess confirmation against raw plans, `projects[].plan_digest` is omitted by default and emitted as a keyed `hmac-sha256:...` digest only when opted in via `--plan-digest-key-file` or `LUTINE_PLAN_DIGEST_KEY` (kept on the CI runner and preserved through `scrubbed-plan.v1` fan-in); validation also accepts legacy `sha256:...` digests from older artifacts.
- `render --format json` builds a combined `bundle.v1.json` locally from all passed plans and uploads it as-is via `lutine push --bundle` (or `lutine push <plans...>`). By contrast, `lutine push --aggregate --project <name>` uploads a single per-project `scrubbed-plan.v1` artifact (`POST /api/v1/plans`) so the review server can synthesize embedded-blob diffs, cross-project grouping, and commit/version skew across independent Atlantis or matrix jobs.
- Public Go packages under `pkg/` (`bundle`, `plan`, `scrub`, `semantic`, `dedup`, `risk`, `config`, `render`) expose the contract and core pipeline, while CLI-only GitHub/push HTTP transport lives under `internal/github`.

## Runner Integration Patterns

### Atlantis (Zero Fork)
Run the CLI as the last plan step of the workflow. A [Markdown template override](../examples/atlantis/lutine.tmpl) then shows only the block between `<!-- LUTINE_START -->` and `<!-- LUTINE_END -->` in the plan comment, next to Atlantis's own `Plan:` line. Atlantis runs the step once per project, so cross-project grouping and the multi-region rule do not apply here:

```yaml
workflows:
  default:
    plan:
      steps:
        - init
        - plan
        - run: tofu show -json "$PLANFILE" | lutine render --project "$PROJECT_NAME" --runner atlantis --atlantis-markers
```

### GitHub Actions / Matrix Monorepos
Run `lutine scrub` locally inside each matrix job and upload **only** the resulting `scrubbed-plan.v1` artifacts (never raw `tofu show -json` output), then pass all downloaded `*.scrubbed.json` artifacts into a single `render` invocation so cross-region deduplication and multi-region risk findings run across the entire PR at once:

```bash
# On each matrix worker (raw plan never leaves the runner):
tofu show -json plan.tfplan \
  | lutine scrub --project "$PROJECT_NAME" --out "$RUNNER_TEMP/${PROJECT_NAME}.scrubbed.json"

# In the central review job (combines scrubbed-plan.v1 artifacts):
lutine render \
  --repo "$GITHUB_REPOSITORY" \
  --pr "$PR_NUMBER" \
  --commit "$GITHUB_SHA" \
  --runner github-actions \
  scrubbed-plans/*.scrubbed.json
```

### Spacelift / Stategraph / HCP Terraform / Custom CI
Any runner capable of invoking `tofu show -json` or `terraform show -json` in a post-plan hook can pipe directly to `lutine render` or `lutine push`.

## Companion Review Server Architecture

### Current (Self-Hosted BYOC)
- **Backend:** Single Go binary (proprietary commercial license, distributed as a signed container image and static binary for self-hosted BYOC), using single-instance SQLite WAL with online `VACUUM INTO` backups.
- **Auth:** GitHub Actions OIDC token verification + scoped repo ingest tokens for CI/Atlantis; GitHub OAuth for browser users with per-repository access checks.
- **UI:** SPA that reads `bundle.v1.json` and Control Tower APIs. The CLI's HTML preview (`pkg/render/html.go`) reads the same `bundle.v1.json` format, though the two are separate front ends.
- **Deterministic & Runner-Agnostic:** The server evaluates deterministic rules and records plan, approval, policy-receipt, verification, and apply-outcome metadata without taking over execution, locks, or cloud credentials.

### Optional Integrations
- Per-project server aggregation (`lutine push --aggregate`), keyed `plan_digest` enforcement (`require_digest`), fail-closed Conftest/OPA policy receipts (`lutine report-policy`), pre-apply verification (`lutine verify`), and streaming apply reporting (`lutine report-apply`).

### Planned (Roadmap, as of December 2026)
- Hosted SaaS multi-tenant deployment (`app.lutine.dev` currently serves as a sandbox/demo).
- Postgres storage backend for multi-replica HA.
- Enterprise SAML/OIDC SSO, SCIM provisioning, and signed compliance evidence exports.
