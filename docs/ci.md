---
layout: page
nav_order: 10
---

# Continuous integration

Pull requests to `master` are checked by GitHub Actions and Konflux. All checks below are required for merging, except the Codecov ones.

| Check | Runs on | What it does |
|-------|---------|--------------|
| `gotests / Go tests` | GitHub Actions | Unit tests and code coverage |
| `lint / Linters` | GitHub Actions | All pre-commit hooks |
| `BDD tests / BDD tests` | GitHub Actions | BDD tests from insights-behavioral-spec |
| `Red Hat Konflux / notification-service-on-pull-request` | Konflux | Builds the container image |
| `Red Hat Konflux / notification-service-bonfire-tekton / notification-service` | Konflux | Deploys the image to an ephemeral environment and runs the IQE tests |
| `Red Hat Konflux / notification-service-enterprise-contract / notification-service` | Konflux | Enterprise Contract check, shown as skipped on pull requests |
| `codecov/patch`, `codecov/project` | Codecov | Coverage of the change and of the whole project |

## GitHub Actions

The workflows are in `.github/workflows/`. All of them except `gh-pages.yml` are synced from [processing-tools](https://github.com/RedHatInsights/processing-tools) and only call its reusable workflows, so changes should be made there.

### Go tests (`gotests.yaml`)

Runs on pull requests and pushes to `master`, in the `registry.access.redhat.com/ubi9/go-toolset` container. It runs `make test`, which builds the service and runs the unit tests (`unit-tests.sh`). Then it checks the coverage against a 67% threshold with `go-checkers/check_coverage.sh` from processing-tools. That step is allowed to fail, so low coverage doesn't block the pull request.

The coverage report is uploaded to [Codecov](https://codecov.io/gh/RedHatInsights/ccx-notification-service). The `codecov/project` check fails when the project coverage drops by more than 0.5% (`codecov.yml`).

### Linters (`linters.yaml`)

Runs on pull requests and pushes to `master`. It runs all the [pre-commit hooks](#pre-commit-hooks) on all files.

### BDD tests (`bdd.yaml`)

Runs on pull requests and pushes to `master`. It builds the service from the pull request and runs the BDD tests from [insights-behavioral-spec](https://github.com/RedHatInsights/insights-behavioral-spec) (`make notification-service`) in the insights-behavioral-spec container image. Kafka and PostgreSQL run as services of the job. The content service, template renderer, ServiceLog, token refreshment and Pushgateway are mocked.

### GitHub Pages (`gh-pages.yml`)

Runs on pushes to `master`. It generates the source code documentation with `make godoc` and publishes the `docs/` directory to [GitHub Pages](https://redhatinsights.github.io/ccx-notification-service/) with Jekyll.

### Bots auto-merge (`bots-auto-merge.yaml`)

Turns on auto-merge for pull requests from `obsint-processing-app[bot]`, which syncs the files from processing-tools. It's skipped for everything else. Dependency updates come from MintMaker (Renovate), which turns on auto-merge by itself (`renovate.json`).

## Konflux

The container image is built by [Konflux](https://konflux-ci.dev/) in the `obsint-processing-tenant` tenant, where the application and the component are both called `notification-service`. The pipeline runs in `.tekton/` use the shared [docker-build pipeline](https://github.com/RedHatInsights/konflux-pipelines/blob/main/pipelines/docker-build.yaml) from konflux-pipelines. It builds the image from `Dockerfile` and runs the security scans (roxctl, Snyk, ClamAV, shell and unicode checks and a few more).

- `notification-service-pull-request.yaml` runs on pull requests to `master`. The image is pushed to `quay.io/redhat-user-workloads/obsint-processing-tenant/notification-service/notification-service:on-pr-<commit>` and expires after 5 days.
- `notification-service-push.yaml` runs on pushes to `master`. The image is pushed to the same repository, tagged with the commit SHA.

The application, component, integration tests and release plan are defined in [konflux-release-data](https://gitlab.cee.redhat.com/releng/konflux-release-data), in `tenants-config/cluster/stone-prd-rh01/tenants/obsint-processing-tenant/`.

### Integration tests

`notification-service-bonfire-tekton` runs on pull requests. It uses [bonfire-tekton](https://github.com/RedHatInsights/bonfire-tekton) to deploy the notification service with the new image to an ephemeral environment, together with the services it talks to (notifications-backend, content service, template renderer, smart proxy and mocks). Then it runs the IQE tests from the `ccx` plugin marked `notifications or servicelog`.

`notification-service-enterprise-contract` checks the image against the `consoledot-backend-standard` Enterprise Contract policy. On pull requests it shows up as skipped.

### Release

When `master` is built, the image is released automatically (release plan `notification-service`) to `quay.io/redhat-services-prod/obsint-processing-tenant/notification-service/notification-service`, tagged with the commit SHA and `latest`. app-interface deploys this image. Stage follows `master`, prod uses a pinned commit.

## Pre-commit hooks

The hooks are configured in `.pre-commit-config.yaml` and run in the `lint / Linters` check. `make style` (and so `make before_commit`) runs some of them locally. To run all of them:

```
pre-commit run --all-files
```

| Hook | Source | What it checks |
|------|--------|----------------|
| `end-of-file-fixer`, `trailing-whitespace`, `mixed-line-ending` | pre-commit-hooks | Whitespace and line endings |
| `check-json`, `check-toml`, `check-yaml` | pre-commit-hooks | JSON, TOML and YAML syntax |
| `check-ast`, `debug-statements` | pre-commit-hooks | Python syntax and leftover debugger imports |
| `check-merge-conflict`, `check-added-large-files` | pre-commit-hooks | Merge conflict markers and large files |
| `shellcheck` | shellcheck-py | Shell scripts (`make shellcheck`) |
| `golangci-lint-config-verify`, `golangci-lint-full` | golangci-lint | Go code, linters configured in `.golangci.yml` (`make lint`) |
| `abcgo` | processing-tools | ABC complexity of Go functions, threshold 90 (`make abcgo`) |
| `go-version-consistency` | processing-tools | Same Go version in `Dockerfile` and `gotests.yaml`. Does nothing here, because `gotests.yaml` uses the reusable workflow |
| `ruff-check`, `ruff-format` | ruff-pre-commit | Python scripts |
| `renovate-config-validator` | renovatebot | `renovate.json` |
