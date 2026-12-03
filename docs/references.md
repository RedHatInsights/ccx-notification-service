---
layout: page
nav_order: 18
---

# References

## Services

| Service | How this service uses it |
|---------|--------------------------|
| [ccx-notification-writer](https://github.com/RedHatInsights/ccx-notification-writer) | Consumes `ccx.ocp.results` and writes the reports into the `new_reports` table. It owns the notification database and its migrations, and the ClowdApp shares its database (`sharedDbAppName`). |
| [content-service](https://github.com/RedHatInsights/content-service) | Serves the rule content (descriptions, impact, likelihood, tags). It's downloaded once at startup to compute the total risk and to filter by tags (`[dependencies]`, `differ/content.go`). |
| [insights-content-template-renderer](https://github.com/RedHatInsights/insights-content-template-renderer) | Renders the report texts for the ServiceLog entries. Only used by the ServiceLog job (`differ/renderer.go`). |
| [insights-results-aggregator](https://github.com/RedHatInsights/insights-results-aggregator) | Its database holds the rules disabled by customers (`cluster_rule_toggle` and `rule_disable`), read at startup unless `--ignore-disabled-rules` is set (`[aggregator_storage]`). |
| [notifications-backend](https://github.com/RedHatInsights/notifications-backend) | Consumes the messages sent to the `platform.notifications.ingress` Kafka topic and delivers them the way the customer's organization set it up, for example by email, in the notification drawer, or through integrations like Slack or webhooks. The email and drawer templates are there too. |
| OCM Service Log | REST API at `api.openshift.com` that receives the ServiceLog entries (`[service_log]`). The access token comes from Red Hat SSO, using the service account in `ccx-notification-service-auth`. |
| Prometheus Pushgateway | Receives the metrics pushed during each run (`[metrics]`, `push-gateway-basic-auth` secret). |
| Glitchtip and CloudWatch | Error reporting through the Sentry SDK (`[sentry]`, `ccx-notification-service-dsn` secret) and logs (`[cloudwatch]`). |

## Go libraries

| Library | How this service uses it |
|---------|--------------------------|
| [app-common-go](https://github.com/RedHatInsights/app-common-go) | Reads the Clowder configuration (Kafka, database) in deployed environments (`conf/`). |
| [IBM/sarama](https://github.com/IBM/sarama) | Kafka producer (`producer/kafka/`). |
| [insights-operator-utils](https://github.com/RedHatInsights/insights-operator-utils) | Shared code from the team: logging, the event filter evaluator, HTTP and TLS helpers. |
| [ocm-sdk-go](https://github.com/openshift-online/ocm-sdk-go) | OCM client with the token handling, used to send the ServiceLog entries (`ocmclient/`, `producer/servicelog/`). |
| [insights-results-types](https://github.com/RedHatInsights/insights-results-types) | Shared types for the rule content and reports. |

## Testing

| Repository | What it contains |
|------------|------------------|
| [insights-behavioral-spec](https://github.com/RedHatInsights/insights-behavioral-spec) | BDD tests for this service, run in CI (see [CI](ci.md)), and the mocks of its dependencies. |
| [iqe-ccx-plugin](https://gitlab.cee.redhat.com/insights-qe/iqe-ccx-plugin) | IQE tests run in the ephemeral environment on pull requests. |
| [insights-results-aggregator-data](https://github.com/RedHatInsights/insights-results-aggregator-data) | Test data used by the unit tests. |
