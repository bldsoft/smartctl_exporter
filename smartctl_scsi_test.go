package main

import (
	"fmt"
	"io"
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
					}
				}
			}`, test.deviceType, test.protocol))

			ch := make(chan prometheus.Metric, 64)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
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
