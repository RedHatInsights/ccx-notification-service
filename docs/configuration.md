---
layout: page
nav_order: 3
---
# Configuration
{: .no_toc }

## Table of contents
{: .no_toc .text-delta }

1. TOC
{:toc}

Configuration is done by toml config, default one is `config.toml` in working
directory, but it can be overwritten by `CCX_NOTIFICATION_SERVICE_CONFIG_FILE`
environment variable.

Also each key in configuration file can be overwritten by corresponding
environment variable. For example if you have the following configuration:

```toml
[storage]
db_driver = "postgres"
pg_username = "user"
pg_password = "password"
pg_host = "localhost"
pg_port = 5432
pg_db_name = "notification"
pg_params = ""
```

and environment variables

```shell
CCX_NOTIFICATION_SERVICE__STORAGE__DB_DRIVER="postgres"
CCX_NOTIFICATION_SERVICE__STORAGE__PG_PASSWORD="your secret password"
```

the actual driver will be postgres with password "your secret password"

It's very useful for deploying docker containers and keeping some of your configuration
outside of main configuration file(like passwords).

### Clowder configuration

In Clowder environment, some configuration options are injected automatically.
Currently Kafka broker configuration is injected this side. To test this
behavior, it is possible to specify path to Clowder-related configuration file
via `ACG_CONFIG` environment variable:

```
export ACG_CONFIG="clowder_config.json"
```

## Aggregator storage configuration

Connection to the aggregator database, used to read the rules disabled by
customers (`cluster_rule_toggle` and `rule_disable` tables), is in section
`[aggregator_storage]` in configuration file. It has the same keys as
`[storage]`:

```toml
[aggregator_storage]
db_driver = "postgres"
pg_username = "postgres"
pg_password = "postgres"
pg_host = "localhost"
pg_port = 5432
pg_db_name = "aggregator"
pg_params = "sslmode=disable"
log_sql_queries = true
```

The environment variables use the `CCX_NOTIFICATION_SERVICE__AGGREGATOR_STORAGE__`
prefix.

The aggregator database is not used with `--ignore-disabled-rules`. Otherwise
it is required: if the disabled rules can't be read, the service exits before
processing any cluster.

In Clowder environments the credentials are read from a Secret, see
[Clowder configuration](clowder.md).

## Kafka Broker configuration

Kafka Broker configuration that is used to communicate with Notification backend is in section `[kafka_broker]` in configuration file

```
enabled = true
addresses = "kafka:29092" #provide in deployment env or as secret
security_protocol = "PLAINTEXT"
cert_path = "not-set"
sasl_mechanism = "PLAIN"
sasl_username = "not-used"
sasl_password = "not-used"
topic = "platform.notifications.ingress" #provide in deployment env or as secret
timeout = "60s"
likelihood_threshold = 0
impact_threshold = 0
severity_threshold = 0
total_risk_threshold = 2
cooldown = "1 week"
event_filter = "totalRisk >= totalRiskThreshold"
tag_filter_enabled = false
tags = []
```

- `enabled` determines whether the notifications service sends messages to Notification backend via Kafka
- `addresses` contains a comma separated list of addresses of Kafka brokers; e.g kafka:9093,localhost:9092,kafka_2:9092
- `topic` contains Kafka topic to be used
- `security_protocol` is used by client to connect to Kafka broker by using selected protocol
- `cert_path`, `sasl_mechanism`, `sasl_username` and `sasl_password` are used to connect to Kafka (these options are not needed for local deployment, for example)
- `timeout` is a time used as a timeout when publishing messages to Kafka broker
- `likelihood_threshold`,`impact_threshold`, `severity_threshold` and `total_risk_threshold` are values which can be used in `event_filter` for filtering messages sent to Notification backend
- `event_filter` is a condition string used to determine which messages will be sent to Notification backend
- `cooldown` specifies the minimum time between repeated notifications for the same issue on the same cluster. The value is used directly as a PostgreSQL interval (e.g. `"24 hours"`, `"1 week"`).
- `tag_filter_enabled` is set to `true` if filtering by rule tag should be performed
- `tags` contains a list of tags used by filter (if enabled). A rule has to have all of them. Empty list is supported.

The values used in stage and prod for both targets are listed in [Event targets](event_targets.md#which-issues-are-sent).

**Note:** Only one of `kafka_broker` or `service_log` can be enabled at a time. The service will refuse to start if both are enabled.

## Service Log configuration

Service Log configuration is in section `[service_log]` in configuration file

```
[service_log]
enabled = false
client_id = "CLIENT_ID"
client_secret = "CLIENT_SECRET"
created_by = "CLIENT_NAME"
username = "CLIENT_NAME"
token_url = ""
url = "https://api.openshift.com/api/service_logs/v1/cluster_logs/"
timeout = "15s"
likelihood_threshold = 0
impact_threshold = 0
severity_threshold = 0
total_risk_threshold = 0
cooldown = "1 week"
event_filter = "totalRisk >= totalRiskThreshold"
rule_details_uri = "https://console.redhat.com/openshift/insights/advisor/recommendations/{module}|{error_key}"
tag_filter_enabled = true
tags = ["osd_customer"]
```

- `enabled` determines whether the notifications service sends messages to Service Log
- `client_id` is a client ID used for access token retrieval
- `client_secret` is a client secret used for access token retrieval
- `created_by` name of service that creates the event
- `username` contains name of service as it should be displayed on Service Log UI
- `token_url` is a token refreshment API endpoint (optional, otherwise set to default one)
- `timeout` is a time used as a timeout when sending requests to Service Log API
- `likelihood_threshold`,`impact_threshold`, `severity_threshold` and `total_risk_threshold` are values which can be used in `event_filter` for filtering messages sent to Service Log
- `event_filter` is a condition string used to determine which messages will be sent to Service Log
- `rule_details_uri` URI to a page with detailed information about rule. Please note that it is not a true URI, but a template to be interpolated with real module name and error key
- `cooldown` specifies the minimum time between repeated notifications for the same issue on the same cluster. Same format as the Kafka broker cooldown.
- `tag_filter_enabled` is set to `true` if filtering by rule tag should be performed
- `tags` contains a list of tags used by filter (if enabled). A rule has to have all of them. Empty list is supported.

Please note that for correct functionality of Service Log integration, `dependencies` configuration should be also present.

## Dependencies configuration

Dependencies configuration is in section `[dependencies]` in configuration file

```
[dependencies]
content_server = "localhost:8082" #provide in deployment env or as secret
content_endpoint = "/api/v1/content" #provide in deployment env or as secret
template_renderer_server = "http://localhost:8083" #provide in deployment env or as secret
template_renderer_endpoint = "/v1/rendered_reports" #provide in deployment env or as secret
```

- `content_server` is an address of the [Content service API](https://github.com/RedHatInsights/insights-content-service)
- `content_endpoint` is a REST API path to for retrieval of rule content
- `template_renderer_server` is the URL of the Content template renderer, including the scheme (`http://...`)
- `template_renderer_endpoint` is a REST API path for rendering content templates based on report details

## Processing configuration

Processing configuration is in section `[processing]` in configuration file

```
[processing]
filter_allowed_clusters = true
allowed_clusters = ["34c3ecc5-624a-49a5-bab8-4fdc5e51a266", "a7467445-8d6a-43cc-b82c-7007664bdf69", "ee7d2bf4-8933-4a3a-8634-3328fe806e08"]
filter_blocked_clusters = false
blocked_clusters = ["bbbbbbbb-0000-0000-0000-000000000000", "bbbbbbbb-1111-1111-1111-111111111111", "bbbbbbbb-2222-2222-2222-222222222222"]
```

- `filter_allowed_clusters` enables or disables cluster filtering according to allow list
- `allowed_clusters` contains list of allowed clusters (depends on previous configuration option)
- `filter_blocked_clusters` enables or disables cluster filtering according to block list
- `blocked_clusters` contains list of disabled clusters (depends on previous configuration option)

Please note that it is possible to use either allow list or block list, or both, if really needed.


## Logging configuration

Logging configuration is specified in section named `[logging]` in configuration file

```
[logging]
debug = true
log_level = "info"
```

- `debug` if set enables debug/developer mode logging which uses colors instead of JSON format
- `log_level` specifies filter for log messages with lower levels

### Log levels

1. `debug` (default one)
1. `info`
1. `warn` or `warning`
1. `error`
1. `fatal`
