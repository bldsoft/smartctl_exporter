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
	"testing"

	"github.com/tidwall/gjson"
)

func TestDeviceHasHealthData(t *testing.T) {
	tests := []struct {
		name string
		json string
		want bool
	}{
		{
			name: "ata attributes",
			json: `{"ata_smart_attributes":{"table":[]}}`,
			want: true,
		},
		{
			name: "nvme health log",
			json: `{"nvme_smart_health_information_log":{"critical_warning":0}}`,
			want: true,
		},
		{
			name: "scsi smart status",
			json: `{"smart_status":{"passed":true}}`,
			want: true,
		},
		{
			name: "scsi grown defect list",
			json: `{"scsi_grown_defect_list":6}`,
			want: true,
		},
		{
			name: "scsi error counter log",
			json: `{"scsi_error_counter_log":{"read":{"errors_corrected_by_rereads_rewrites":0}}}`,
			want: true,
		},
		{
			name: "sas disk without ata attributes",
			json: `{"scsi_vendor":"HP","scsi_model_name":"EH0146FCBVB","user_capacity":{"bytes":146815737856},"smart_status":{"passed":true},"scsi_grown_defect_list":6}`,
			want: true,
		},
		{
			name: "logical volume without health data",
			json: `{"scsi_vendor":"HP","scsi_model_name":"LOGICAL VOLUME","user_capacity":{"bytes":1000}}`,
			want: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := deviceHasHealthData(gjson.Parse(test.json))
			if got != test.want {
				t.Fatalf("deviceHasHealthData()=%v want %v", got, test.want)
			}
		})
	}
}
