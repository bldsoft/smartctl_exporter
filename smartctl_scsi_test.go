// Copyright 2025 The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/tidwall/gjson"
)

func TestCollectSCSIMetricsForRAIDMembers(t *testing.T) {
	want := []*prometheus.Desc{
		metricSCSIGrownDefectList,
		metricReadErrorsCorrectedByRereadsRewrites,
		metricReadErrorsCorrectedByEccFast,
		metricReadErrorsCorrectedByEccDelayed,
		metricReadTotalUncorrectedErrors,
		metricWriteErrorsCorrectedByRereadsRewrites,
		metricWriteErrorsCorrectedByEccFast,
		metricWriteErrorsCorrectedByEccDelayed,
		metricWriteTotalUncorrectedErrors,
		metricDeviceBytesRead,
		metricDeviceBytesWritten,
		metricVerifyErrorsCorrectedByRereadsRewrites,
		metricVerifyErrorsCorrectedByEccFast,
		metricVerifyErrorsCorrectedByEccDelayed,
		metricVerifyTotalUncorrectedErrors,
		metricSCSIUsedEnduranceIndicator,
	}

	tests := []struct {
		name       string
		deviceType string
		protocol   string
		wantSCSI   bool
	}{
		{name: "native SCSI", deviceType: "scsi", protocol: "SCSI", wantSCSI: true},
		{name: "SCSI without protocol", deviceType: "scsi", protocol: "", wantSCSI: true},
		{name: "MegaRAID SCSI", deviceType: "megaraid,0", protocol: "SCSI", wantSCSI: true},
		{name: "cciss SCSI", deviceType: "cciss", protocol: "SCSI", wantSCSI: true},
		{name: "MegaRAID ATA", deviceType: "megaraid,0", protocol: "ATA", wantSCSI: false},
		{name: "SAT MegaRAID ATA", deviceType: "sat+megaraid,0", protocol: "ATA", wantSCSI: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := gjson.Parse(fmt.Sprintf(`{
				"device": {"name": "/dev/sda", "info_name": "/dev/sda", "type": %q, "protocol": %q},
				"scsi_grown_defect_list": 6,
				"scsi_percentage_used_endurance_indicator": 3,
				"scsi_error_counter_log": {
					"read": {
						"errors_corrected_by_rereads_rewrites": 1,
						"errors_corrected_by_eccfast": 2,
						"errors_corrected_by_eccdelayed": 3,
						"total_uncorrected_errors": 4,
						"gigabytes_processed": "42.5"
					},
					"write": {
						"errors_corrected_by_rereads_rewrites": 5,
						"errors_corrected_by_eccfast": 6,
						"errors_corrected_by_eccdelayed": 7,
						"total_uncorrected_errors": 8,
						"gigabytes_processed": "25.5"
					},
					"verify": {
						"errors_corrected_by_rereads_rewrites": 9,
						"errors_corrected_by_eccfast": 10,
						"errors_corrected_by_eccdelayed": 11,
						"total_uncorrected_errors": 12
					}
				}
			}`, test.deviceType, test.protocol))

			ch := make(chan prometheus.Metric, 64)
			logger := slog.New(slog.DiscardHandler)
			smart := NewSMARTctl(logger, data, ch, Device{
				Name:  "/dev/sda",
				Type:  test.deviceType,
				Label: "sda",
			})
			smart.Collect()
			close(ch)

			seen := make(map[*prometheus.Desc]bool)
			for metric := range ch {
				seen[metric.Desc()] = true
			}
			for _, desc := range want {
				if seen[desc] != test.wantSCSI {
					t.Errorf("%s: collected=%v want %v", desc, seen[desc], test.wantSCSI)
				}
			}
		})
	}
}

func TestDescribeIncludesCollectedSCSIMetrics(t *testing.T) {
	descCh := make(chan *prometheus.Desc, 128)
	(&SMARTctlManagerCollector{}).Describe(descCh)
	close(descCh)

	described := make(map[*prometheus.Desc]bool)
	for desc := range descCh {
		described[desc] = true
	}

	data := gjson.Parse(`{
		"device": {"name": "/dev/sda", "info_name": "/dev/sda [cciss_disk_00] [SCSI]", "type": "cciss", "protocol": "SCSI"},
		"scsi_grown_defect_list": 6,
		"scsi_percentage_used_endurance_indicator": 3,
		"scsi_error_counter_log": {
			"read": {
				"errors_corrected_by_rereads_rewrites": 1,
				"errors_corrected_by_eccfast": 2,
				"errors_corrected_by_eccdelayed": 3,
				"total_uncorrected_errors": 4,
				"gigabytes_processed": "42.5"
			},
			"write": {
				"errors_corrected_by_rereads_rewrites": 5,
				"errors_corrected_by_eccfast": 6,
				"errors_corrected_by_eccdelayed": 7,
				"total_uncorrected_errors": 8,
				"gigabytes_processed": "25.5"
			},
			"verify": {
				"errors_corrected_by_rereads_rewrites": 9,
				"errors_corrected_by_eccfast": 10,
				"errors_corrected_by_eccdelayed": 11,
				"total_uncorrected_errors": 12
			}
		}
	}`)

	ch := make(chan prometheus.Metric, 64)
	smart := NewSMARTctl(slog.New(slog.DiscardHandler), data, ch, Device{
		Name:  "/dev/sda",
		Type:  "cciss",
		Label: "sda_cciss_disk_00",
	})
	smart.Collect()
	close(ch)

	for metric := range ch {
		if !described[metric.Desc()] {
			t.Errorf("collected metric %s is missing from Describe()", metric.Desc())
		}
	}
}
