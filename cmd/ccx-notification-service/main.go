/*
Copyright © 2021, 2022, 2023 Red Hat, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Entry point to the notification service.
//
// The purpose of this service is to notify users about new issues found in
// their OpenShift clusters, through console.redhat.com notifications and
// ServiceLog. It runs as two cronjobs, every 15 minutes in production.
//
// The first cronjob sends events to the configured Kafka topic, one message
// per cluster, and the notification backend delivers them the way the
// customer's organization set it up: by email, in the notification drawer
// (the bell icon in the console header), or through an integration like
// Slack. The second cronjob creates ServiceLog entries, which are shown in the
// "Cluster History" tab of the cluster on console.redhat.com. Which issues
// each of them sends is configured by the event filter, thresholds and tag
// filter of the target, see README.md and docs/event_targets.md.
//
// The issues are read from the new_reports table of the notification
// database. Every processed cluster gets a new row in the reported table. For
// more info about initialising the database and perform migrations, take a
// look at the https://github.com/RedHatInsights/ccx-notification-writer.
//
// The service also pushes metrics to a Prometheus Pushgateway, so they can be
// displayed in Grafana.
package main

// Entry point to the CCX Notification service

// Generated documentation is available at:
// https://pkg.go.dev/github.com/RedHatInsights/ccx-notification-service/
//
// Documentation in literate-programming-style is available at:
// https://redhatinsights.github.io/ccx-notification-service/packages/ccx_notification_service.html

import (
	"os"

	"github.com/RedHatInsights/ccx-notification-service/conf"
	"github.com/RedHatInsights/ccx-notification-service/differ"
	"github.com/RedHatInsights/insights-operator-utils/logger"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Configuration-related constants
const (
	loadConfigurationMessage = "Load configuration"
)

func main() {
	cliFlags := setupCliFlags()
	checkArgs(&cliFlags)

	// config has exactly the same structure as *.toml file
	config, err := conf.LoadConfiguration(conf.ConfigFileEnvVariableName, conf.DefaultConfigFileName)
	if err != nil {
		log.Err(err).Msg(loadConfigurationMessage)
		os.Exit(ExitStatusConfiguration)
	}

	err = logger.InitZerolog(
		conf.GetLoggingConfiguration(&config),
		conf.GetCloudWatchConfiguration(&config),
		conf.GetSentryLoggingConfiguration(&config),
	)
	if err != nil {
		log.Err(err).Msg(loadConfigurationMessage)
		os.Exit(ExitStatusConfiguration)
	}
	// configuration is loaded, so it would be possible to display it if
	// asked by user
	if cliFlags.ShowConfiguration {
		showConfiguration(&config)
		os.Exit(ExitStatusOK)
	}

	// override default value by one read from configuration file
	if cliFlags.MaxAge == "" {
		cliFlags.MaxAge = config.Cleaner.MaxAge
	}

	if config.LoggingConf.Debug {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}
	// set log level
	// TODO: refactor utils/logger appropriately
	logLevel := convertLogLevel(config.LoggingConf.LogLevel)
	zerolog.SetGlobalLevel(logLevel)
	log.Info().
		Str("configured", config.LoggingConf.LogLevel).
		Int("internal", int(logLevel)).
		Msg("Log level")

	if cliFlags.Verbose {
		showConfiguration(&config)
	}

	os.Exit(differ.Run(config, cliFlags))
}
