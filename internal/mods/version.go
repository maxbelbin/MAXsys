package mods

import (
	"strconv"
	"strings"
)

// CompareVersions compares three-part version numbers such as 1.12.0.
// The second result reports whether both values are release versions.
func CompareVersions(left, right string) (int, bool) {
	a, okA := versionParts(left)
	b, okB := versionParts(right)
	if !okA || !okB {
		return 0, false
	}
	for i, part := range a {
		if part < b[i] {
			return -1, true
		}
		if part > b[i] {
			return 1, true
		}
	}
	return 0, true
}

func versionParts(text string) ([3]uint32, bool) {
	var version [3]uint32
	parts := strings.Split(text, ".")
	if len(parts) != len(version) {
		return version, false
	}
	for i, part := range parts {
		value, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(value, 10) != part {
			return version, false
		}
		version[i] = uint32(value)
	}
	return version, true
}
