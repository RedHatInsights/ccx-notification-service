---
layout: default
title: Home
nav_order: 0
---

# CCX Notification Service

The CCX Notification Service notifies customers about new issues found in their OpenShift clusters. It runs as two cronjobs: one sends events to the [notifications-backend](https://github.com/RedHatInsights/notifications-backend), which delivers them by email, in the console notification drawer (the bell icon) or through integrations like Slack, and the other creates ServiceLog entries.

Which issues are sent by each cronjob is described in the [README](https://github.com/RedHatInsights/ccx-notification-service#description).
