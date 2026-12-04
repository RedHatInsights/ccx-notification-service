---
layout: page
nav_order: 5
---
# Event targets

Currently two event targets can be configured:

1. Notification backend via Kafka topic
1. ServiceLog via REST API

## Which issues are sent

Each target has its own event filter, thresholds and tag filter (see [Configuration](configuration.md)). The total risk of an issue is `(likelihood + impact) / 2`, rounded down, the same way Advisor computes it: 1 is low, 2 moderate, 3 important and 4 critical.

The values used in stage and prod are set in `deploy/clowdapp.yaml`. The notification backend job has no tag filter because `tag_filter_enabled` is `false` in `config.toml`, which is part of the image:

| Target | Total risk | Tags |
|--------|------------|------|
| Notification backend | `totalRisk >= 2`, so moderate, important and critical | not checked, managed rules are included |
| ServiceLog | any (threshold `0`) | only rules tagged `osd_customer` (managed rules) |

Neither target checks whether the cluster itself is managed. On top of that, the rules disabled by the customer are skipped, unless the service runs with `--ignore-disabled-rules`.



## Notification backend

Events are sent into the Kafka topic provided by Notification service.
Alternatively it is possible to use REST API (or rather REST API Gateway) for
applications that reside outside cloud.redhat.com and/or can’t access Kafka
topic directly.

![notification_backend.png](images/notification_backend.png)

Events are processed by the notification service and after filtering they are
sent to the so-called transformation service for further processing.

There the templating is done (the event itself contains basically a set of
key+values pairs) and messages are sent to customers/users via the channels
their organization set up, see
[How customers get the notifications](#how-customers-get-the-notifications).

The event itself is represented as JSON with a set of key-value pairs. These
values are then used by template engine (Transformation service) to produce
user-readable description, for example a new email.

The event types are the most atomic piece of information handled by the
notification service, and it is recommended to keep their number for a given
application to the lowest (for ease of use of the application mostly).

The JSON schema for the expected event is currently defined in the
[RedHatInsights/insights-schemas-java repository](https://github.com/RedHatInsights/insights-schemas-java/blob/master/insights-notification-schemas-java/src/main/resources/schemas/Action.json).
Depending on the version specified in the notification event, the template engine
could in theory provide different functionalities. The current default version
is "2.0.0", which does not bring new changes in the message's fields, but instead
marks the change of data serialization format from `Avro` (vx.x.x) to `json-schema-validator`.

### How customers get the notifications

notifications-backend doesn't send every event to every user. Each customer organization decides in console.redhat.com where the OpenShift Advisor events go, so the same Kafka message can end up in several places, or nowhere:

- **Email**: sent to the users who turned it on in their own notification preferences (Settings → Notifications → Notification Preferences). The organization can also limit the emails to its administrators or to a user group. The template is in notifications-backend, see [Notification templates](notification_templates.md).
- **Notification drawer**: the bell icon in the console header. It lists the recent notifications of the logged-in user. Users get them by default and can turn them off in the same preferences.
- **Integrations**: third-party services the organization connects in Settings → Integrations, for example Slack, Microsoft Teams, Google Chat, PagerDuty, ServiceNow, Splunk, Event-Driven Ansible or a generic webhook. Slack, Microsoft Teams and Google Chat get a short message from a generic template, not from the OpenShift Advisor templates. The other integrations get the event data itself.

A Notifications administrator of the organization chooses which of these channels each event type goes to, in Settings → Notifications → Configure events. Settings → Notifications → Event log shows the events the organization received and what was done with them.

None of this is configured in this service, it sends the same Kafka message in every case. If a customer doesn't get a notification they expect, check these settings and the event log first.


## ServiceLog

OCM Service Log or OSL is a micro-service that ingests logs related to specific
clusters from various internal services and stores them for internal and
external consumption.

![service_log.png](images/service_log.png)

Log entries are created against a particular UUID. Created events are sent to
the `/api/service_logs/v1/cluster_logs` endpoint using a POST query. Said query
includes JSON object with a summary/title, a description, a timestamp of when
the event occurred, and a severity. This is an example how log entry could look
like:

```json
{
    "severity": "Low",
    "service_name": "Insights",
    "username": "Insights",
    "cluster_uuid": "d484b150-3106-4d6a-96b4-e03c327a2f66",
    "summary": "Subscription created",
    "description": "Following issues have been found…",
    "internal_only": false,
    "timestamp": "2022-07-12T07:08:09Z",
    "event_stream_id":"1gKkRgiC5dCUJ7PxTPbn8J4FjGa"
}
```

The severity field is set from the total risk of the issue, using the same labels: `Low`, `Moderate`, `Important` and `Critical`. Before the OCM Service Log migration in 2026, the API used `Info`, `Warning`, `Major` and `Critical` instead.

### Formats and styles in description field

The description field of logs supports markdown formatting and it is encouraged
to use it.

### Log record structure for creating new log record

#### Schema

```json
{
    href            string
    id              string
    kind            string
    cluster_id      string
    cluster_uuid    string
    Created_at      string($date-time)
    created_by      string
    description     string
    email           string
    event_stream_id string
    first_name      string
    internal_only   boolean
                    default: false
    last_name       string
    service_name    string
    severity        stringEnum:
                    [ Low, Moderate, Important, Critical ]
    subscription_id string
    summary         string
    Timestamp       string($date-time)
    username        string
}
```

#### Example - JSON with all optional fields

```json
{
  "href": "string",
  "id": "string",
  "kind": "string",
  "cluster_id": "string",
  "cluster_uuid": "string",
  "created_at": "2022-07-11T16:44:27.146Z",
  "created_by": "string",
  "description": "string",
  "email": "string",
  "event_stream_id": "string",
  "first_name": "string",
  "internal_only": false,
  "last_name": "string",
  "service_name": "string",
  "severity": "Low",
  "subscription_id": "string",
  "summary": "string",
  "timestamp": "2022-07-11T16:44:27.146Z",
  "username": "string"
}
```

### Service Log in context of the CCX Notification Service

CCX Notification Service sends JSON entry to Service Log containing
the following subset of fields (each entry is associated with a single report):

- `summary` is set to `description` of the rendered report received from
  [template renderer](https://github.com/RedHatInsights/insights-content-template-renderer)
  response
- `description` is set to `reason` of the rendered report received from
  [template renderer](https://github.com/RedHatInsights/insights-content-template-renderer)
  response. It also includes a link to the corresponding `recommendation` page of the Advisor,
  where more detailed information about the rule can be found.
- `service_name` is set to `"CCX Notification Service"` for all entries created by this service
- `cluster_uuid` is set to UUID of the cluster related to the report associated with created entry
- `created_by` is set to the value of `created_by` from the service_log configuration
- `username` is set to the value of `username` from the service_log configuration
- `severity` is set from the rule's total risk (`Low`, `Moderate`, `Important` or `Critical`)

More information about the [template renderer can be found here](template_renderer.md)).
