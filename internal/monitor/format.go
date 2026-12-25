package monitor

import "fmt"

// HumanBytes formats a byte count in binary units (KiB, MiB, GiB, ...).
func HumanBytes(value float64) string {
	if value < 0 {
		value = 0
	}
	if value < 1024 {
		return fmt.Sprintf("%.0f B", value)
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	index := 0
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	if value < 10 {
		return fmt.Sprintf("%.1f %s", value, units[index])
	}
	return fmt.Sprintf("%.0f %s", value, units[index])
}

// HumanBytesU is HumanBytes for unsigned counters.
func HumanBytesU(value uint64) string {
	return HumanBytes(float64(value))
}

// HumanRate formats bytes per second.
func HumanRate(bytesPerSecond float64) string {
	if bytesPerSecond < 1 {
		return "0 B/s"
	}
	return HumanBytes(bytesPerSecond) + "/s"
}

// HumanDuration formats a duration in seconds compactly: 42s, 3m12s, 2h05m.
func HumanDuration(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	total := int64(seconds)
	switch {
	case total < 60:
		return fmt.Sprintf("%ds", total)
	case total < 3600:
		return fmt.Sprintf("%dm%02ds", total/60, total%60)
	case total < 86400:
		return fmt.Sprintf("%dh%02dm", total/3600, (total%3600)/60)
	default:
		return fmt.Sprintf("%dd%02dh", total/86400, (total%86400)/3600)
	}
}
