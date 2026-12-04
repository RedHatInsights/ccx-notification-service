---
layout: default
title: Database
nav_order: 8
---

# Database

* PostgreSQL database is used as a storage.
* CCX Notification Writer service is "owner" of database so all migrations needs to be done via this service
* The rules disabled by customers are read from the aggregator database (`cluster_rule_toggle` and `rule_disable` tables), owned by insights-results-aggregator. See [Configuration](configuration.md#aggregator-storage-configuration).

## Schema description

Database schema is described [in this document](https://redhatinsights.github.io/ccx-notification-writer/database.html)
