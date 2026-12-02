package adb

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"
)

// The kernel may expose a list such as "C [PD] PD_PPS". Only the bracketed
// entry is active. real_type, when readable, is already a single value.
const chargingProtocolCommand = `cat /sys/class/qcom-battery/real_type /sys/class/power_supply/usb/real_type /sys/class/power_supply/usb/usb_type 2>/dev/null; true`

const miChargeLogCommand = `date +%s; logcat -d -t 800 -v epoch -s IMiChargeUtils:I`

// The same sticky broadcast drives HyperOS's charging indicator. Filter on
// Android so only the current extras, rather than the history, reach EZ.
const miChargeStatusCommand = `dumpsys activity broadcasts | awk '
/^[[:space:]]*\* Sticky action / {
	charging = ($0 ~ /miui[.]intent[.]action[.]ACTION_QUICK_CHARGE_TYPE:[[:space:]]*$/)
}
charging && /extras:.*miui[.]intent[.]extra[.]quick_charge_type=/ { print; exit }
'`

type batteryChargingReading struct {
	status           int
	supply           uint8
	current, voltage float64
}

func parseBatteryCharging(batteryDump string) batteryChargingReading {
	var reading batteryChargingReading
	for _, line := range strings.Split(batteryDump, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "status":
			reading.status, _ = strconv.Atoi(value)
		case "AC powered":
			if value == "true" {
				reading.supply |= 1
			}
		case "USB powered":
			if value == "true" {
				reading.supply |= 2
			}
		case "Wireless powered":
			if value == "true" {
				reading.supply |= 4
			}
		case "Dock powered":
			if value == "true" {
				reading.supply |= 8
			}
		case "Max charging current":
			reading.current, _ = strconv.ParseFloat(value, 64)
		case "Max charging voltage":
			reading.voltage, _ = strconv.ParseFloat(value, 64)
		}
	}
	return reading
}

func (m *Manager) updateCharging(ctx context.Context, d *Device, c *cachedSpec, dump string, now time.Time) {
	reading := parseBatteryCharging(dump)
	// Some phones report FULL or NOT_CHARGING during a short top-off pause.
	// Retain the known tier for up to three battery refresh intervals while
	// the same power source is present and the reported level is below 100%.
	if (reading.status == 4 || reading.status == 5) &&
		reading.supply != 0 && reading.supply == c.chargingSupply &&
		c.battery > 0 && c.battery < 100 && (c.charging == "fast" || c.charging == "slow") {
		if c.chargingPausedAt.IsZero() {
			c.chargingPausedAt = now
		}
		if now.Sub(c.chargingPausedAt) < 3*batteryTTL {
			return
		}
	}
	c.chargingPausedAt = time.Time{}
	c.chargingSupply = reading.supply
	c.charging, c.chargingWatts = m.readCharging(ctx, d, reading)
}

func (m *Manager) readCharging(ctx context.Context, d *Device, reading batteryChargingReading) (string, int) {
	if reading.status == 0 {
		return "", 0
	}
	if reading.status != 2 {
		return "none", 0
	}

	query, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	brand := strings.ToLower(d.Manufacturer + " " + d.Marketname + " " + d.Name)
	isXiaomi := strings.Contains(brand, "xiaomi") || strings.Contains(brand, "redmi") || strings.Contains(brand, "poco")
	// The battery update can arrive before the replacement Xiaomi broadcast
	// on a USB swap. Use the current 5 W or lower input limit in that window.
	basicInput := reading.current > 0 && reading.voltage > 0 && reading.current*reading.voltage <= 5e12
	if isXiaomi && !basicInput {
		if state, err := m.Shell(query, d.Serial, miChargeStatusCommand); err == nil {
			if charging, watts := parseMiChargeStatus(state); charging != "" {
				return charging, watts
			}
		}
	}
	protocols, _ := m.Shell(query, d.Serial, chargingProtocolCommand)
	if isXiaomi && !basicInput {
		if log, err := m.Shell(query, d.Serial, miChargeLogCommand); err == nil {
			if protocol, watts := parseMiChargeLog(log); fastChargingProtocol(protocol) {
				return "fast", watts
			}
		}
	}
	for _, protocol := range strings.Split(protocols, "\n") {
		if fastChargingProtocol(protocol) {
			return "fast", 0
		}
	}
	return "slow", 0
}

func parseMiChargeStatus(output string) (string, int) {
	_, fields, found := strings.Cut(output, "Bundle[{")
	if !found {
		return "", 0
	}
	fields, _, _ = strings.Cut(fields, "}]")
	chargeType, watts := -1, 0
	for _, field := range strings.Split(fields, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			continue
		}
		switch key {
		case "miui.intent.extra.quick_charge_type":
			chargeType = n
		case "miui.intent.extra.POWER_MAX":
			if n > 0 {
				watts = n
			}
		}
	}
	if chargeType == 0 {
		return "slow", 0
	}
	if chargeType > 0 {
		return "fast", watts
	}
	return "", 0
}

func fastChargingProtocol(protocol string) bool {
	if _, active, ok := strings.Cut(protocol, "["); ok {
		var closed bool
		protocol, _, closed = strings.Cut(active, "]")
		if !closed {
			return false
		}
	}
	switch strings.ToUpper(strings.TrimSpace(protocol)) {
	case "PD", "USB_PD", "PD_PPS", "USB_PD_PPS", "PD_SPR_AVS", "PD_EPR_AVS",
		"HVDCP", "HVDCP_3", "HVDCP_3P5", "USB_HVDCP", "USB_HVDCP_3", "USB_HVDCP_3P5",
		"AFC", "FCP", "SCP", "UFCS",
		"VOOC", "SVOOC", "SUPERVOOC", "FLASHCHARGE":
		return true
	}
	return false
}

func parseMiChargeLog(output string) (string, int) {
	clock, lines, _ := strings.Cut(output, "\n")
	now, err := strconv.ParseInt(strings.TrimSpace(clock), 10, 64)
	if err != nil {
		return "", 0
	}
	var protocol string
	var watts int
	var protocolAt, wattsAt float64
	for _, line := range strings.Split(lines, "\n") {
		stamp, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		at, err := strconv.ParseFloat(stamp, 64)
		age := float64(now) - at
		if err != nil || age < -2 || age > batteryTTL.Seconds() {
			continue
		}
		if _, value, ok := strings.Cut(line, "method:getBatteryChargeType,value:"); ok {
			protocol, protocolAt = strings.TrimSpace(value), at
		}
		if _, value, ok := strings.Cut(line, "method:getChargingPowerMax,value:"); ok {
			watts, _ = strconv.Atoi(strings.TrimSpace(value))
			wattsAt = at
		}
	}
	if watts < 1 || math.Abs(protocolAt-wattsAt) > 3 {
		watts = 0
	}
	return protocol, watts
}
