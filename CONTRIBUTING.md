# Contributing to Lutine

Keep each pull request focused on one change. Add tests for any new behavior
or bug fix. Use small, synthetic fixtures. Never commit real plans, state files
or credentials.

[Report security issues privately](SECURITY.md).

## Build and test

Use Go 1.26 or later. The GitHub Action tests use Bash, `jq` and `python3`.
Tests skip checks that need missing tools.

```bash
gofmt -l .
go vet ./...
go test -race ./...
go build -o ./lutine ./cmd/lutine
./lutine render testdata/*.json
```

Format any files listed by `gofmt -l` before submitting.

## Sign off each commit

Use `git commit -s` to add a `Signed-off-by` line. Under the
[Developer Certificate of Origin](https://developercertificate.org/), you
confirm you can submit the work under [Apache 2.0](LICENSE). There is no CLA.

```bash
git commit -s -m "fix(scrub): handle quoted password keys"
```
