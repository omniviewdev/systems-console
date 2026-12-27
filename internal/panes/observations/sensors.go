package observations

import (
	"math"
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeHostSensors   = "host.sensors"
	sensorLabel        = "Sensor"
	sensorNameWidth    = 14
	sensorValueWidth   = 11
	sensorAlarmWidth   = 8
	sensorAccessWidth  = 8
	sensorTemperature  = 1
	sensorVoltage      = 3
	sensorCurrent      = 2
	sensorWhole        = 0
	sharedReadInterval = 30 * time.Second
)

func sensorColumns() []ui.Column {
	// Limits is flexible without a minimum, so a narrow terminal shortens it before the value.
	return []ui.Column{
		{Title: sensorLabel, Width: 0, Min: sensorNameWidth, Middle: true},
		{Title: "Value", Width: sensorValueWidth},
		{Title: "Alarm", Width: sensorAlarmWidth},
		{Title: "Access", Width: sensorAccessWidth},
		{Title: "Limits", Width: 0},
	}
}

func sensorKind(kind v1.SensorKind) string {
	switch kind {
	case v1.SensorKind_SENSOR_KIND_TEMPERATURE:
		return "temp"
	case v1.SensorKind_SENSOR_KIND_FAN:
		return "fan"
	case v1.SensorKind_SENSOR_KIND_VOLTAGE:
		return "in"
	case v1.SensorKind_SENSOR_KIND_POWER:
		return "power"
	case v1.SensorKind_SENSOR_KIND_CURRENT:
		return "curr"
	case v1.SensorKind_SENSOR_KIND_UNSPECIFIED:
		return "sensor"
	}
	return "sensor"
}

// sensorReading formats a value in the unit of its kind. NaN and infinities are not readings.
func sensorReading(kind v1.SensorKind, value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return invalidNativeText
	}
	format := func(precision int, unit string) string {
		return strconv.FormatFloat(value, 'f', precision, 64) + unit
	}
	switch kind {
	case v1.SensorKind_SENSOR_KIND_TEMPERATURE:
		return format(sensorTemperature, " °C")
	case v1.SensorKind_SENSOR_KIND_FAN:
		return format(sensorWhole, " RPM")
	case v1.SensorKind_SENSOR_KIND_VOLTAGE:
		return format(sensorVoltage, " V")
	case v1.SensorKind_SENSOR_KIND_POWER:
		return format(sensorTemperature, " W")
	case v1.SensorKind_SENSOR_KIND_CURRENT:
		return format(sensorCurrent, " A")
	case v1.SensorKind_SENSOR_KIND_UNSPECIFIED:
	}
	return format(sensorCurrent, "")
}

func sensorName(sensor *v1.Sensor) string {
	channel := sensorKind(sensor.GetKind()) + strconv.FormatUint(uint64(sensor.GetChannel()), 10)
	if sensor.Label != nil && sensor.GetLabel() != "" {
		channel = sensor.GetLabel()
	}
	return known(sensor.GetChip()) + " · " + ui.Safe(channel)
}

// sensorValue shows a value only with status OK. Every other status says why it is missing.
func sensorValue(sensor *v1.Sensor) string {
	if sensor.GetStatus() == v1.SensorReadStatus_SENSOR_READ_STATUS_OK {
		if sensor.Value == nil {
			return absentText
		}
		return sensorReading(sensor.GetKind(), sensor.GetValue())
	}
	return sensorStatusShort(sensor.GetStatus())
}

func sensorStatusShort(status v1.SensorReadStatus) string {
	switch status {
	case v1.SensorReadStatus_SENSOR_READ_STATUS_NOT_READ_WAKES_DEVICE:
		return "not read"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_TIMED_OUT:
		return "timed out"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_BUSY:
		return "busy"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_PERMISSION_DENIED:
		return "denied"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_UNAVAILABLE:
		return unavailableText
	case v1.SensorReadStatus_SENSOR_READ_STATUS_MALFORMED:
		return "malformed"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_NO_VALUE:
		return "no value"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_OK:
		return "ok"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_UNSPECIFIED:
	}
	return unknownText
}

func sensorStatusMeaning(status v1.SensorReadStatus) string {
	switch status {
	case v1.SensorReadStatus_SENSOR_READ_STATUS_OK:
		return "read"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_NOT_READ_WAKES_DEVICE:
		return "not read on purpose: the read sends a command that spins up a sleeping drive"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_TIMED_OUT:
		return "the chip did not answer within its time bound"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_BUSY:
		return "an earlier read of the chip has still not returned"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_PERMISSION_DENIED:
		return "the value file is not readable for the broker"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_UNAVAILABLE:
		return "the driver returned an error, often a disconnected sensor or one the device does not implement"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_MALFORMED:
		return "the value file did not hold a decimal integer"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_NO_VALUE:
		return "the channel has limits or alarms but no value file"
	case v1.SensorReadStatus_SENSOR_READ_STATUS_UNSPECIFIED:
	}
	return "a status this console does not know"
}

// accessText is the short access class of a sensor and what one read costs.
type accessText struct{ short, meaning string }

func sensorAccess(access v1.SensorAccess) accessText {
	switch access {
	case v1.SensorAccess_SENSOR_ACCESS_CPU:
		return accessText{"cpu", "a processor register; read on every collection"}
	case v1.SensorAccess_SENSOR_ACCESS_BUS:
		return accessText{"bus", "an SMBus, I2C or LPC transaction; read at most once per 30 s for the whole broker"}
	case v1.SensorAccess_SENSOR_ACCESS_FIRMWARE:
		return accessText{"firmware", "firmware code such as ACPI; read at most once per 30 s for the whole broker"}
	case v1.SensorAccess_SENSOR_ACCESS_DEVICE_COMMAND:
		return accessText{"device", "a command to a storage or other device; read at most once per 30 s for " +
			"the whole broker"}
	case v1.SensorAccess_SENSOR_ACCESS_UNSPECIFIED:
	}
	return accessText{"bus?", "not classified; treated as a bus read, at most once per 30 s"}
}

// sensorFlag is one optional limit or alarm of a sensor: present only when the driver provides it.
type sensorFlag struct {
	name    string
	value   float64
	present bool
	raised  bool
}

func sensorLimits(sensor *v1.Sensor) []sensorFlag {
	return []sensorFlag{
		{name: "min", present: sensor.Minimum != nil, value: sensor.GetMinimum()},
		{name: "max", present: sensor.Maximum != nil, value: sensor.GetMaximum()},
		{name: "crit low", present: sensor.CriticalLow != nil, value: sensor.GetCriticalLow()},
		{name: "crit", present: sensor.Critical != nil, value: sensor.GetCritical()},
		{name: "emerg", present: sensor.Emergency != nil, value: sensor.GetEmergency()},
	}
}

func limitsText(sensor *v1.Sensor, unit bool) string {
	limits := sensorLimits(sensor)
	parts := make([]string, 0, len(limits))
	for index := range limits {
		limit := &limits[index]
		if !limit.present {
			continue
		}
		value := strconv.FormatFloat(limit.value, 'f', -1, 64)
		if unit {
			value = sensorReading(sensor.GetKind(), limit.value)
		}
		parts = append(parts, limit.name+" "+value)
	}
	if len(parts) == 0 {
		return noValueCell
	}
	return strings.Join(parts, " · ")
}

// alarms lists raised flags and whether the driver provides any; a flag it does not provide is not "clear".
func alarms(sensor *v1.Sensor) ([]string, bool) {
	var raised []string
	reported := false
	for _, flag := range []sensorFlag{
		{name: "FAULT", present: sensor.Fault != nil, raised: sensor.GetFault()},
		{name: "CRIT", present: sensor.CriticalAlarm != nil, raised: sensor.GetCriticalAlarm()},
		{name: "CRIT LOW", present: sensor.CriticalLowAlarm != nil, raised: sensor.GetCriticalLowAlarm()},
		{name: "MAX", present: sensor.MaximumAlarm != nil, raised: sensor.GetMaximumAlarm()},
		{name: "MIN", present: sensor.MinimumAlarm != nil, raised: sensor.GetMinimumAlarm()},
		{name: "ALARM", present: sensor.Alarm != nil, raised: sensor.GetAlarm()},
	} {
		reported = reported || flag.present
		if flag.present && flag.raised {
			raised = append(raised, flag.name)
		}
	}
	return raised, reported
}

func alarmText(sensor *v1.Sensor) string {
	raised, reported := alarms(sensor)
	switch {
	case len(raised) != 0:
		return strings.Join(raised, " ")
	case reported:
		return "none"
	}
	return noValueCell
}

func sensorCells(sensor *v1.Sensor, cells []string) {
	cells[0] = sensorName(sensor)
	cells[1] = sensorValue(sensor)
	cells[2] = alarmText(sensor)
	cells[3] = sensorAccess(sensor.GetAccess()).short
	cells[4] = limitsText(sensor, false)
}

func sensorDetails(text *detailText, sensor *v1.Sensor, observed int64) {
	text.add("Chip", sensor.GetChip())
	label := "none from the driver"
	if sensor.Label != nil {
		label = sensor.GetLabel()
	}
	text.add("Label", label)
	text.add("Channel", sensorKind(sensor.GetKind())+strconv.FormatUint(uint64(sensor.GetChannel()), 10))
	tone := detailNormal
	if sensor.GetStatus() != v1.SensorReadStatus_SENSOR_READ_STATUS_OK {
		tone = detailWarning
	}
	text.addTone("Value", sensorValue(sensor)+" · "+sensorStatusMeaning(sensor.GetStatus()), tone)
	text.add("Limits", limitsText(sensor, true))
	if raised, reported := alarms(sensor); len(raised) != 0 {
		text.addTone("Alarms", strings.Join(raised, ", "), detailDanger)
	} else {
		text.measurement("Alarms", map[bool]string{true: "none raised", false: notProvidedText}[reported])
	}
	access := sensorAccess(sensor.GetAccess())
	text.add("Access", access.short+": "+access.meaning)
	text.measurement("Read", sensorAge(sensor, observed))
	if !text.diagnostics() {
		return
	}
	text.measurement("Device", optionalText(sensor.GetDevicePath() != "", sensor.GetDevicePath()))
	identity := "may change across boots: no bus device, or a number assigned in probe order"
	if sensor.GetPersistentIdentity() {
		identity = "survives a reboot with unchanged hardware"
	}
	text.add("Identity", identity)
}

// sensorAge relates the chip's read time to the collection: a shared chip read can be older.
func sensorAge(sensor *v1.Sensor, observed int64) string {
	if sensor.ReadUnixNano == nil {
		return "the chip did not answer; no read time"
	}
	read := wallTime(sensor.GetReadUnixNano())
	if observed <= 0 {
		return read
	}
	age := time.Duration(observed - sensor.GetReadUnixNano())
	switch {
	case age < 0:
		return read + " · after the collection (clock skew)"
	case age > sharedReadInterval+time.Duration(defaultIntervalMS)*time.Millisecond:
		return read + " · " + age.Truncate(time.Second).String() + " old: stale"
	}
	return read + " · " + age.Truncate(time.Second).String() + " before the collection"
}
