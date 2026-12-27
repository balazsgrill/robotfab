package spice

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// Matches shorthand like "4k7", "2R2", "1M5", "3u3".
	shorthandRe = regexp.MustCompile(`^([0-9]+)([rRkKmMuUnNpP])([0-9]+)$`)
	// Matches standard value + unit suffix like "330R", "10uF", "100nF", "1MOhm", "2.2k", "10mH", "5V".
	stdValRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([a-zA-Z]*)$`)
)

// NormalizeValue converts human-friendly component values into valid ngspice
// numeric expressions (e.g., "330R" -> "330", "4k7" -> "4.7k", "10uF" -> "10u",
// resistor "1M" -> "1meg").
func NormalizeValue(raw, category string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("empty component value")
	}

	cat := strings.ToLower(category)

	if m := shorthandRe.FindStringSubmatch(s); m != nil {
		whole, sep, frac := m[1], m[2], m[3]
		switch sep {
		case "r", "R":
			return whole + "." + frac, nil
		case "M":
			if cat == "resistor" {
				return whole + "." + frac + "meg", nil
			}
			return whole + "." + frac + "m", nil
		default:
			return whole + "." + frac + strings.ToLower(sep), nil
		}
	}

	// Strip trailing descriptive units like Ohm/Ohms/Ω.
	clean := strings.ReplaceAll(s, "Ω", "R")
	clean = strings.TrimSuffix(clean, "Ohms")
	clean = strings.TrimSuffix(clean, "ohms")
	clean = strings.TrimSuffix(clean, "OHMS")
	clean = strings.TrimSuffix(clean, "Ohm")
	clean = strings.TrimSuffix(clean, "ohm")
	clean = strings.TrimSuffix(clean, "OHM")

	m := stdValRe.FindStringSubmatch(clean)
	if m == nil {
		// Pass through verbatim if it's already a SPICE expression/parameter.
		return s, nil
	}

	num, suf := m[1], m[2]
	if strings.EqualFold(suf, "meg") {
		return num + "meg", nil
	}

	// Strip base unit letter (F, H, V, A, R).
	switch suf {
	case "", "R", "r", "F", "f", "H", "h", "V", "v", "A", "a":
		return num, nil
	}

	// Handle SI prefix with optional base unit (e.g., uF, nF, pF, mH, kR, mA, kV).
	prefix := suf[:1]
	rest := ""
	if len(suf) > 1 {
		rest = suf[1:]
	}
	if rest != "" {
		switch rest {
		case "R", "r", "F", "f", "H", "h", "V", "v", "A", "a", "s", "S", "Hz", "hz":
			// valid base unit suffix
		default:
			return s, nil
		}
	}

	switch prefix {
	case "M":
		if cat == "resistor" {
			return num + "meg", nil
		}
		return num + "m", nil
	case "m", "k", "K", "u", "U", "n", "N", "p", "P", "f", "g", "G", "t", "T":
		return num + strings.ToLower(prefix), nil
	default:
		return s, nil
	}
}

// SanitizeNode maps a schematic net name into a deterministic, ngspice-safe
// identifier. Ground nets always map to "0".
func SanitizeNode(netName, netClass string) string {
	if netClass == "ground" || strings.EqualFold(netName, "GND") || netName == "0" {
		return "0"
	}
	var b strings.Builder
	b.WriteString("n_")
	for _, r := range strings.ToLower(netName) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+':
			b.WriteString("p")
		case r == '-':
			b.WriteString("m")
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ScaleUnit converts a base SI value (V, A, s, or %) into the requested display/check unit.
func ScaleUnit(val float64, baseKind, targetUnit string) (float64, string, error) {
	u := strings.TrimSpace(targetUnit)
	if u == "" {
		switch baseKind {
		case "voltage":
			return val, "V", nil
		case "current":
			return val, "A", nil
		case "time":
			return val, "s", nil
		case "percent":
			return val, "%", nil
		default:
			return val, "", nil
		}
	}

	switch u {
	case "V":
		return val, "V", nil
	case "mV":
		return val * 1e3, "mV", nil
	case "uV":
		return val * 1e6, "uV", nil
	case "A":
		return val, "A", nil
	case "mA":
		return val * 1e3, "mA", nil
	case "uA":
		return val * 1e6, "uA", nil
	case "s":
		return val, "s", nil
	case "ms":
		return val * 1e3, "ms", nil
	case "us":
		return val * 1e6, "us", nil
	case "ns":
		return val * 1e9, "ns", nil
	case "%":
		return val, "%", nil
	default:
		return 0, "", fmt.Errorf("unsupported unit %q", targetUnit)
	}
}
