// Copyright 2024 The Prometheus Authors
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
)

func TestBuildDeviceLabel(t *testing.T) {
	tests := []struct {
		deviceName    string
		infoName      string
		expectedLabel string
	}{
		{"/dev/sda", "/dev/sda", "sda"},
		{"/dev/sda", "/dev/sda [SAT]", "sda"},
		{"/dev/nvme0", "/dev/nvme0", "nvme0"},
		{"/dev/bus/0", "/dev/bus/0 [megaraid_disk_01]", "bus_0_megaraid_disk_01"},
		{"/dev/sda", "/dev/sda [megaraid_disk_01] [SAT]", "sda_megaraid_disk_01"},
		{"/dev/sda", "/dev/sda [cciss_disk_01] [SCSI]", "sda_cciss_disk_01"},
		{"/dev/sdb", "/dev/sdb [cciss_disk_00] [SCSI]", "sdb_cciss_disk_00"},
	}

	for _, test := range tests {
		result := buildDeviceLabel(test.deviceName, test.infoName)
		if result != test.expectedLabel {
			t.Errorf("deviceName=%v infoName=%v expected=%v result=%v", test.deviceName, test.infoName, test.expectedLabel, result)
		}
	}
}
