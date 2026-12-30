// Copyright 2022 The Prometheus Authors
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
	"cmp"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/promslog"
	"github.com/prometheus/common/promslog/flag"
	"github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/web"
	webflag "github.com/prometheus/exporter-toolkit/web/kingpinflag"
)

// Device
type Device struct {
	Name   string
	Type   string
	Label  string
	Serial string // Serial number needed for dedublication
}

func (d Device) String() string {
	return d.Name + ";" + d.Type + " (" + d.Label + ")"
}

// SMARTctlManagerCollector implements the Collector interface.
type SMARTctlManagerCollector struct {
	CollectPeriod         string
	CollectPeriodDuration time.Duration
	Devices               []Device

	logger *slog.Logger
	mutex  sync.Mutex
}

const CcissType = "cciss"
const MegaraidType = "megaraid"

// Describe sends the super-set of all possible descriptors of metrics
func (i *SMARTctlManagerCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- metricSmartctlVersion
	ch <- metricDeviceModel
	ch <- metricDeviceCount
	ch <- metricDeviceCapacityBlocks
	ch <- metricDeviceCapacityBytes
	ch <- metricDeviceTotalCapacityBytes
	ch <- metricDeviceBlockSize
	ch <- metricDeviceInterfaceSpeed
	ch <- metricDeviceAttribute
	ch <- metricDevicePowerOnSeconds
	ch <- metricDeviceRotationRate
	ch <- metricDeviceTemperature
	ch <- metricDevicePowerCycleCount
	ch <- metricDevicePercentageUsed
	ch <- metricDeviceAvailableSpare
	ch <- metricDeviceAvailableSpareThreshold
	ch <- metricDeviceCriticalWarning
	ch <- metricDeviceMediaErrors
	ch <- metricDeviceNumErrLogEntries
	ch <- metricDeviceBytesRead
	ch <- metricDeviceBytesWritten
	ch <- metricDeviceSmartStatus
	ch <- metricDeviceExitStatus
	ch <- metricDeviceState
	ch <- metricDeviceStatistics
	ch <- metricDeviceErrorLogCount
	ch <- metricDeviceSelfTestLogCount
	ch <- metricDeviceSelfTestLogErrorCount
	ch <- metricDeviceERCSeconds
	ch <- metricSCSIGrownDefectList
	ch <- metricSCSIUsedEnduranceIndicator
	ch <- metricReadErrorsCorrectedByRereadsRewrites
	ch <- metricReadErrorsCorrectedByEccFast
	ch <- metricReadErrorsCorrectedByEccDelayed
	ch <- metricReadTotalUncorrectedErrors
	ch <- metricWriteErrorsCorrectedByRereadsRewrites
	ch <- metricWriteErrorsCorrectedByEccFast
	ch <- metricWriteErrorsCorrectedByEccDelayed
	ch <- metricWriteTotalUncorrectedErrors
	ch <- metricVerifyErrorsCorrectedByRereadsRewrites
	ch <- metricVerifyErrorsCorrectedByEccFast
	ch <- metricVerifyErrorsCorrectedByEccDelayed
	ch <- metricVerifyTotalUncorrectedErrors
}

// Collect is called by the Prometheus registry when collecting metrics.
func (i *SMARTctlManagerCollector) Collect(ch chan<- prometheus.Metric) {
	info := NewSMARTctlInfo(ch)
	i.mutex.Lock()
	refreshAllDevices(i.logger, i.Devices)
	for _, device := range i.Devices {
		json := readData(i.logger, device)
		if json.Exists() {
			info.SetJSON(json)
			smart := NewSMARTctl(i.logger, json, ch, device)
			smart.Collect()
		}
	}
	ch <- prometheus.MustNewConstMetric(
		metricDeviceCount,
		prometheus.GaugeValue,
		float64(len(i.Devices)),
	)
	info.Collect()
	i.mutex.Unlock()
}

func (i *SMARTctlManagerCollector) RescanForDevices() {
	for {
		time.Sleep(*smartctlRescanInterval)
		i.logger.Info("Rescanning for devices")
		devices := scanDevices(i.logger)
		devices = buildDevicesFromFlag(devices)
		i.mutex.Lock()
		i.Devices = devices
		i.mutex.Unlock()
	}
}

var (
	smartctlPath = kingpin.Flag("smartctl.path",
		"The path to the smartctl binary",
	).Default("/usr/sbin/smartctl").String()
	smartctlInterval = kingpin.Flag("smartctl.interval",
		"The interval between smartctl polls",
	).Default("60s").Duration()
	smartctlRescanInterval = kingpin.Flag("smartctl.rescan",
		"The interval between rescanning for new/disappeared devices. If the interval is smaller than 1s no rescanning takes place. If any devices are configured with smartctl.device also no rescanning takes place.",
	).Default("10m").Duration()
	smartctlScan    = kingpin.Flag("smartctl.scan", "Enable scanning. This is a default if no devices are specified").Default("false").Bool()
	smartctlDevices = kingpin.Flag("smartctl.device",
		"The device to monitor. Device type can be specified after a semicolon, eg. '/dev/bus/0;megaraid,1' (repeatable)",
	).Strings()
	smartctlDeviceExclude = kingpin.Flag(
		"smartctl.device-exclude",
		"Regexp of devices to exclude from automatic scanning. (mutually exclusive to device-include)",
	).Default("").String()
	smartctlDeviceInclude = kingpin.Flag(
		"smartctl.device-include",
		"Regexp of devices to exclude from automatic scanning. (mutually exclusive to device-exclude)",
	).Default("").String()
	smartctlScanDeviceTypes = kingpin.Flag(
		"smartctl.scan-device-type",
		"Device type to use during automatic scan. Special by-id value forces predictable device names. (repeatable)",
	).Strings()
	smartctlFakeData = kingpin.Flag("smartctl.fake-data",
		"The device to monitor (repeatable)",
	).Default("false").Hidden().Bool()
	ccissVolStatusPath = kingpin.Flag("ccissvolstatus.path",
		"The path to the cciss_vol_status binary",
	).Default("/usr/bin/cciss_vol_status").String()
	smartctlPowerModeCheck = kingpin.Flag("smartctl.powermode-check",
		"Whether or not to check powermode before fetching data",
	).Default("standby").String()
)

func deduplicateDevices(logger *slog.Logger, devices []Device) []Device {
	// MegaRaid devices can be displayed as both megaraid and sat at the same time. So we remove duplicates.
	// smartctl_device{device="sdc",interface="sat",...}
	// smartctl_device{device="bus_0_sat+megaraid_2",interface="sat+megaraid,2",...}
	seen := make(map[string]bool)
	result := []Device{}

	// Place megaraid before auto
	slices.SortFunc(devices, func(a, b Device) int { return cmp.Compare(b.Type, a.Type) })
	for _, device := range devices {
		json := readSMARTctlData(logger, device, true)
		device.Serial = json.Get("serial_number").String()
		vendor := getDeviceVendor(json)

		// Skip devices without capacity
		size := uint64(json.Get("user_capacity.bytes").Uint())
		nvmesize := uint64(json.Get("nvme_total_capacity").Uint())
		if size == 0 && nvmesize == 0 {
			continue
		}

		// Skip LSI/AVAGO devices as they are usually just virtual devices for RAID controllers
		virtualDevicesVendor := []string{"LSI", "AVAGO"}
		if slices.Contains(virtualDevicesVendor, vendor) {
			continue
		}

		// Keep ATA, NVMe, and SCSI/SAS disks that expose health data
		if !deviceHasHealthData(json) {
			continue
		}

		if device.Serial == "" {
			result = append(result, device)
			continue
		}
		if !seen[device.Serial] {
			seen[device.Serial] = true
			result = append(result, device)
		} else {
			logger.Debug("Duplicate device found and ignored", "label", device.Label, "serial", device.Serial)
		}
	}
	slices.SortFunc(result, func(a, b Device) int { return cmp.Compare(a.String(), b.String()) })

	// Clear the original slice and copy the deduplicated results back
	devices = devices[:0]
	return append(devices, result...)
}

// scanDevices uses smartctl to gather the list of available devices.
func scanDevices(logger *slog.Logger) []Device {
	filter := newDeviceFilter(*smartctlDeviceExclude, *smartctlDeviceInclude)

	rawDevices := readSMARTctlDevices(logger)

	scanDevices := []Device{}

	for _, d := range rawDevices.Get("devices").Array() {
		logger.Debug("Raw device info", "info", d.String())

		deviceName := d.Get("name").String()
		deviceType := d.Get("type").String()

		// SATA devices are reported as SCSI during scan - fallback to auto scraping
		if deviceType == "scsi" {
			deviceType = "auto"
		}

		deviceLabel := buildDeviceLabel(
			strings.TrimSpace(d.Get("name").String()),
			strings.TrimSpace(d.Get("info_name").String()),
		)

		device := Device{
			Name:  deviceName,
			Type:  deviceType,
			Label: deviceLabel,
		}
		devices := parseIfItIsCcissDevices(logger, device)
		scanDevices = append(scanDevices, devices...)
	}

	scanDeviceResult := []Device{}
	for _, d := range scanDevices {
		if filter.ignored(d.Label) {
			logger.Info("Ignoring device", "name", d.Label)
		} else {
			scanDeviceResult = append(scanDeviceResult, d)
		}
	}

	devices := deduplicateDevices(logger, scanDeviceResult)
	for _, d := range devices {
		logger.Info("Found device", "name", d.Label)
	}
	return devices
}

func buildDevicesFromFlag(devices []Device) []Device {
	// TODO: deduplication?
	for _, device := range *smartctlDevices {
		deviceName, deviceType, _ := strings.Cut(device, ";")
		if deviceType == "" {
			deviceType = "auto"
		}

		devices = append(devices, Device{
			Name:  deviceName,
			Type:  deviceType,
			Label: buildDeviceLabel(deviceName, deviceType),
		})
	}
	return devices
}

func validatePowerMode(mode string) error {
	switch strings.ToLower(mode) {
	case "never", "sleep", "standby", "idle":
		return nil
	default:
		return fmt.Errorf("invalid power mode: %s. Must be one of: never, sleep, standby, idle", mode)
	}
}

func main() {
	metricsPath := kingpin.Flag(
		"web.telemetry-path", "Path under which to expose metrics",
	).Default("/metrics").String()
	toolkitFlags := webflag.AddFlags(kingpin.CommandLine, ":9633")

	promslogConfig := &promslog.Config{}
	flag.AddFlags(kingpin.CommandLine, promslogConfig)
	kingpin.Version(version.Print("smartctl_exporter"))
	kingpin.HelpFlag.Short('h')
	kingpin.Parse()
	logger := promslog.New(promslogConfig)

	if err := validatePowerMode(*smartctlPowerModeCheck); err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	logger.Info("Starting smartctl_exporter", "version", version.Info())
	logger.Info("Build context", "build_context", version.BuildContext())
	var devices []Device

	if len(*smartctlDevices) == 0 {
		*smartctlScan = true
	}

	if *smartctlScan {
		devices = scanDevices(logger)
		logger.Info("Number of devices found", "count", len(devices))
	}

	if len(*smartctlDevices) > 0 {
		logger.Info("Devices specified", "devices", strings.Join(*smartctlDevices, ", "))
		devices = buildDevicesFromFlag(devices)
		logger.Info("Devices filtered", "count", len(devices))
	}

	collector := SMARTctlManagerCollector{
		Devices: devices,
		logger:  logger,
	}

	if *smartctlScan && *smartctlRescanInterval >= 1*time.Second {
		logger.Info("Start background scan process")
		logger.Info("Rescanning for devices every", "rescanInterval", *smartctlRescanInterval)
		go collector.RescanForDevices()
	}

	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(versioncollector.NewCollector("smartctl_exporter"))
	reg.MustRegister(
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewGoCollector(),
	)

	prometheus.WrapRegistererWithPrefix("", reg).MustRegister(&collector)

	http.Handle(*metricsPath, promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	http.Handle("/devices", devicesHandler(&collector))

	if *metricsPath != "/" && *metricsPath != "" {
		landingConfig := web.LandingConfig{
			Name:        "smartctl_exporter",
			Description: "Prometheus Exporter for S.M.A.R.T. devices",
			Version:     version.Info(),
			Links: []web.LandingLinks{
				{
					Address: *metricsPath,
					Text:    "Metrics",
				},
			},
		}
		landingPage, err := web.NewLandingPage(landingConfig)
		if err != nil {
			logger.Error("error creating landing page", "err", err)
			os.Exit(1)
		}
		http.Handle("/", landingPage)
	}

	srv := &http.Server{}
	if err := web.ListenAndServe(srv, toolkitFlags, logger); err != nil {
		logger.Error("error running HTTP server", "err", err)
		os.Exit(1)
	}
}
