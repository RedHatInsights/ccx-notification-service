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

// Package differ contains core of CCX Notification Service. Differ itself is
// implemented there, together with storage and comparator implementations.
package differ

// Generated documentation is available at:
// https://pkg.go.dev/github.com/RedHatInsights/ccx-notification-service/differ
//
// Documentation in literate-programming-style is available at:
// https://redhatinsights.github.io/ccx-notification-service/packages/differ/d.html

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/RedHatInsights/ccx-notification-service/ocmclient"
	"github.com/RedHatInsights/ccx-notification-service/producer/servicelog"

	"github.com/RedHatInsights/ccx-notification-service/producer/kafka"

	"github.com/RedHatInsights/ccx-notification-service/conf"
	"github.com/RedHatInsights/ccx-notification-service/producer"
	"github.com/RedHatInsights/ccx-notification-service/types"
	"github.com/RedHatInsights/insights-operator-utils/evaluator"
	"github.com/RedHatInsights/insights-operator-utils/logger"
)

// Exit codes
const (
	// ExitStatusOK means that the tool finished with success
	ExitStatusOK = iota
	// ExitStatusConfiguration is an error code related to program configuration
	ExitStatusConfiguration
	// ExitStatusError is a general error code
	ExitStatusError
	// ExitStatusStorageError is returned in case of any consumer-related error
	ExitStatusStorageError
	// ExitStatusFetchContentError is returned in case content cannot be fetch correctly
	ExitStatusFetchContentError
	// ExitStatusKafkaBrokerError is for kafka broker connection establishment errors
	ExitStatusKafkaBrokerError
	// ExitStatusKafkaProducerError is for kafka event production failures
	ExitStatusKafkaProducerError
	// ExitStatusKafkaConnectionNotClosedError is raised when connection cannot be closed
	ExitStatusKafkaConnectionNotClosedError
	// ExitStatusCleanerError is raised when clean operation is not successful
	ExitStatusCleanerError
	// ExitStatusMetricsError is raised when prometheus metrics cannot be pushed
	ExitStatusMetricsError
	// ExitStatusEventFilterError is raised when event filter is not set correctly
	ExitStatusEventFilterError
	// ExitStatusServiceLogError is raised when Service Log notifier cannot be initialized
	ExitStatusServiceLogError
	// ExitStatusAggregatorStorageError is raised when the aggregator DB connection fails
	ExitStatusAggregatorStorageError
)

// Total risk values
const (
	// TotalRiskLow is the numerical representation of 'Low' total risk
	TotalRiskLow = 1
	// TotalRiskModerate is the numerical representation of 'Moderate' total risk
	TotalRiskModerate = iota + 1
	// TotalRiskImportant   is the numerical representation of 'Important  ' total risk
	TotalRiskImportant
	// TotalRiskCritical is the numerical representation of 'Critical' total risk
	TotalRiskCritical
	// TotalRiskMax is the highest total risk handled
	TotalRiskMax = TotalRiskCritical
	// TotalRiskMin is the lowest total risk handled
	TotalRiskMin = TotalRiskLow
)

// Messages
const (
	serviceName                   = "CCX Notification Service"
	separator                     = "------------------------------------------------------------"
	operationFailedMessage        = "Operation failed"
	clusterEntryMessage           = "cluster entry"
	organizationIDAttribute       = "org id"
	AccountNumberAttribute        = "account number"
	typeAttribute                 = "type"
	clusterAttribute              = "cluster"
	ruleAttribute                 = "rule"
	likelihoodAttribute           = "likelihood"
	impactAttribute               = "impact"
	errorKeyAttribute             = "error key"
	numberOfEventsAttribute       = "number of events"
	omittedRuleHitsAttribute      = "omitted rule hits"
	rulesInCooldownAttribute      = "rules in cooldown"
	clustersAttribute             = "clusters"
	totalRiskAttribute            = "totalRisk"
	errorStr                      = "Error:"
	reportWithHighImpactMessage   = "Report with impact higher than configured threshold detected"
	invalidJSONContent            = "The provided content cannot be encoded as JSON."
	metricsPushFailedMessage      = "Couldn't push prometheus metrics"
	tagsNotSetMessage             = "Tags for tag filter not set"
	evaluationErrorMessage        = "Evaluation error"
	serviceLogSendErrorMessage    = "Sending entry to service log failed for this report"
	renderReportsFailedMessage    = "Rendering reports failed for this cluster"
	ReportNotFoundError           = "report for rule ID %v and error key %v has not been found"
	destinationNotSet             = "No known event destination configured. Aborting."
	onlyOneDestinationAllowed     = "Only one integration should be enabled (Kafka / Service log. Review your config."
	configurationProblem          = "Configuration problem"
	noEquivalentSeverityMessage   = "No Service log severity defined for given total risk. Creating event with Low severity"
	aggregatorDBConnectionMessage = "Connecting to aggregator database to fetch disabled rules"
	aggregatorDBClosedMessage     = "Aggregator database connection closed"
	aggregatorDBSkippedMessage    = "Skipping aggregator DB connection (--ignore-disabled-rules is set)"
	disabledRuleSkippedMessage    = "Skipping rule disabled by the customer"
	disabledRulesOmittedMessage   = "Omitting rules disabled by the customer from the stored report"
	disabledRulesKeptMessage      = "Kept the disabled rules of the test org only"
	rulesInCooldownMessage        = "Skipping rules in cooldown"
	ruleNotifiedMessage           = "Notifying the rule"
	filterReportFailedMessage     = "Cannot filter disabled rules out of the report. The original report will be stored"
)

// Constants for env var names
const (
	// TODO(CCXDEV-17172): temporary, remove once the disabled rules are
	// enforced for every organization
	disabledRulesTestOrgEnvVariableName = "DISABLED_RULES_TEST_ORG_ID"
)

// Constants for notification message top level fields
const (
	notificationBundleName      = "openshift"
	notificationApplicationName = "advisor"
)

// Constants for notification event expected fields
const (
	// INSTANT NOTIFICATION PAYLOAD FIELDS
	notificationPayloadRuleDescription = "rule_description"
	notificationPayloadRuleURL         = "rule_url"
	notificationPayloadTotalRisk       = "total_risk"
	notificationPayloadPublishDate     = "publish_date"
)

// Constants for notification context expected fields
const (
	notificationContextDisplayName = "display_name"
	notificationContextHostURL     = "host_url"
)

// Constants for the raw report JSON document
const (
	// reportsJSONField is the name of the top level key holding the list of
	// rule hits in the report JSON document
	reportsJSONField = "reports"

	// ruleModuleSuffix is the suffix of the fully qualified rule module
	// stored in the "component" field of each rule hit, e.g.
	// ccx_rules_ocp.external.rules.nodes_requirements_check.report
	ruleModuleSuffix = ".report"
)

// Constants used to filter events
const (
	DefaultTotalRiskThreshold = 2
	DefaultEventFilter        = "totalRisk >= totalRiskThreshold"
)

// Constants used for creating Service Log entries - there is a length limit on text fields in Service Log,
// which will return an error status code in case this limit is exceeded
const (
	serviceLogSummaryMaxLength     = 255
	serviceLogDescriptionMaxLength = 4000

	ServiceLogSeverityLow       = "Low"
	ServiceLogSeverityModerate  = "Moderate"
	ServiceLogSeverityImportant = "Important"
	ServiceLogSeverityCritical  = "Critical"
)

// EventThresholds structure contains all threshold values for event filter
// evaluator
type EventThresholds struct {
	TotalRisk  int
	Likelihood int
	Impact     int
	Severity   int
}

// EventValue structure contains all event values for event filter evaluator
type EventValue struct {
	TotalRisk  int
	Likelihood int
	Impact     int
	Severity   int
}

// NotificationURLs structure contains all the URLs that are inserted in the notifications
type NotificationURLs struct {
	ClusterDetails  string
	RuleDetails     string
	InsightsAdvisor string
}

// Differ is the struct that holds all the dependencies and configuration of this service
type Differ struct {
	Storage              Storage
	Notifier             producer.Producer
	NotificationType     types.EventType
	Target               types.EventTarget
	PreviouslyReported   types.NotifiedRecordsPerCluster
	CoolDown             string
	Thresholds           EventThresholds
	Filter               string
	FilterByTag          bool
	TagsSet              types.TagsSet
	IgnoreDisabledRules  bool
	AggregatorStorage    Storage
	ClusterDisabledRules types.ClusterDisabledRules
	OrgDisabledRules     types.OrgDisabledRules
}

// TODO: same way we have a Differ struct now, we should have a struct
// holding the details of each notification target instead of global
// variables.
var (
	notificationType      types.EventType
	notificationEventURLs NotificationURLs
	serviceLogSeverityMap map[int]string
)

func calculateTotalRisk(impact, likelihood int) int {
	return (impact + likelihood) / 2
}

// ccx_rules_ocp.external.rules.cluster_wide_proxy_auth_check.report
// ->
// cluster_wide_proxy_auth_check
//
// The plain rule name is what the rule content is keyed by. It must not be
// used to match disabled rules, see isRuleDisabled.
func moduleToRuleName(module types.ModuleName) types.RuleName {
	result := strings.TrimSuffix(string(module), ruleModuleSuffix)
	return ruleIDToRuleName(types.RuleID(result))
}

// ccx_rules_ocp.external.rules.cluster_wide_proxy_auth_check
// ->
// cluster_wide_proxy_auth_check
func ruleIDToRuleName(ruleID types.RuleID) types.RuleName {
	return types.RuleName(ruleID[strings.LastIndex(string(ruleID), ".")+1:])
}

func findRuleByNameAndErrorKey(
	ruleContent types.RulesMap, ruleName types.RuleName, errorKey types.ErrorKey) (
	likelihood int, impact int, totalRisk int, description string, tags types.TagsSet) {
	rc := ruleContent[string(ruleName)]
	ek := rc.ErrorKeys
	val := ek[string(errorKey)]
	likelihood = val.Metadata.Likelihood
	description = val.Metadata.Description
	impact = val.Metadata.Impact.Impact
	totalRisk = calculateTotalRisk(likelihood, impact)
	tags = types.MakeSetOfTags(val.Metadata.Tags)
	return
}

// evaluateFilterExpression function tries to evaluate event filter expression
// based on provided threshold values and actual recommendation values
func evaluateFilterExpression(eventFilter string, thresholds EventThresholds, eventValue EventValue) (int, error) {

	// values to be passed into expression evaluator
	values := make(map[string]int)
	values["likelihoodThreshold"] = thresholds.Likelihood
	values["impactThreshold"] = thresholds.Impact
	values["severityThreshold"] = thresholds.Severity
	values["totalRiskThreshold"] = thresholds.TotalRisk
	values["likelihood"] = eventValue.Likelihood
	values["impact"] = eventValue.Impact
	values["severity"] = eventValue.Severity
	values["totalRisk"] = eventValue.TotalRisk

	// try to evaluate event filter expression
	return evaluator.Evaluate(eventFilter, values)
}

func setServiceLogSeverityMap() {
	serviceLogSeverityMap = make(map[int]string, 4)
	serviceLogSeverityMap[TotalRiskLow] = ServiceLogSeverityLow
	serviceLogSeverityMap[TotalRiskModerate] = ServiceLogSeverityModerate
	serviceLogSeverityMap[TotalRiskImportant] = ServiceLogSeverityImportant
	serviceLogSeverityMap[TotalRiskCritical] = ServiceLogSeverityCritical
}

func findRenderedReport(reports []types.RenderedReport, ruleName types.RuleName, errorKey types.ErrorKey) (types.RenderedReport, error) {
	for _, report := range reports {
		reportRuleName := ruleIDToRuleName(report.RuleID)
		if reportRuleName == ruleName && report.ErrorKey == errorKey {
			return report, nil
		}
	}
	return types.RenderedReport{}, fmt.Errorf(ReportNotFoundError, ruleName, errorKey)
}

func createServiceLogEntry(report *types.RenderedReport, cluster types.ClusterEntry, createdBy, username, severity string) types.ServiceLogEntry {
	logEntry := types.ServiceLogEntry{
		ClusterUUID: cluster.ClusterName,
		Description: report.Reason,
		ServiceName: serviceName,
		Severity:    severity,
		Summary:     report.Description,
		CreatedBy:   createdBy,
		Username:    username,
	}

	// It is necessary to truncate the fields because of Service Log limitations
	if len(logEntry.Summary) > serviceLogSummaryMaxLength {
		logEntry.Summary = logEntry.Summary[:serviceLogSummaryMaxLength]
	}

	if len(logEntry.Description) > serviceLogDescriptionMaxLength {
		logEntry.Description = logEntry.Description[:serviceLogDescriptionMaxLength]
	}

	return logEntry
}

// evaluateTagFilter checks if processed rule contains all required tags, for
// example tag "osd_customer".
func evaluateTagFilter(filterEnabled bool, tagsSet, reportItemTags types.TagsSet) bool {
	if !filterEnabled {
		return true
	}

	for neededTag := range tagsSet {
		if _, ok := reportItemTags[neededTag]; !ok {
			return false
		}
	}

	return true
}

// isRuleDisabled reports whether the given rule hit, identified by its module
// (the "component" field of the report hit) and error key, has been disabled by
// the customer for the given cluster. Both disabled-rule sources loaded from the
// aggregator database at startup are consulted, and a match in either one means
// the rule is disabled and must be skipped:
//
//   - per-cluster disable, the `cluster_rule_toggle` map keyed by
//     (org_id, cluster_id, rule_id, error_key). The aggregator stores the module
//     as it is in the rule_id column, including the ".report" suffix.
//
//   - org-wide ack, the `rule_disable` map keyed by (org_id, rule_id, error_key).
//     The aggregator stores the module without its ".report" suffix in rule_id.
//
// Matching is exact on purpose and mirrors how insights-results-smart-proxy
// decides whether a rule is shown as disabled. No other rule_id format is tried
// in order to mimic the behavior of smart-proxy and aggregator.
//
// Both lookups are O(1). When --ignore-disabled-rules is set both maps are
// empty, so every rule is treated as enabled.
func (d *Differ) isRuleDisabled(cluster types.ClusterEntry, module types.ModuleName, errorKey types.ErrorKey) bool {
	orgID := fmt.Sprint(cluster.OrgID)

	// cluster_rule_toggle keeps the ".report" suffix in rule_id
	clusterKey := types.ClusterRuleKey{
		OrgID:     orgID,
		ClusterID: cluster.ClusterName,
		RuleID:    types.RuleID(module),
		ErrorKey:  errorKey,
	}
	if _, disabledForCluster := d.ClusterDisabledRules[clusterKey]; disabledForCluster {
		return true
	}

	// rule_disable stores rule_id without the ".report" suffix
	orgKey := types.OrgRuleKey{
		OrgID:    orgID,
		RuleID:   types.RuleID(strings.TrimSuffix(string(module), ruleModuleSuffix)),
		ErrorKey: errorKey,
	}
	if _, ackedForOrg := d.OrgDisabledRules[orgKey]; ackedForOrg {
		return true
	}

	return false
}

// hasDisabledRuleHit reports whether the customer has disabled any of the given
// rule hits of the cluster. It is always false when no rule is disabled at all,
// which is also the case when --ignore-disabled-rules is set (maps are empty).
func (d *Differ) hasDisabledRuleHit(cluster types.ClusterEntry, ruleHits types.ReportContent) bool {
	if len(d.ClusterDisabledRules) == 0 && len(d.OrgDisabledRules) == 0 {
		return false
	}
	for _, ruleHit := range ruleHits {
		if d.isRuleDisabled(cluster, ruleHit.Module, ruleHit.ErrorKey) {
			return true
		}
	}
	return false
}

// filterDisabledRulesFromReport returns the given report with all the rule hits
// the customer has disabled removed from the "reports" array. The filtered
// report is the one stored in the `report` column of the `reported` table, so
// that a disabled rule never becomes part of the comparison baseline used by
// ShouldNotify. When the rule is re-enabled later on, IssueNotInReport does not
// find it in the last "sent" record and the customer is notified again. This
// also prevents a disabled rule from getting an artificial cooldown extension
// when a different rule of the same cluster triggers a notification.
//
// The document is handled as raw JSON on purpose, so we don't lose any additional
// fields/keys that are in the report (we only care about report items / rule hits).
// The individual report items are marshalled into Go structs and later re-marshalled into JSON.
//
// The original report is returned unchanged when no rule hit is disabled, which
// is also the case when --ignore-disabled-rules is set (maps are empty).
//
// ruleHits are the rule hits of the very same report, already deserialized by
// the caller. They are checked first, so the raw JSON is parsed only for the
// few reports with a disabled rule hit, not for every report processed.
func (d *Differ) filterDisabledRulesFromReport(cluster types.ClusterEntry, ruleHits types.ReportContent, report types.ClusterReport) types.ClusterReport {
	if !d.hasDisabledRuleHit(cluster, ruleHits) {
		return report
	}

	logFilteringError := func(err error) {
		log.Err(err).
			Str(clusterAttribute, string(cluster.ClusterName)).
			Msg(filterReportFailedMessage)
	}

	var rawReport map[string]json.RawMessage
	if err := json.Unmarshal([]byte(report), &rawReport); err != nil {
		logFilteringError(err)
		return report
	}

	rawReportItems, found := rawReport[reportsJSONField]
	if !found {
		return report
	}

	var reportItems []json.RawMessage
	if err := json.Unmarshal(rawReportItems, &reportItems); err != nil {
		logFilteringError(err)
		return report
	}

	// the slice is never nil so that an empty result is serialized as [] and
	// not as null
	activeReportItems := make([]json.RawMessage, 0, len(reportItems))
	for _, rawReportItem := range reportItems {
		// the report item is deserialized only to identify the rule hit by its
		// module ("component") and error key ("key"), the same way the Kafka
		// and ServiceLog filters do. The raw JSON is what ends up in the
		// filtered report
		var reportItem types.ReportItem
		if err := json.Unmarshal(rawReportItem, &reportItem); err != nil {
			logFilteringError(err)
			return report
		}

		if d.isRuleDisabled(cluster, reportItem.Module, reportItem.ErrorKey) {
			continue
		}

		activeReportItems = append(activeReportItems, rawReportItem)
	}

	if len(activeReportItems) == len(reportItems) {
		// nothing has been disabled, so the report is stored as it is
		return report
	}

	filteredReportItems, err := json.Marshal(activeReportItems)
	if err != nil {
		logFilteringError(err)
		return report
	}
	rawReport[reportsJSONField] = filteredReportItems

	filteredReport, err := json.Marshal(rawReport)
	if err != nil {
		logFilteringError(err)
		return report
	}

	// TODO(CCXDEV-17172): back to Debug once the disabled rules are enforced
	// for every organization
	log.Info().
		Str(clusterAttribute, string(cluster.ClusterName)).
		Int(omittedRuleHitsAttribute, len(reportItems)-len(activeReportItems)).
		Msg(disabledRulesOmittedMessage)

	return types.ClusterReport(filteredReport)
}

// isDisabledRulesTestOrg reports whether the given organization is the one
// the rules disabled by customers are enforced for (temporary, CCXDEV-17172).
func isDisabledRulesTestOrg(orgID string) bool {
	// TODO(CCXDEV-17172): remove once the disabled rules are enforced for
	// every organization
	return orgID == os.Getenv(disabledRulesTestOrgEnvVariableName)
}

// logDisabledRuleSkip logs that a rule was skipped.
// Shared by both filtering loops (Kafka and ServiceLog)
func logDisabledRuleSkip(cluster types.ClusterEntry, ruleName types.RuleName, errorKey types.ErrorKey) {
	// TODO(CCXDEV-17172): back to Debug once the disabled rules are enforced
	// for every organization
	log.Info().
		Str(clusterAttribute, string(cluster.ClusterName)).
		Str(ruleAttribute, string(ruleName)).
		Str(errorKeyAttribute, string(errorKey)).
		Msg(disabledRuleSkippedMessage)
}

// cooldownRuleEntry formats a rule hit held back by the cooldown the way it is
// listed by logRulesInCooldown.
func cooldownRuleEntry(ruleName types.RuleName, errorKey types.ErrorKey) string {
	return string(ruleName) + "|" + string(errorKey)
}

// logRulesInCooldown logs all the rule hits of the cluster held back by the
// cooldown in a single line, and nothing when there are none.
// Shared by both filtering loops (Kafka and ServiceLog)
func logRulesInCooldown(cluster types.ClusterEntry, rulesInCooldown []string) {
	if len(rulesInCooldown) == 0 {
		return
	}
	log.Info().
		Str(clusterAttribute, string(cluster.ClusterName)).
		Strs(rulesInCooldownAttribute, rulesInCooldown).
		Msg(rulesInCooldownMessage)
}

func (d *Differ) getReportsWithIssuesToNotify(reports types.ReportContent, cluster types.ClusterEntry, ruleContent types.RulesMap) (reportsWithIssues types.ReportContent) {
	reportsWithIssues = make(types.ReportContent, 0, len(reports))

	// TODO(CCXDEV-17172): log the cooldown and notification decisions of the
	// test org's clusters at info level, the cooldown ones in one line per
	// cluster
	testOrg := isDisabledRulesTestOrg(fmt.Sprint(cluster.OrgID))
	var rulesInCooldown []string

	for _, r := range reports {
		ruleName := moduleToRuleName(r.Module)
		errorKey := r.ErrorKey

		// TODO: Duplicated - the rest of this loop body mirrors
		// produceEntriesToKafka: Only the skip logging (logDisabledRuleSkip) is shared.

		// Skip disabled rules before anything else, so a disabled rule never reaches ShouldNotify.
		// Both the per-cluster and org-wide disabled rules are taken into account.
		// They are matched by the module, not by the plain rule name.
		if d.isRuleDisabled(cluster, r.Module, errorKey) {
			logDisabledRuleSkip(cluster, ruleName, errorKey)
			continue
		}

		likelihood, impact, totalRisk, _, tags := findRuleByNameAndErrorKey(ruleContent, ruleName, errorKey)
		eventValue := EventValue{
			Likelihood: likelihood,
			Impact:     impact,
			TotalRisk:  totalRisk,
		}

		// try to evaluate event filter expression
		result, err := evaluateFilterExpression(d.Filter,
			d.Thresholds, eventValue)
		if err != nil {
			log.Err(err).Msg(evaluationErrorMessage)
			continue
		}

		// check if rule contains expected tag(s) if filtering by tags is enabled
		ruleTagCondition := evaluateTagFilter(d.FilterByTag, d.TagsSet, tags)

		// send message to target only if message pass both filters
		if result > 0 && ruleTagCondition {
			if !d.ShouldNotify(cluster, r) {
				NotificationNotSentSameState.Inc()
				if testOrg {
					rulesInCooldown = append(rulesInCooldown, cooldownRuleEntry(ruleName, errorKey))
				}
				continue
			}
			if testOrg {
				log.Info().
					Str(clusterAttribute, string(cluster.ClusterName)).
					Str(ruleAttribute, string(ruleName)).
					Str(errorKeyAttribute, string(errorKey)).
					Msg(ruleNotifiedMessage)
			}
			log.Debug().
				Str(typeAttribute, r.Type).
				Str(ruleAttribute, string(ruleName)).
				Str(errorKeyAttribute, string(errorKey)).
				Int(likelihoodAttribute, likelihood).
				Int(impactAttribute, impact).
				Int(totalRiskAttribute, totalRisk).
				Msg(reportWithHighImpactMessage)

			r.TotalRisk = eventValue.TotalRisk
			reportsWithIssues = append(reportsWithIssues, r)
		}
	}
	logRulesInCooldown(cluster, rulesInCooldown)
	return
}

func getServiceLogSeverity(totalRisk int) string {
	if totalRisk >= TotalRiskMin && totalRisk <= TotalRiskMax {
		return serviceLogSeverityMap[totalRisk]
	}
	log.Warn().Int("total_risk", totalRisk).Msg(noEquivalentSeverityMessage)
	return ServiceLogSeverityLow
}

func (d *Differ) createAndSendServiceLogEntry(configuration *conf.ConfigStruct, renderedReport *types.RenderedReport,
	totalRisk int, cluster types.ClusterEntry) error {
	// we need to pass the correct "created_by" and "username" attributes
	// to ServiceLog REST API
	serviceLogConfiguration := conf.GetServiceLogConfiguration(configuration)
	createdBy := serviceLogConfiguration.CreatedBy
	username := serviceLogConfiguration.Username

	logEntry := createServiceLogEntry(renderedReport, cluster, createdBy, username, getServiceLogSeverity(totalRisk))

	msgBytes, err := json.Marshal(logEntry)
	if err != nil {
		log.Error().Err(err).Msg(invalidJSONContent)
		return nil
	}

	log.Debug().
		Str(clusterAttribute, string(cluster.ClusterName)).
		Str("message", string(msgBytes)).
		Msg("Producing service log message")
	_, _, err = d.Notifier.ProduceMessage(msgBytes)
	if err != nil {
		NotificationNotSentErrorState.Inc()
		log.Warn().
			Err(err).
			Str(clusterAttribute, string(cluster.ClusterName)).
			Str(ruleAttribute, string(renderedReport.RuleID)).
			Str(errorKeyAttribute, string(renderedReport.ErrorKey)).
			Msg(serviceLogSendErrorMessage)
		return err
	}
	NotificationSent.Inc()
	return nil
}

// ProduceEntriesToServiceLog sends an entry to the service log integration
// for each issue found in the given reports
func (d *Differ) ProduceEntriesToServiceLog(configuration *conf.ConfigStruct, cluster types.ClusterEntry,
	rules types.Rules, ruleContent types.RulesMap, reports types.ReportContent) (totalMessages int, err error) {

	//TODO: Use pointer when passing around clusterEntry
	reportsToRender := d.getReportsWithIssuesToNotify(reports, cluster, ruleContent)

	if len(reportsToRender) != 0 {
		dependenciesConfiguration := conf.GetDependenciesConfiguration(configuration)
		renderedReports, err := renderReportsForCluster(
			&dependenciesConfiguration, cluster.ClusterName,
			reportsToRender, rules)

		if err != nil {
			log.Warn().
				Err(err).
				Str("cluster name", string(cluster.ClusterName)).
				Msg(renderReportsFailedMessage)
			return totalMessages, err
		}

		for _, r := range reportsToRender {
			ruleName := moduleToRuleName(r.Module)
			errorKey := r.ErrorKey

			ReportWithHighImpact.Inc()
			renderedReport, err := findRenderedReport(renderedReports, ruleName, errorKey)

			if err != nil {
				log.Err(err).Msgf("Output from content template renderer does not contain "+
					"result for cluster %s, rule %s and error key %s", cluster.ClusterName, ruleName, errorKey)
				continue
			}

			addDetailedInfoURLToRenderedReport(&renderedReport, &configuration.ServiceLog.RuleDetailsURI)

			if err = d.createAndSendServiceLogEntry(configuration, &renderedReport, r.TotalRisk, cluster); err != nil {
				continue
			}

			totalMessages++
		}
	}

	return totalMessages, nil
}

func (d *Differ) produceEntriesToKafka(cluster types.ClusterEntry, ruleContent types.RulesMap,
	reportItems types.ReportContent, report types.ClusterReport) (int, error) {

	// the report stored in the `reported` table must not contain the rules the
	// customer has disabled. It is filtered once here so that all the record
	// writing paths below (same state, sent state and error state) store the
	// very same filtered report.
	reportToStore := d.filterDisabledRulesFromReport(cluster, reportItems, report)

	notificationMsg := generateInstantNotificationMessage(
		&notificationEventURLs.ClusterDetails,
		fmt.Sprint(cluster.AccountNumber),
		fmt.Sprint(cluster.OrgID),
		string(cluster.ClusterName))
	notifiedAt := types.Timestamp(time.Now())

	// TODO(CCXDEV-17172): log the cooldown and notification decisions of the
	// test org's clusters at info level, the cooldown ones in one line per
	// cluster
	testOrg := isDisabledRulesTestOrg(fmt.Sprint(cluster.OrgID))
	var rulesInCooldown []string

	for _, r := range reportItems {
		module := r.Module
		ruleName := moduleToRuleName(module)
		errorKey := r.ErrorKey

		//TODO: Duplicated - see getReportsWithIssuesToNotify.

		// Skip rules the customer has disabled before anything else, so a
		// disabled rule never reaches the total risk filter or ShouldNotify.
		// Both the per-cluster (cluster_rule_toggle) and org-wide (rule_disable)
		// maps are consulted. They are matched by the module, not by the plain
		// rule name.
		if d.isRuleDisabled(cluster, module, errorKey) {
			logDisabledRuleSkip(cluster, ruleName, errorKey)
			continue
		}

		likelihood, impact, totalRisk, description, tags := findRuleByNameAndErrorKey(ruleContent, ruleName, errorKey)
		eventValue := EventValue{
			Likelihood: likelihood,
			Impact:     impact,
			TotalRisk:  totalRisk,
		}

		// try to evaluate event filter expression
		result, err := evaluateFilterExpression(d.Filter,
			d.Thresholds, eventValue)
		if err != nil {
			log.Err(err).Msg(evaluationErrorMessage)
			continue
		}

		// check if rule contains expected tag(s) if filtering by tags is enabled
		ruleTagCondition := evaluateTagFilter(d.FilterByTag, d.TagsSet, tags)

		// send message to target only if message pass both filters
		if result > 0 && ruleTagCondition {
			if !d.ShouldNotify(cluster, r) {
				if testOrg {
					rulesInCooldown = append(rulesInCooldown, cooldownRuleEntry(ruleName, errorKey))
				}
				continue
			}
			if testOrg {
				log.Info().
					Str(clusterAttribute, string(cluster.ClusterName)).
					Str(ruleAttribute, string(ruleName)).
					Str(errorKeyAttribute, string(errorKey)).
					Msg(ruleNotifiedMessage)
			}
			log.Debug().
				Str(typeAttribute, r.Type).
				Str(ruleAttribute, string(ruleName)).
				Str(errorKeyAttribute, string(errorKey)).
				Int(likelihoodAttribute, likelihood).
				Int(impactAttribute, impact).
				Int(totalRiskAttribute, totalRisk).
				Msg(reportWithHighImpactMessage)
			ReportWithHighImpact.Inc()
			notificationPayloadURL := generateNotificationPayloadURL(&notificationEventURLs.RuleDetails, string(cluster.ClusterName), module, errorKey)
			appendEventToNotificationMessage(notificationPayloadURL, &notificationMsg, description, totalRisk, time.Time(cluster.UpdatedAt).UTC().Format(time.RFC3339Nano))
		}
	}
	logRulesInCooldown(cluster, rulesInCooldown)

	if len(notificationMsg.Events) == 0 {
		updateNotificationRecordSameState(d.Storage, cluster, reportToStore, notifiedAt, types.NotificationBackendTarget)
		return 0, nil
	}

	log.Debug().
		Str(clusterAttribute, string(cluster.ClusterName)).
		Int(numberOfEventsAttribute, len(notificationMsg.Events)).
		Msg("Producing instant notification")

	msgBytes, err := json.Marshal(notificationMsg)
	if err != nil {
		log.Error().Err(err).Msg(invalidJSONContent)
		return -1, err
	}
	_, offset, err := d.Notifier.ProduceMessage(msgBytes)
	if err != nil {
		log.Error().
			Str(errorStr, err.Error()).
			Msg("Couldn't send notification message to kafka topic.")
		updateNotificationRecordErrorState(d.Storage, err, cluster, reportToStore, notifiedAt, types.NotificationBackendTarget)
		return -1, err
	}

	if offset != -1 {
		// update the database if any message is sent (not a DisabledProducer)
		log.Debug().Msg("notifier is not disabled so DB is updated")
		updateNotificationRecordSentState(d.Storage, cluster, reportToStore, notifiedAt, types.NotificationBackendTarget)
		return len(notificationMsg.Events), nil
	}
	return 0, nil
}

// checkReadError function checks whether reading from read_errors table was
// successful. This log gives important context as the insertion into the
// read_error will fail if there's already a row but we couldn't read it for
// whatever reason.
func checkReadError(err error) {
	if err != nil {
		log.Err(err).Msg("read_errors read access error")
	}
}

// checkWriteError function checks whether writing into read_errors table was
// successful
func checkWriteError(err error) {
	if err != nil {
		log.Err(err).Msg("read_errors write access error")
	}
}

func (d *Differ) processReportsByCluster(config *conf.ConfigStruct, ruleContent types.RulesMap, clusters []types.ClusterEntry) {
	notifiedIssues := 0
	clustersCount := len(clusters)
	skippedEntries := 0
	emptyEntries := 0

	var rules types.Rules
	if conf.GetServiceLogConfiguration(config).Enabled {
		setServiceLogSeverityMap()
		rules = getAllContentFromMap(ruleContent)
	}

	for i, cluster := range clusters {
		log.Debug().
			Int("#", i).
			Int("of", clustersCount).
			Int(organizationIDAttribute, int(cluster.OrgID)).
			Int(AccountNumberAttribute, int(cluster.AccountNumber)).
			Str(clusterAttribute, string(cluster.ClusterName)).
			Msg(clusterEntryMessage)

		timer := TimeOperation("read_report_for_cluster")
		report, err := d.Storage.ReadReportForClusterAtTime(cluster.OrgID, cluster.ClusterName, cluster.UpdatedAt)
		timer()
		if err != nil {
			if err == sql.ErrNoRows {
				log.Warn().
					Int(organizationIDAttribute, int(cluster.OrgID)).
					Str(clusterAttribute, string(cluster.ClusterName)).
					Time("since", time.Time(cluster.UpdatedAt)).
					Msg("No report found for cluster, skipping")
				skippedEntries++
				continue
			}
			// is the problem reported already?
			reportedAlready, readErr := d.Storage.ReadErrorExists(cluster.OrgID, cluster.ClusterName, cluster.UpdatedAt)
			checkReadError(readErr)

			// if the error is reported already, skip to next one
			if reportedAlready {
				log.Debug().
					Int(organizationIDAttribute, int(cluster.OrgID)).
					Str(clusterAttribute, string(cluster.ClusterName)).
					Time("since", time.Time(cluster.UpdatedAt)).
					Msg("Read error already exists")
				continue
			}
			// if not reported, process the error
			ReadReportForClusterErrors.Inc()
			skippedEntries++
			log.Err(err).Msg(operationFailedMessage)
			writeErr := d.Storage.WriteReadError(cluster.OrgID, cluster.ClusterName, time.Time(cluster.UpdatedAt), err)
			checkWriteError(writeErr)
			continue
		}

		var deserialized types.Report
		err = json.Unmarshal([]byte(report), &deserialized)
		if err != nil {
			DeserializeReportErrors.Inc()
			skippedEntries++
			log.Err(err).Msg("Deserialization error - Couldn't create report object")
			log.Debug().Bytes("bytes", []byte(report)).Msg("Data to be deserialized")
			continue
		}

		if len(deserialized.Reports) == 0 {
			log.Debug().Msgf("No reports in notification database for cluster %s", cluster.ClusterName)
			emptyEntries++
			continue
		}

		if conf.GetServiceLogConfiguration(config).Enabled {
			notifiedAt := types.Timestamp(time.Now())
			timer = TimeOperation("send_notification_servicelog")
			newNotifiedIssues, err := d.ProduceEntriesToServiceLog(config, cluster, rules, ruleContent, deserialized.Reports)
			timer()
			// the report stored in the `reported` table must not contain the
			// rules the customer has disabled. ProduceEntriesToServiceLog
			// neither receives nor returns the report, so the filtering is done
			// here, right before the record is written.
			reportToStore := d.filterDisabledRulesFromReport(cluster, deserialized.Reports, report)
			timer = TimeOperation("update_notification_record_state_servicelog")
			updateNotificationRecordState(d.Storage, cluster, reportToStore, newNotifiedIssues, notifiedAt, types.ServiceLogTarget, err)
			timer()
			notifiedIssues += newNotifiedIssues
		}

		if !conf.GetKafkaBrokerConfiguration(config).Enabled {
			continue
		}
		timer = TimeOperation("send_notification_kafka")
		newNotifiedIssues, err := d.produceEntriesToKafka(cluster, ruleContent, deserialized.Reports, report)
		timer()
		if err != nil {
			log.Err(err).
				Str(clusterAttribute, string(cluster.ClusterName)).
				Msg("Unable to send the notification message to Kafka")
			continue
		}
		notifiedIssues += newNotifiedIssues
	}
	log.Info().Msgf("Number of reports not retrieved/deserialized: %d", skippedEntries)
	log.Info().Msgf("Number of empty reports skipped: %d", emptyEntries)
	log.Info().Msgf("Number of high impact issues notified: %d", notifiedIssues)
}

// ProcessClusters function creates desired notification messages for all the
// clusters obtained from the database
func (d *Differ) ProcessClusters(config *conf.ConfigStruct, ruleContent types.RulesMap,
	clusters []types.ClusterEntry) {
	if d.NotificationType == types.InstantNotif {
		d.processReportsByCluster(config, ruleContent, clusters)
	}
}

// SetupKafkaProducer function creates a Kafka producer using the provided configuration
func (d *Differ) SetupKafkaProducer(config *conf.ConfigStruct) error {
	kafkaProducer, err := kafka.New(config)
	if err != nil {
		ProducerSetupErrors.Inc()
		log.Error().
			Str(errorStr, err.Error()).
			Msg("Couldn't initialize Kafka producer with the provided config.")
		return &KafkaBrokerError{}
	}
	d.Notifier = kafkaProducer
	log.Info().Msg("Kafka producer ready")
	return nil
}

func (d *Differ) setupServiceLogProducer(config *conf.ConfigStruct) error {
	serviceLogConfig := conf.GetServiceLogConfiguration(config)
	conn, err := ocmclient.NewOCMClient(serviceLogConfig.ClientID, serviceLogConfig.ClientSecret,
		serviceLogConfig.URL, serviceLogConfig.TokenURL)
	if err != nil {
		log.Error().Err(err).Msg("got error while setting up the connection to OCM API gateway")
		return nil
	}
	serviceLogProducer, err := servicelog.New(&serviceLogConfig, conn)
	if err != nil {
		ProducerSetupErrors.Inc()
		log.Error().
			Str(errorStr, err.Error()).
			Msg("Couldn't initialize Service Log producer with the provided config.")
		return &ServiceLogError{Msg: err.Error()}
	}
	d.Notifier = serviceLogProducer
	log.Info().Msg("Service Log producer ready")
	return nil
}

// generateInstantNotificationMessage function generates a notification message
// container with no events for a given account+cluster
func generateInstantNotificationMessage(
	clusterURI *string, accountID, orgID, clusterID string) (
	notification types.NotificationMessage) {
	var events []types.Event
	notificationContext := types.NotificationContext{
		notificationContextDisplayName: clusterID,
		notificationContextHostURL:     strings.Replace(*clusterURI, "{cluster_id}", clusterID, 1),
	}

	notification = types.NotificationMessage{
		Bundle:      notificationBundleName,
		Application: notificationApplicationName,
		EventType:   types.InstantNotif.ToString(),
		Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
		AccountID:   accountID,
		OrgID:       orgID,
		Events:      events,
		Context:     notificationContext,
	}
	return
}

func generateNotificationPayloadURL(
	ruleURI *string, clusterID string, module types.ModuleName, errorKey types.ErrorKey) (
	notificationPayloadURL string) {
	parsedModule := strings.ReplaceAll(string(module), ".", "|")
	replacer := strings.NewReplacer("{cluster_id}", clusterID, "{module}", parsedModule, "{error_key}", string(errorKey))
	notificationPayloadURL = replacer.Replace(*ruleURI)
	return
}

// appendEventToNotificationMessage function adds a new event to the given notification message after constructing the payload string
func appendEventToNotificationMessage(notificationPayloadURL string, notification *types.NotificationMessage, ruleDescription string, totalRisk int, publishDate string) {

	payload := types.EventPayload{
		notificationPayloadRuleDescription: ruleDescription,
		notificationPayloadRuleURL:         notificationPayloadURL,
		notificationPayloadTotalRisk:       fmt.Sprint(totalRisk),
		notificationPayloadPublishDate:     publishDate,
	}

	event := types.Event{
		// The insights Notifications backend expects this field to be
		// an empty object in the received JSON
		Metadata: types.EventMetadata{},
		// The insights Notifications backend expects to receive the
		// payload as a string with all its fields as escaped strings
		Payload: payload,
	}
	notification.Events = append(notification.Events, event)
}

func setupNotificationTypes(storage Storage) error {
	err := getNotificationTypes(storage)
	if err != nil {
		log.Err(err).Msg("Read notification types")
		return &StatusStorageError{}
	}
	return nil
}

func setupNotificationStates(storage Storage) error {
	err := getStates(storage)
	if err != nil {
		log.Err(err).Msg("Read states")
		return &StatusStorageError{}
	}
	return nil
}

// registerMetrics registers metrics using the provided namespace, if any
func registerMetrics(metricsConfig *conf.MetricsConfiguration) {
	if metricsConfig.Namespace == "" {
		return
	}
	log.Info().Str("namespace", metricsConfig.Namespace).Msg("Setting metrics namespace")
	AddMetricsWithNamespaceAndSubsystem(
		metricsConfig.Namespace,
		metricsConfig.Subsystem)
}

func closeStorage(storage Storage) error {
	err := storage.Close()
	if err != nil {
		log.Err(err).Msg(operationFailedMessage)
		return err
	}
	return nil
}

func closeNotifier(notifier producer.Producer) error {
	err := notifier.Close()
	if err != nil {
		log.Err(err).Msg(operationFailedMessage)
		return err
	}
	return nil
}

func pushMetrics(metricsConf *conf.MetricsConfiguration) error {
	if metricsConf.Namespace == "" || metricsConf.GatewayAuthToken == "" {
		log.Debug().Msg("No metrics configuration detected. Metrics will not be pushed")
		return nil
	}
	err := PushCollectedMetrics(metricsConf)
	if err != nil {
		log.Err(err).Msg(metricsPushFailedMessage)
		if metricsConf.RetryAfter == 0 || metricsConf.Retries == 0 {
			return nil
		}
		for i := metricsConf.Retries; i > 0; i-- {
			time.Sleep(metricsConf.RetryAfter)
			log.Info().Msgf("Push metrics. Retrying (%d/%d attempts left)", i, metricsConf.Retries)
			err = PushCollectedMetrics(metricsConf)
			if err == nil {
				log.Info().Msg("Metrics pushed successfully. Terminating notification service successfully.")
				return nil
			}
			log.Err(err).Msg(metricsPushFailedMessage)
		}
		return nil
	}
	log.Info().Msg("Metrics pushed successfully. Terminating notification service successfully.")
	return nil
}

func assertNotificationDestination(config *conf.ConfigStruct) error {
	if !conf.GetKafkaBrokerConfiguration(config).Enabled && !conf.GetServiceLogConfiguration(config).Enabled {
		log.Error().Msg(destinationNotSet)
		return &StatusConfiguration{}
	}
	if conf.GetKafkaBrokerConfiguration(config).Enabled && conf.GetServiceLogConfiguration(config).Enabled {
		log.Error().Msg(onlyOneDestinationAllowed)
		return &StatusConfiguration{}
	}
	return nil
}

// RetrievePreviouslyReportedForEventTarget reads previously reported issues
func (d *Differ) RetrievePreviouslyReportedForEventTarget(cooldown string, target types.EventTarget, clusters []types.ClusterEntry) error {
	log.Info().Msg("Reading previously reported issues for given cluster list...")
	var err error
	timer := TimeOperation("read_last_notified_record_for_cluster_list")
	d.PreviouslyReported, err = d.Storage.ReadLastNotifiedRecordForClusterList(clusters, cooldown, target)
	timer()
	if err != nil {
		ReadReportedErrors.Inc()
		log.Err(err).Msg(operationFailedMessage)
		return &StatusStorageError{}
	}
	log.Info().Int("target", int(target)).Int("retrieved", len(d.PreviouslyReported)).Msg("Done reading previously reported issues still in cool down")
	return nil
}

// loadDisabledRules fetches disabled-rule data from d.AggregatorStorage
// and populates the corresponding maps on the Differ struct. The caller is
// responsible for setting d.AggregatorStorage before calling this method.
func (d *Differ) loadDisabledRules() error {
	clusterDisabled, err := d.AggregatorStorage.ReadClusterRuleToggles()
	if err != nil {
		log.Error().Err(err).Msg("Cannot read cluster rule toggles from the aggregator database")
		return &AggregatorStorageError{}
	}
	d.ClusterDisabledRules = clusterDisabled
	log.Info().Int("disabled_rules", len(clusterDisabled)).Msg("Loaded per-cluster disabled rules from cluster_rule_toggle")

	orgDisabled, err := d.AggregatorStorage.ReadOrgRuleDisables()
	if err != nil {
		log.Error().Err(err).Msg("Cannot read org-wide rule disables from the aggregator database")
		return &AggregatorStorageError{}
	}
	d.OrgDisabledRules = orgDisabled
	log.Info().Int("disabled_rules", len(orgDisabled)).Msg("Loaded org-wide disabled rules from rule_disable")

	// TODO(CCXDEV-17172): temporary, the disabled rules are enforced only for
	// the test org, and for none when the env variable is not set. Only the
	// number of the kept rules is logged, one line per rule is too much for an
	// org with thousands of them
	testOrgID := os.Getenv(disabledRulesTestOrgEnvVariableName)
	for key := range d.ClusterDisabledRules {
		if key.OrgID != testOrgID {
			delete(d.ClusterDisabledRules, key)
		}
	}
	for key := range d.OrgDisabledRules {
		if key.OrgID != testOrgID {
			delete(d.OrgDisabledRules, key)
		}
	}
	log.Info().
		Str("test_org_id", testOrgID).
		Int("cluster_disabled_rules", len(d.ClusterDisabledRules)).
		Int("org_disabled_rules", len(d.OrgDisabledRules)).
		Msg(disabledRulesKeptMessage)

	return nil
}

// fetchDisabledRulesFromAggregatorDB establishes a short-lived connection to the
// aggregator database, loads disabled-rule data via loadDisabledRules, and
// closes the connection immediately. The aggregator DB is not kept open during
// per-cluster processing.
func (d *Differ) fetchDisabledRulesFromAggregatorDB(config *conf.ConfigStruct) error {
	log.Info().Msg(aggregatorDBConnectionMessage)

	aggregatorStorageConfig := conf.GetAggregatorStorageConfiguration(config)
	aggregatorStorage, err := NewStorage(&aggregatorStorageConfig)
	if err != nil {
		log.Error().Err(err).Msg("Cannot connect to the aggregator database")
		return &AggregatorStorageError{}
	}

	d.AggregatorStorage = aggregatorStorage

	if err := d.loadDisabledRules(); err != nil {
		closeErr := closeStorage(aggregatorStorage)
		if closeErr != nil {
			log.Error().Err(closeErr).Msg("Cannot close the aggregator database connection")
		}
		d.AggregatorStorage = nil
		return err
	}

	if err := closeStorage(aggregatorStorage); err != nil {
		log.Error().Err(err).Msg("Cannot close the aggregator database connection")
		d.AggregatorStorage = nil
		return &AggregatorStorageError{}
	}

	d.AggregatorStorage = nil

	log.Info().Msg(aggregatorDBClosedMessage)
	return nil
}

func (d *Differ) start(config *conf.ConfigStruct) error {
	SetServiceStatus(StatusStarting)
	defer SetServiceStatus(StatusInactive)

	log.Info().Msg("Differ started")
	log.Info().Msg(separator)

	metricsConfiguration := conf.GetMetricsConfiguration(config)
	registerMetrics(&metricsConfiguration)

	// Establish and close the aggregator DB connection before any other
	// startup work. This is a blocking operation: if the aggregator DB is
	// unavailable the job fails fast without having consumed any other
	// resources. Skipped entirely when --ignore-disabled-rules is set.
	if d.IgnoreDisabledRules {
		log.Info().Msg(aggregatorDBSkippedMessage)
	} else {
		err := d.fetchDisabledRulesFromAggregatorDB(config)
		if err != nil {
			return err
		}
	}

	log.Info().Msg(separator)
	log.Info().Msg("Getting rule content and impacts from content service")

	SetServiceStatus(StatusFetchingContent)
	dependenciesConfiguration := conf.GetDependenciesConfiguration(config)
	timer := TimeOperation("fetch_content")
	ruleContent, err := fetchAllRulesContent(&dependenciesConfiguration)
	timer()
	if err != nil {
		FetchContentErrors.Inc()
		return &FetchStatusContentError{}
	}

	log.Info().Msg(separator)
	log.Info().Msg("Read cluster list")

	notifConfig := conf.GetNotificationsConfiguration(config)

	setupNotificationURLs(notifConfig)
	if err := setupNotificationStates(d.Storage); err != nil {
		return err
	}
	if err := setupNotificationTypes(d.Storage); err != nil {
		return err
	}
	go PushMetricsInLoop(context.Background(), &metricsConfiguration)

	SetServiceStatus(StatusReadingClusters)

	timer = TimeOperation("read_cluster_list")
	clusters, err := d.Storage.ReadClusterList()
	timer()
	if err != nil {
		ReadClusterListErrors.Inc()
		log.Err(err).Msg(operationFailedMessage)
		return &StatusStorageError{}
	}

	// filter clusters according to allow list and block list
	clusters, statistic := filterClusterList(clusters, conf.GetProcessingConfiguration(config))
	log.Info().
		Int("On input", statistic.Input).
		Int("Allowed", statistic.Allowed).
		Int("Blocked", statistic.Blocked).
		Int("Filtered", statistic.Filtered).
		Msg("Filter cluster list")

	entries := len(clusters)
	if entries == 0 {
		log.Info().Msg("Differ finished")
		return nil
	}
	log.Info().Int(clustersAttribute, entries).Msg("Read cluster list: done")
	log.Info().Msg(separator)

	SetServiceStatus(StatusReadingPreviouslyReported)
	timer = TimeOperation("read_previously_reported")
	err = d.RetrievePreviouslyReportedForEventTarget(d.CoolDown, d.Target, clusters)
	timer()
	if err != nil {
		return err
	}
	log.Info().Msg(separator)
	log.Info().Msg("Checking new issues for all new reports")

	SetServiceStatus(StatusProcessingClusters)
	timer = TimeOperation("process_clusters")
	d.ProcessClusters(config, ruleContent, clusters)
	timer()
	log.Info().Int(clustersAttribute, entries).Msg("Process Clusters Entries: done")
	if err := d.close(); err != nil {
		return err
	}
	log.Info().Msg("Differ finished. Pushing metrics to the configured prometheus gateway.")
	if err := pushMetrics(&metricsConfiguration); err != nil {
		return err
	}
	log.Info().Msg(separator)
	return nil
}

func setupNotificationURLs(config conf.NotificationsConfiguration) {
	notificationEventURLs.ClusterDetails = config.ClusterDetailsURI
	notificationEventURLs.RuleDetails = config.RuleDetailsURI
	notificationEventURLs.InsightsAdvisor = config.InsightsAdvisorURL
}

func errorForTarget(t types.EventTarget) error {
	if t == types.NotificationBackendTarget {
		return &KafkaBrokerError{}
	}
	if t == types.ServiceLogTarget {
		return &ServiceLogError{}
	}
	return nil
}

func (d *Differ) close() (err error) {
	log.Info().Msg(separator)
	if err = closeStorage(d.Storage); err != nil {
		err = &StatusStorageError{}
	}
	log.Info().Msg(separator)
	errNotifier := closeNotifier(d.Notifier)
	if errNotifier != nil {
		return errorForTarget(d.Target)
	}
	log.Info().Msg(separator)
	return
}

// SetupFiltersAndThresholds function setup both techniques that can be used to
// filter messages sent to targets (Notification backend and ServiceLog at this moment):
//  1. filter based on likelihood, impact, severity, and total risk
//  2. filter based on rule type that's identified by tags
func (d *Differ) SetupFiltersAndThresholds(config *conf.ConfigStruct) error {
	kafkaBrokerConfiguration := conf.GetKafkaBrokerConfiguration(config)
	if kafkaBrokerConfiguration.Enabled {
		d.Thresholds = EventThresholds{
			TotalRisk:  kafkaBrokerConfiguration.TotalRiskThreshold,
			Likelihood: kafkaBrokerConfiguration.LikelihoodThreshold,
			Impact:     kafkaBrokerConfiguration.ImpactThreshold,
			Severity:   kafkaBrokerConfiguration.SeverityThreshold,
		}
		if kafkaBrokerConfiguration.EventFilter == "" {
			d.Filter = DefaultEventFilter
		} else {
			d.Filter = kafkaBrokerConfiguration.EventFilter
		}
		// filtering by tags
		d.FilterByTag = kafkaBrokerConfiguration.TagFilterEnabled
		d.TagsSet = kafkaBrokerConfiguration.TagsSet

		// check if tags set is provided via configuration if filtering is enabled
		if d.FilterByTag && d.TagsSet == nil {
			err := &StatusEventFilterError{Msg: configurationProblem}
			log.Err(err).Msg(tagsNotSetMessage)
			return err
		}
		return nil
	}

	serviceLogConfiguration := conf.GetServiceLogConfiguration(config)
	if serviceLogConfiguration.Enabled {
		d.Thresholds = EventThresholds{
			TotalRisk:  serviceLogConfiguration.TotalRiskThreshold,
			Likelihood: serviceLogConfiguration.LikelihoodThreshold,
			Impact:     serviceLogConfiguration.ImpactThreshold,
			Severity:   serviceLogConfiguration.SeverityThreshold,
		}
		if serviceLogConfiguration.EventFilter == "" {
			d.Filter = DefaultEventFilter
		} else {
			d.Filter = serviceLogConfiguration.EventFilter
		}
		// filtering by tags
		d.FilterByTag = serviceLogConfiguration.TagFilterEnabled
		d.TagsSet = serviceLogConfiguration.TagsSet

		// check if tags set is provided via configuration if filtering is enabled
		if d.FilterByTag && d.TagsSet == nil {
			err := &StatusEventFilterError{Msg: configurationProblem}
			log.Err(err).Msg(tagsNotSetMessage)
			return err
		}
		return nil
	}
	return nil
}

// Run function is entry point to the differ
func Run(config conf.ConfigStruct, cliFlags types.CliFlags) int {

	defer logger.CloseZerolog()

	if cliFlags.InstantReports {
		notificationType = types.InstantNotif
	}

	// prepare the storage
	storageConfiguration := conf.GetStorageConfiguration(&config)
	storage, err := NewStorage(&storageConfiguration)
	if err != nil {
		StorageSetupErrors.Inc()
		log.Err(err).Msg(operationFailedMessage)
		return ExitStatusStorageError
	}

	if deleteOperationSpecified(cliFlags) {
		err := PerformCleanupOperation(storage, cliFlags)
		if err != nil {
			return ExitStatusCleanerError
		}
		return ExitStatusOK
	}

	// perform database cleanup on startup if specified on command line
	if cliFlags.CleanupOnStartup {
		err := PerformCleanupOnStartup(storage, cliFlags)
		if err != nil {
			return ExitStatusCleanerError
		}
		// if previous operation is correct, just continue
	}

	d, err := New(&config, storage)
	if err != nil {
		return selectError(err)
	}

	d.IgnoreDisabledRules = cliFlags.IgnoreDisabledRules

	err = d.start(&config)
	return selectError(err)
}

// New constructs new implementation of Differ interface
func New(config *conf.ConfigStruct, storage Storage) (*Differ, error) {
	if err := assertNotificationDestination(config); err != nil {
		return nil, err
	}
	d := Differ{
		Storage:              storage,
		NotificationType:     notificationType,
		PreviouslyReported:   make(types.NotifiedRecordsPerCluster),
		Thresholds:           EventThresholds{},
		ClusterDisabledRules: make(types.ClusterDisabledRules),
		OrgDisabledRules:     make(types.OrgDisabledRules),
	}
	if conf.GetKafkaBrokerConfiguration(config).Enabled {
		d.Target = types.NotificationBackendTarget
		if err := d.SetupKafkaProducer(config); err != nil {
			return nil, err
		}
		d.CoolDown = conf.GetKafkaBrokerConfiguration(config).Cooldown
	} else if conf.GetServiceLogConfiguration(config).Enabled {
		d.Target = types.ServiceLogTarget
		if err := d.setupServiceLogProducer(config); err != nil {
			return nil, err
		}
		d.CoolDown = conf.GetServiceLogConfiguration(config).Cooldown
	}
	err := d.SetupFiltersAndThresholds(config)
	if err != nil {
		return nil, err
	}

	return &d, nil
}

func selectError(err error) int {
	if err == nil {
		return ExitStatusOK
	}

	switch err.(type) {
	case *FetchStatusContentError:
		return ExitStatusFetchContentError
	case *StatusStorageError:
		return ExitStatusStorageError
	case *KafkaBrokerError:
		return ExitStatusKafkaBrokerError
	case *ServiceLogError:
		return ExitStatusServiceLogError
	case *StatusMetricsError:
		return ExitStatusMetricsError
	case *StatusConfiguration:
		return ExitStatusConfiguration
	case *StatusEventFilterError:
		return ExitStatusEventFilterError
	case *AggregatorStorageError:
		return ExitStatusAggregatorStorageError
	}

	return ExitStatusOK
}
