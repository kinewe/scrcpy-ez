package adb

import (
	"context"
	"testing"
	"time"
)

func TestChargingEvidence(t *testing.T) {
	const fastDump = "status: 2\nMax charging current: 3250000\nMax charging voltage: 18780000"
	const usbDump = "status: 2\nMax charging current: 500000\nMax charging voltage: 5000000"
	const protocolLog = "1000\n999.2 I IMiChargeUtils: getIMiChargeStringValue method:getBatteryChargeType,value:PD_PPS\n"
	const powerLog = "999.3 I IMiChargeUtils: getIMiChargeStringValue method:getChargingPowerMax,value:67\n"
	const broadcastFast = "extras: Bundle[{miui.intent.extra.quick_charge_type=4, miui.intent.extra.CAR_CHARGE=-1, miui.intent.extra.POWER_MAX=67}]"
	const broadcastSlow = "extras: Bundle[{miui.intent.extra.quick_charge_type=0, miui.intent.extra.POWER_MAX=0}]"
	const broadcastFastWithoutWatts = "extras: Bundle[{miui.intent.extra.POWER_MAX=-1, miui.intent.extra.quick_charge_type=1}]"
	for _, tc := range []struct {
		name, dump, state, sysfs, log, want string
		watts                               int
		reads                               int
	}{
		{"Xiaomi fast without recent logs", fastDump, broadcastFast, "", "", "fast", 67, 1},
		{"Xiaomi fast without wattage", fastDump, broadcastFastWithoutWatts, "", "", "fast", 0, 1},
		{"current slow beats older fast log", fastDump, broadcastSlow, "", protocolLog + powerLog, "slow", 0, 1},
		{"Xiaomi log fallback", fastDump, "", "", protocolLog + powerLog, "fast", 67, 3},
		{"Xiaomi log without power", fastDump, "", "", protocolLog, "fast", 0, 3},
		{"old wattage", fastDump, "", "", protocolLog + "991 I IMiChargeUtils: method:getChargingPowerMax,value:67\n", "fast", 0, 3},
		{"old protocol", fastDump, "", "", "1050" + protocolLog[4:] + powerLog, "slow", 0, 3},
		{"USB swap", usbDump, broadcastFast, "", protocolLog + powerLog, "slow", 0, 1},
		{"active PPS", fastDump, "", "C PD [PD_PPS]", "", "fast", 0, 3},
		{"PPS only listed", usbDump, "", "[SDP] PD PD_PPS", "", "slow", 0, 1},
		{"unplugged", "status: 3", broadcastFast, "PD_PPS", protocolLog + powerLog, "none", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New("", "")
			reads := 0
			m.runFn = func(_ context.Context, args ...string) (string, error) {
				reads++
				switch args[len(args)-1] {
				case miChargeStatusCommand:
					return tc.state, nil
				case chargingProtocolCommand:
					return tc.sysfs, nil
				case miChargeLogCommand:
					return tc.log, nil
				default:
					t.Fatalf("unexpected ADB command %q", args)
					return "", nil
				}
			}
			got, watts := m.readCharging(context.Background(), &Device{Marketname: "REDMI K80"}, parseBatteryCharging(tc.dump))
			if got != tc.want || watts != tc.watts || reads != tc.reads {
				t.Fatalf("got %q, %d W and %d reads, want %q, %d W and %d reads", got, watts, reads, tc.want, tc.watts, tc.reads)
			}
		})
	}
}

func TestChargingTopOffPause(t *testing.T) {
	const paused = "status: 5\nAC powered: true"
	const charging = "status: 2\nAC powered: true"
	start := time.Now()
	ctx := context.Background()
	d := &Device{Marketname: "REDMI K80"}
	m := New("", "")
	m.runFn = func(_ context.Context, args ...string) (string, error) {
		if args[len(args)-1] != miChargeStatusCommand {
			t.Fatalf("unexpected ADB command %q", args)
		}
		return "extras: Bundle[{miui.intent.extra.quick_charge_type=4, miui.intent.extra.POWER_MAX=67}]", nil
	}
	for _, tc := range []struct {
		name, dump, want string
		level, watts     int
		delay            time.Duration
		paused           bool
	}{
		{"30 seconds at 98 percent", paused, "fast", 98, 67, 30 * time.Second, true},
		{"voltage resumes", charging, "fast", 98, 67, 30 * time.Second, false},
		{"pause stays past grace", paused, "none", 98, 0, 3 * batteryTTL, false},
		{"at 100 percent", paused, "none", 100, 0, batteryTTL, false},
		{"unplugged", "status: 5\nAC powered: false", "none", 98, 0, batteryTTL, false},
		{"moved to USB", "status: 4\nUSB powered: true", "none", 98, 0, batteryTTL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &cachedSpec{battery: 98}
			m.updateCharging(ctx, d, c, charging, start)
			m.updateCharging(ctx, d, c, paused, start.Add(batteryTTL))
			if c.charging != "fast" || c.chargingWatts != 67 || c.chargingPausedAt.IsZero() {
				t.Fatal("first pause removed the charging badge")
			}
			c.battery = tc.level
			m.updateCharging(ctx, d, c, tc.dump, start.Add(batteryTTL+tc.delay))
			if c.charging != tc.want || c.chargingWatts != tc.watts || (!c.chargingPausedAt.IsZero()) != tc.paused {
				t.Fatalf("got %q, %d W, paused since %v", c.charging, c.chargingWatts, c.chargingPausedAt)
			}
		})
	}
}
