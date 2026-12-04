# ccx-notification-service
CCX Notification Service

[![forthebadge made-with-go](http://ForTheBadge.com/images/badges/made-with-go.svg)](https://go.dev/)

[![GoDoc](https://godoc.org/github.com/RedHatInsights/ccx-notification-service?status.svg)](https://godoc.org/github.com/RedHatInsights/ccx-notification-service)
[![GitHub Pages](https://img.shields.io/badge/%20-GitHub%20Pages-informational)](https://redhatinsights.github.io/ccx-notification-service/)
[![Go Report Card](https://goreportcard.com/badge/github.com/RedHatInsights/ccx-notification-service)](https://goreportcard.com/report/github.com/RedHatInsights/ccx-notification-service)
[![Go tests](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/gotests.yaml/badge.svg)](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/gotests.yaml)
[![Linters](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/linters.yaml/badge.svg)](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/linters.yaml)
[![BDD tests](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/bdd.yaml/badge.svg)](https://github.com/RedHatInsights/ccx-notification-service/actions/workflows/bdd.yaml)
[![codecov](https://codecov.io/gh/RedHatInsights/ccx-notification-service/branch/master/graph/badge.svg)](https://codecov.io/gh/RedHatInsights/ccx-notification-service)
![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/RedHatInsights/ccx-notification-service)
[![License](https://img.shields.io/badge/license-Apache-blue)](https://github.com/RedHatInsights/ccx-notification-service/blob/master/LICENSE)

<!-- vim-markdown-toc GFM -->

- [ccx-notification-service](#ccx-notification-service)
  - [Description](#description)
    - [Architecture](#architecture)
  - [Building](#building)
    - [Makefile targets](#makefile-targets)
  - [Configuration](#configuration)
  - [Usage](#usage)
    - [All command line options](#all-command-line-options)
  - [Database](#database)
    - [Schema description](#schema-description)
  - [Notification templates](#notification-templates)
  - [Definition of Done for new features and fixes](#definition-of-done-for-new-features-and-fixes)
  - [Testing](#testing)
  - [BDD tests](#bdd-tests)

<!-- vim-markdown-toc -->

## Description

The purpose of this service is to notify users about new issues found in their OpenShift clusters, through console.redhat.com notifications and ServiceLog. It runs as two cronjobs, every 15 minutes in production.

The first cronjob sends events to the configured Kafka topic, and the [notifications-backend](https://github.com/RedHatInsights/notifications-backend) delivers them the way the customer's organization set it up in console.redhat.com: by email, in the notification drawer (the bell icon in the console header), or through an integration like Slack. See [docs/event_targets.md](docs/event_targets.md#how-customers-get-the-notifications) for the details. It sends one message per cluster, listing all the new issues with total risk moderate, important or critical (`totalRisk >= 2`). Rule tags are not checked, so managed (`osd_customer`) rules are included too.

The second cronjob creates ServiceLog entries, which are shown in the "Cluster History" tab of the cluster on console.redhat.com. It only sends the new issues of managed rules (tagged `osd_customer`), with any total risk. It doesn't check whether the cluster itself is managed.

The issues are read from the `new_reports` table of the notification database. Every processed cluster gets a new row in the `reported` table, which is also used to avoid sending the same issue again during the cooldown period. For more info about initialising the database and running migrations, take a look at the [ccx-notification-writer repository](https://github.com/RedHatInsights/ccx-notification-writer).

The service also pushes metrics (errors, sent and skipped notifications, duration of the operations) to a Prometheus Pushgateway, so they can be displayed in Grafana.

### Architecture

Overall architecture and integration of this service is described [in this document](https://redhatinsights.github.io/ccx-notification-service/architecture.html).

## Building

Use `make build` to build the executable file with this service.

### Makefile targets

Output of `make help`:

```
Usage: make <OPTIONS> ... <TARGETS>

Available targets are:

clean                Run go clean
build                Build binary containing service executable
build-cover          Build binary with code coverage detection support
lint                 Run go liting
shellcheck           Run shellcheck
abcgo                Run ABC metrics checker
style                Run all the formatting and styling related commands
run                  Build the project and executes the binary
gen-mocks            Generates the mocks using mockery. Needs go >= 1.18
test                 Run the unit tests
build-test           Build native binary with unit tests and benchmarks
profiler             Run the unit tests with profiler enabled
benchmark            Run benchmarks
cover                Generate HTML pages with code coverage
coverage             Display code coverage on terminal
bdd_tests            Run BDD tests (needs real dependencies)
bdd_tests_mock       Run BDD tests with mocked dependencies
before_commit        Checks done before commit
help                 Show this help screen
function_list        List all functions in generated binary file
```

`make style` runs `shellcheck`, `abcgo` and `lint` (golangci-lint) through [pre-commit](https://pre-commit.com/). `make before_commit` runs `style`, `test` and `license`, then checks the code coverage with `check_coverage.sh`.

## Configuration

Configuration is described [in this document](https://redhatinsights.github.io/ccx-notification-service/configuration.html).

## Usage

With a valid configuration, you can start the service with `./ccx-notification-service --instant-reports`. It also reads the rules disabled by customers from the aggregator database (`[aggregator_storage]`). Add `--ignore-disabled-rules` to skip that.

### All command line options

List of all available command line options:

```
  -instant-reports
        create instant reports
  -cleanup-on-startup
        perform database clean up on startup
  -ignore-disabled-rules
        skip disabled rules check, process all rules as if none are disabled
  -show-authors
        show authors and exit
  -show-configuration
        show configuration and exit
  -show-version
        show version and exit
  -max-age string
        max age for displaying/cleaning old records
  -new-reports-cleanup
        perform new reports clean up
  -old-reports-cleanup
        perform old reports clean up
  -print-new-reports-for-cleanup
        print new reports to be cleaned up
  -print-old-reports-for-cleanup
        print old reports to be cleaned up
  -verbose
        verbose logs
```

## Database

PostgreSQL database is used as a storage. The service also reads the rules disabled by customers from the aggregator database, see [docs/configuration.md](docs/configuration.md#aggregator-storage-configuration).

See the [detailed schema description](https://redhatinsights.github.io/ccx-notification-service/db-description/) for the tables, indexes and keys defined in this database.

### Schema description

The DB schema description can be generated by the `generate_db_schema_doc.sh` script. The output is written into `docs/db-description/` and can be viewed [at this address](https://redhatinsights.github.io/ccx-notification-service/db-description/).

## Notification templates

The templates used to send emails and other notifications to customers are stored in the [notifications-backend](https://github.com/RedHatInsights/notifications-backend/) repository. The ones used for this service are:

- email: [common-template/src/main/resources/templates/email/AdvisorOpenshift](https://github.com/RedHatInsights/notifications-backend/tree/master/common-template/src/main/resources/templates/email/AdvisorOpenshift)
- drawer: [common-template/src/main/resources/templates/drawer/AdvisorOpenshift](https://github.com/RedHatInsights/notifications-backend/tree/master/common-template/src/main/resources/templates/drawer/AdvisorOpenshift)

## Definition of Done for new features and fixes

Please look at [DoD.md](DoD.md) document for definition of done for new features and fixes.

## Testing

Tests and their configuration are described [in this document](https://redhatinsights.github.io/ccx-notification-service/testing.html). The checks that run on pull requests are described in [docs/ci.md](docs/ci.md).

## BDD tests

Behaviour tests for this service are in the [Insights Behavioral Spec](https://github.com/RedHatInsights/insights-behavioral-spec) repository. To run them:

1. clone the [Insights Behavioral Spec](https://github.com/RedHatInsights/insights-behavioral-spec) repository
1. go into the cloned `insights-behavioral-spec` directory
1. run `notification_service_tests.sh`

The test scenarios for this service are in [features/ccx-notification-service](https://github.com/RedHatInsights/insights-behavioral-spec/tree/main/features/ccx-notification-service).
