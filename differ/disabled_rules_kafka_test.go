/*
Copyright © 2025, 2026 Red Hat, Inc.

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

package differ_test

// Unit tests for the disabled-rules filtering added to the Kafka processing
// path (CCXDEV-16567). They cover the isRuleDisabled helper directly and its
// use as the first check inside produceEntriesToKafka, so that a rule the
// customer has disabled never reaches the total risk filter or ShouldNotify.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	utypes "github.com/RedHatInsights/insights-results-types"

	"github.com/RedHatInsights/ccx-notification-service/differ"
	"github.com/RedHatInsights/ccx-notification-service/tests/mocks"
	"github.com/RedHatInsights/ccx-notification-service/types"
)

const (
	// disabledRulesTestModule is the fully qualified component as it appears in
	// the report JSON.
	disabledRulesTestModule types.ModuleName = "ccx_rules_ocp.external.rules.test_rule.report"

	// disabledRulesTestRuleName is the plain rule name the rule content is
	// keyed by.
	disabledRulesTestRuleName types.RuleName = "test_rule"

	// disabledRulesTestToggleRuleID and disabledRulesTestAckRuleID are the
	// rule_id values the aggregator stores for test_rule: the component as it
	// is in cluster_rule_toggle, without ".report" in rule_disable.
	disabledRulesTestToggleRuleID types.RuleID = "ccx_rules_ocp.external.rules.test_rule.report"
	disabledRulesTestAckRuleID    types.RuleID = "ccx_rules_ocp.external.rules.test_rule"

	// disabledRulesTestOrgID is the organization of the cluster returned by
	// disabledRulesTestClusterEntry.
	disabledRulesTestOrgID = "1"

	criticalImpactErrorKey  types.ErrorKey = "TEST_RULE_CRITICAL_IMPACT"
	importantImpactErrorKey types.ErrorKey = "TEST_RULE_IMPORTANT_IMPACT"

	criticalRuleDescription  = "critical rule description"
	importantRuleDescription = "important rule description"

	// shouldNotifyLogMessage is logged by ShouldNotify when a rule reaches the
	// cooldown check and is deemed notifiable. Its absence proves a rule was
	// skipped before ShouldNotify.
	shouldNotifyLogMessage = "Should notify user"
)

// disabledRulesTestClusterEntry returns a cluster in org 1 used across the
// Kafka disabled-rules tests.
func disabledRulesTestClusterEntry() types.ClusterEntry {
	return types.ClusterEntry{
		OrgID:         1,
		AccountNumber: 1,
		ClusterName:   "5d5892d4-2g85-4ccf-02bg-548dfc9767aa",
		UpdatedAt:     types.Timestamp(testTimestamp),
	}
}

// disabledRulesTestRuleContent returns rule content for test_rule with a
// critical (total risk 4) and an important (total risk 3) error key.
func disabledRulesTestRuleContent() types.RulesMap {
	return types.RulesMap{
		string(disabledRulesTestRuleName): {
			ErrorKeys: map[string]utypes.RuleErrorKeyContent{
				string(criticalImpactErrorKey): {
					Metadata: utypes.ErrorKeyMetadata{
						Description: criticalRuleDescription,
						Impact:      utypes.Impact{Name: "critical_impact", Impact: 4},
						Likelihood:  4,
					},
				},
				string(importantImpactErrorKey): {
					Metadata: utypes.ErrorKeyMetadata{
						Description: importantRuleDescription,
						Impact:      utypes.Impact{Name: "important_impact", Impact: 4},
						Likelihood:  2,
					},
				},
			},
		},
	}
}

// disabledRulesTestReportItem builds a single report item for test_rule with
// the given error key, mirroring how the report JSON encodes component and key.
func disabledRulesTestReportItem(errorKey types.ErrorKey) *types.EvaluatedReportItem {
	return &types.EvaluatedReportItem{
		ReportItem: types.ReportItem{
			Type:     "rule",
			Module:   disabledRulesTestModule,
			ErrorKey: errorKey,
		},
	}
}

// newDisabledRulesStorageMock returns a Storage mock that accepts any
// WriteNotificationRecordForCluster call (used to record the per-cluster state).
func newDisabledRulesStorageMock() *mocks.Storage {
	storage := &mocks.Storage{}
	storage.On("WriteNotificationRecordForCluster",
		mock.AnythingOfType("types.ClusterEntry"),
		mock.AnythingOfType("types.NotificationTypeID"),
		mock.AnythingOfType("types.StateID"),
		mock.AnythingOfType("types.ClusterReport"),
		mock.AnythingOfType("types.Timestamp"),
		mock.AnythingOfType("string"),
		mock.AnythingOfType("types.EventTarget")).Return(nil)
	return storage
}

// setupDisabledRulesLogCapture redirects zerolog to an in-memory buffer at
// debug level and restores the default level when the test finishes.
func setupDisabledRulesLogCapture(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := new(bytes.Buffer)
	log.Logger = zerolog.New(buf).Level(zerolog.DebugLevel)
	zerolog.SetGlobalLevel(zerolog.DebugLevel)
	t.Cleanup(func() { zerolog.SetGlobalLevel(zerolog.WarnLevel) })
	return buf
}

// TestIsRuleDisabled verifies that isRuleDisabled consults both the per-cluster
// (cluster_rule_toggle) and org-wide (rule_disable) maps and matches exactly on
// every component of the composite keys. Any rule_id form other than the one
// the aggregator stores must not disable the rule.
func TestIsRuleDisabled(t *testing.T) {
	cluster := disabledRulesTestClusterEntry()
	errorKey := criticalImpactErrorKey

	clusterKey := types.ClusterRuleKey{
		OrgID:     disabledRulesTestOrgID,
		ClusterID: cluster.ClusterName,
		RuleID:    disabledRulesTestToggleRuleID,
		ErrorKey:  errorKey,
	}
	orgKey := types.OrgRuleKey{
		OrgID:    disabledRulesTestOrgID,
		RuleID:   disabledRulesTestAckRuleID,
		ErrorKey: errorKey,
	}

	testCases := []struct {
		name     string
		cluster  types.ClusterDisabledRules
		org      types.OrgDisabledRules
		expected bool
	}{
		{
			name:     "rule disabled at cluster level",
			cluster:  types.ClusterDisabledRules{clusterKey: {}},
			expected: true,
		},
		{
			name:     "rule disabled at org level",
			org:      types.OrgDisabledRules{orgKey: {}},
			expected: true,
		},
		{
			name:     "rule not disabled in either map",
			expected: false,
		},
		{
			name: "cluster map entry has a different error key",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: disabledRulesTestToggleRuleID, ErrorKey: "OTHER_ERROR_KEY"}: {},
			},
			expected: false,
		},
		{
			name: "cluster map entry has a different rule id",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: "ccx_rules_ocp.external.rules.other_rule.report", ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "cluster map entry is for a different cluster",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: "other-cluster", RuleID: disabledRulesTestToggleRuleID, ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "org map entry has a different error key",
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: disabledRulesTestAckRuleID, ErrorKey: "OTHER_ERROR_KEY"}: {},
			},
			expected: false,
		},
		{
			name: "org map entry is for a different org",
			org: types.OrgDisabledRules{
				{OrgID: "999", RuleID: disabledRulesTestAckRuleID, ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			// the format the previous implementation wrongly assumed
			name: "cluster map entry keyed by the plain rule name",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: types.RuleID(disabledRulesTestRuleName), ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "cluster map entry keyed by the module without .report",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: disabledRulesTestAckRuleID, ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "org map entry keyed by the plain rule name",
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: types.RuleID(disabledRulesTestRuleName), ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "org map entry keyed by the module with .report",
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: disabledRulesTestToggleRuleID, ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			// the cluster moved from org 999 to org 1, the old toggle row
			// keeps the previous org_id
			name: "cluster map entry toggled by a previous owner of the cluster",
			cluster: types.ClusterDisabledRules{
				{OrgID: "999", ClusterID: cluster.ClusterName, RuleID: disabledRulesTestToggleRuleID, ErrorKey: errorKey}: {},
			},
			expected: false,
		},
		{
			name: "map entries for a rule with the same plain name in another namespace",
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: "ccx_rules_ocp.internal.rules.test_rule.report", ErrorKey: errorKey}: {},
			},
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: "ccx_rules_ocp.internal.rules.test_rule", ErrorKey: errorKey}: {},
			},
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			d := differ.Differ{
				ClusterDisabledRules: tc.cluster,
				OrgDisabledRules:     tc.org,
			}
			result := differ.IsRuleDisabled(&d, cluster, disabledRulesTestModule, errorKey)
			assert.Equal(t, tc.expected, result)
		})
	}
}

// TestIsRuleDisabledTrimsOnlyTrailingReportSuffix verifies the keys derived
// from a module without the ".report" suffix and from a module containing
// "report" elsewhere.
func TestIsRuleDisabledTrimsOnlyTrailingReportSuffix(t *testing.T) {
	cluster := disabledRulesTestClusterEntry()
	errorKey := criticalImpactErrorKey

	const (
		// no ".report" suffix, so trimming leaves it unchanged
		suffixlessModule types.ModuleName = "ccx_rules_ocp.external.rules.suffixless_rule"
		// "report" in the rule name must survive the trimming
		reportInNameModule types.ModuleName = "ccx_rules_ocp.external.rules.report_check.report"
	)

	testCases := []struct {
		name    string
		module  types.ModuleName
		cluster types.ClusterDisabledRules
		org     types.OrgDisabledRules
	}{
		{
			name:   "per-cluster key of a module without .report is the module as it is",
			module: suffixlessModule,
			cluster: types.ClusterDisabledRules{
				{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: types.RuleID(suffixlessModule), ErrorKey: errorKey}: {},
			},
		},
		{
			name:   "org-wide key of a module without .report is the module as it is",
			module: suffixlessModule,
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: types.RuleID(suffixlessModule), ErrorKey: errorKey}: {},
			},
		},
		{
			name:   "org-wide key strips only the trailing .report",
			module: reportInNameModule,
			org: types.OrgDisabledRules{
				{OrgID: disabledRulesTestOrgID, RuleID: "ccx_rules_ocp.external.rules.report_check", ErrorKey: errorKey}: {},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			d := differ.Differ{
				ClusterDisabledRules: tc.cluster,
				OrgDisabledRules:     tc.org,
			}
			assert.True(t, differ.IsRuleDisabled(&d, cluster, tc.module, errorKey))
		})
	}
}

// TestProduceEntriesToKafkaSkipsClusterDisabledRule verifies that a rule
// disabled for the cluster (cluster_rule_toggle) is skipped before the total
// risk filter and ShouldNotify, so no notification event is produced even
// though the rule has a total risk above the threshold and no cooldown record
// exists (which would otherwise notify).
func TestProduceEntriesToKafkaSkipsClusterDisabledRule(t *testing.T) {
	buf := setupDisabledRulesLogCapture(t)
	cluster := disabledRulesTestClusterEntry()

	storage := newDisabledRulesStorageMock()
	producerMock := &mocks.Producer{}
	producerMock.Test(t)

	d := differ.Differ{
		Storage:  storage,
		Notifier: producerMock,
		Filter:   differ.DefaultEventFilter,
		Thresholds: differ.EventThresholds{
			TotalRisk: differ.DefaultTotalRiskThreshold,
		},
		ClusterDisabledRules: types.ClusterDisabledRules{
			{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: disabledRulesTestToggleRuleID, ErrorKey: criticalImpactErrorKey}: {},
		},
	}

	reportItems := types.ReportContent{disabledRulesTestReportItem(criticalImpactErrorKey)}

	notified, err := differ.ProduceEntriesToKafka(&d, cluster, disabledRulesTestRuleContent(), reportItems, "{}")

	assert.NoError(t, err)
	assert.Equal(t, 0, notified, "a cluster-disabled rule must not produce any notification event")

	executionLog := buf.String()
	assert.Contains(t, executionLog, differ.DisabledRuleSkippedMessage)
	// The disabled rule must never reach the total risk filter or ShouldNotify.
	assert.NotContains(t, executionLog, shouldNotifyLogMessage, "disabled rule must not reach ShouldNotify")
	assert.NotContains(t, executionLog, differ.ReportWithHighImpactMessage, "disabled rule must not reach the notify path")
	producerMock.AssertNotCalled(t, "ProduceMessage", mock.Anything)
}

// TestProduceEntriesToKafkaSkipsOrgDisabledRule verifies that a rule acked
// org-wide (rule_disable) is skipped in produceEntriesToKafka, producing no
// notification event.
func TestProduceEntriesToKafkaSkipsOrgDisabledRule(t *testing.T) {
	buf := setupDisabledRulesLogCapture(t)
	cluster := disabledRulesTestClusterEntry()

	storage := newDisabledRulesStorageMock()
	producerMock := &mocks.Producer{}
	producerMock.Test(t)

	d := differ.Differ{
		Storage:  storage,
		Notifier: producerMock,
		Filter:   differ.DefaultEventFilter,
		Thresholds: differ.EventThresholds{
			TotalRisk: differ.DefaultTotalRiskThreshold,
		},
		OrgDisabledRules: types.OrgDisabledRules{
			{OrgID: disabledRulesTestOrgID, RuleID: disabledRulesTestAckRuleID, ErrorKey: criticalImpactErrorKey}: {},
		},
	}

	reportItems := types.ReportContent{disabledRulesTestReportItem(criticalImpactErrorKey)}

	notified, err := differ.ProduceEntriesToKafka(&d, cluster, disabledRulesTestRuleContent(), reportItems, "{}")

	assert.NoError(t, err)
	assert.Equal(t, 0, notified, "an org-disabled rule must not produce any notification event")

	executionLog := buf.String()
	assert.Contains(t, executionLog, differ.DisabledRuleSkippedMessage)
	producerMock.AssertNotCalled(t, "ProduceMessage", mock.Anything)
}

// TestProduceEntriesToKafkaNotifiesRuleNotDisabled verifies that a rule absent
// from both disabled-rule maps proceeds through the total risk filter and is
// notified.
func TestProduceEntriesToKafkaNotifiesRuleNotDisabled(t *testing.T) {
	buf := setupDisabledRulesLogCapture(t)
	cluster := disabledRulesTestClusterEntry()

	storage := newDisabledRulesStorageMock()
	producerMock := &mocks.Producer{}
	producerMock.On("ProduceMessage", mock.AnythingOfType("types.ProducerMessage")).
		Return(int32(0), int64(1), nil)

	// ClusterDisabledRules and OrgDisabledRules are left nil: no rule is disabled.
	d := differ.Differ{
		Storage:  storage,
		Notifier: producerMock,
		Filter:   differ.DefaultEventFilter,
		Thresholds: differ.EventThresholds{
			TotalRisk: differ.DefaultTotalRiskThreshold,
		},
	}

	reportItems := types.ReportContent{disabledRulesTestReportItem(criticalImpactErrorKey)}

	notified, err := differ.ProduceEntriesToKafka(&d, cluster, disabledRulesTestRuleContent(), reportItems, "{}")

	assert.NoError(t, err)
	assert.Equal(t, 1, notified, "a rule that is not disabled must be notified")

	executionLog := buf.String()
	assert.NotContains(t, executionLog, differ.DisabledRuleSkippedMessage, "an enabled rule must not be reported as disabled")
	assert.Contains(t, executionLog, differ.ReportWithHighImpactMessage)
	producerMock.AssertCalled(t, "ProduceMessage", mock.AnythingOfType("types.ProducerMessage"))
}

// testOrgDecisionLogCase is a case of the temporary test org decision logging
// tests (CCXDEV-17172), shared by the Kafka and the Service Log paths. The
// report of every case hits the critical and the important error keys of
// test_rule.
type testOrgDecisionLogCase struct {
	name string
	// orgID is the organization of the cluster, the test org is "1"
	orgID types.OrgID
	// previouslyNotified are the error keys of test_rule in the last "sent"
	// record, which are the ones held back by the cooldown
	previouslyNotified []types.ErrorKey
	expectedNotified   int
	// expectedRulesInCooldown is the list logged in the single cooldown line,
	// nil when no such line may be logged
	expectedRulesInCooldown []string
	expectNotifiedLog       bool
}

// testOrgDecisionLogCases returns the cases shared by the Kafka and the Service
// Log decision logging tests.
func testOrgDecisionLogCases() []testOrgDecisionLogCase {
	return []testOrgDecisionLogCase{
		{
			name:                    "test org cluster with one rule in cooldown and one notified",
			orgID:                   1,
			previouslyNotified:      []types.ErrorKey{criticalImpactErrorKey},
			expectedNotified:        1,
			expectedRulesInCooldown: []string{"test_rule|TEST_RULE_CRITICAL_IMPACT"},
			expectNotifiedLog:       true,
		},
		{
			name:               "test org cluster with every rule in cooldown",
			orgID:              1,
			previouslyNotified: []types.ErrorKey{criticalImpactErrorKey, importantImpactErrorKey},
			expectedNotified:   0,
			expectedRulesInCooldown: []string{
				"test_rule|TEST_RULE_CRITICAL_IMPACT",
				"test_rule|TEST_RULE_IMPORTANT_IMPACT",
			},
			expectNotifiedLog: false,
		},
		{
			name:               "test org cluster with no rule in cooldown",
			orgID:              1,
			previouslyNotified: nil,
			expectedNotified:   2,
			expectNotifiedLog:  true,
		},
		{
			name:               "other org cluster",
			orgID:              2,
			previouslyNotified: []types.ErrorKey{criticalImpactErrorKey},
			expectedNotified:   1,
			expectNotifiedLog:  false,
		},
	}
}

// previouslyNotifiedRecords returns the last "sent" record of the cluster with
// the given error keys of test_rule, or no record at all when there are none.
func previouslyNotifiedRecords(t *testing.T, cluster types.ClusterEntry, errorKeys []types.ErrorKey) types.NotifiedRecordsPerCluster {
	t.Helper()
	if len(errorKeys) == 0 {
		return types.NotifiedRecordsPerCluster{}
	}
	ruleHits := make([]map[string]string, 0, len(errorKeys))
	for _, errorKey := range errorKeys {
		ruleHits = append(ruleHits, map[string]string{
			"component": string(disabledRulesTestModule),
			"type":      "rule",
			"key":       string(errorKey),
		})
	}
	report, err := json.Marshal(map[string]any{"reports": ruleHits})
	assert.NoError(t, err)
	return types.NotifiedRecordsPerCluster{
		{OrgID: cluster.OrgID, ClusterName: cluster.ClusterName}: {
			OrgID:       cluster.OrgID,
			ClusterName: cluster.ClusterName,
			Report:      types.ClusterReport(report),
		},
	}
}

// assertTestOrgDecisionLogs checks that the rules held back by the cooldown are
// logged in a single line listing all of them, or not at all, and that the
// notification decision is logged or not as expected.
func assertTestOrgDecisionLogs(t *testing.T, executionLog string, tc testOrgDecisionLogCase) {
	t.Helper()
	if tc.expectedRulesInCooldown == nil {
		assert.NotContains(t, executionLog, differ.RulesInCooldownMessage)
	} else {
		assert.Equal(t, 1, strings.Count(executionLog, differ.RulesInCooldownMessage),
			"the rules in cooldown of the test org's cluster must be logged in a single line")
		expectedList, err := json.Marshal(tc.expectedRulesInCooldown)
		assert.NoError(t, err)
		assert.Contains(t, executionLog, `"rules in cooldown":`+string(expectedList),
			"the cooldown line must list every rule held back by the cooldown")
	}
	assert.Equal(t, tc.expectNotifiedLog, strings.Contains(executionLog, differ.RuleNotifiedMessage),
		"unexpected presence or absence of the notification decision log")
}

// TestProduceEntriesToKafkaLogsCooldownAndNotifyForTestOrg verifies the
// temporary test org logs (CCXDEV-17172): for a test org cluster, the rule hits
// held back by the cooldown are logged in one line per cluster and every rule
// hit selected for notification in its own line, both at info level, and
// neither is logged for another organization.
func TestProduceEntriesToKafkaLogsCooldownAndNotifyForTestOrg(t *testing.T) {
	t.Setenv(differ.DisabledRulesTestOrgEnvVariableName, "1")

	for _, tc := range testOrgDecisionLogCases() {
		t.Run(tc.name, func(t *testing.T) {
			buf := setupDisabledRulesLogCapture(t)
			cluster := disabledRulesTestClusterEntry()
			cluster.OrgID = tc.orgID

			producerMock := &mocks.Producer{}
			producerMock.On("ProduceMessage", mock.AnythingOfType("types.ProducerMessage")).
				Return(int32(0), int64(1), nil)

			d := differ.Differ{
				Storage:  newDisabledRulesStorageMock(),
				Notifier: producerMock,
				Filter:   differ.DefaultEventFilter,
				Thresholds: differ.EventThresholds{
					TotalRisk: differ.DefaultTotalRiskThreshold,
				},
				PreviouslyReported: previouslyNotifiedRecords(t, cluster, tc.previouslyNotified),
			}

			reportItems := types.ReportContent{
				disabledRulesTestReportItem(criticalImpactErrorKey),
				disabledRulesTestReportItem(importantImpactErrorKey),
			}

			notified, err := differ.ProduceEntriesToKafka(&d, cluster, disabledRulesTestRuleContent(), reportItems, "{}")

			assert.NoError(t, err)
			assert.Equal(t, tc.expectedNotified, notified)
			assertTestOrgDecisionLogs(t, buf.String(), tc)
		})
	}
}

// TestProduceEntriesToKafkaSkipsOnlyDisabledRuleAmongMany verifies that when a
// report has several rules and only one is disabled, the disabled rule is
// skipped while the others are still notified. Mirrors the BDD scenario "only
// the re-enabled rule is notified when other rules are in cooldown".
func TestProduceEntriesToKafkaSkipsOnlyDisabledRuleAmongMany(t *testing.T) {
	buf := setupDisabledRulesLogCapture(t)
	cluster := disabledRulesTestClusterEntry()

	storage := newDisabledRulesStorageMock()

	var capturedMessage types.ProducerMessage
	producerMock := &mocks.Producer{}
	producerMock.On("ProduceMessage", mock.AnythingOfType("types.ProducerMessage")).
		Run(func(args mock.Arguments) {
			capturedMessage = args.Get(0).(types.ProducerMessage)
		}).
		Return(int32(0), int64(1), nil)

	d := differ.Differ{
		Storage:  storage,
		Notifier: producerMock,
		Filter:   differ.DefaultEventFilter,
		Thresholds: differ.EventThresholds{
			TotalRisk: differ.DefaultTotalRiskThreshold,
		},
		ClusterDisabledRules: types.ClusterDisabledRules{
			{OrgID: disabledRulesTestOrgID, ClusterID: cluster.ClusterName, RuleID: disabledRulesTestToggleRuleID, ErrorKey: criticalImpactErrorKey}: {},
		},
	}

	reportItems := types.ReportContent{
		disabledRulesTestReportItem(criticalImpactErrorKey),
		disabledRulesTestReportItem(importantImpactErrorKey),
	}

	notified, err := differ.ProduceEntriesToKafka(&d, cluster, disabledRulesTestRuleContent(), reportItems, "{}")

	assert.NoError(t, err)
	assert.Equal(t, 1, notified, "only the rule that is not disabled must be notified")
	assert.Contains(t, buf.String(), differ.DisabledRuleSkippedMessage)

	var message types.NotificationMessage
	err = json.Unmarshal(capturedMessage, &message)
	assert.NoError(t, err)
	assert.Len(t, message.Events, 1, "notification must contain exactly one event")
	assert.Equal(t, importantRuleDescription, message.Events[0].Payload["rule_description"],
		"the only notified rule must be the important (not disabled) rule")
	assert.Equal(t, "3", message.Events[0].Payload["total_risk"],
		"the important rule has total risk 3")
}
