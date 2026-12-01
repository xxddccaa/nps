package version

import "strings"

const VERSION = "0.26.40"

const Repository = "xxddccaa/nps"

// BuildGOARM is supplied by the release build for ARM package selection.
var BuildGOARM string

var Commit = "development"

// Compulsory minimum version, Minimum downward compatibility to this version
func GetVersion() string {
	return "0.26.0"
}

func Compare(leftVersion, rightVersion string) int {
	leftNumbers, leftPrerelease := splitVersion(leftVersion)
	rightNumbers, rightPrerelease := splitVersion(rightVersion)
	for index := 0; index < len(leftNumbers) || index < len(rightNumbers); index++ {
		left, right := "0", "0"
		if index < len(leftNumbers) {
			left = leftNumbers[index]
		}
		if index < len(rightNumbers) {
			right = rightNumbers[index]
		}
		if result := compareNumericSegments(left, right); result != 0 {
			return result
		}
	}
	if leftPrerelease == rightPrerelease {
		return 0
	}
	if leftPrerelease == "" {
		return 1
	}
	if rightPrerelease == "" {
		return -1
	}
	leftParts, rightParts := strings.Split(leftPrerelease, "."), strings.Split(rightPrerelease, ".")
	for index := 0; index < len(leftParts) && index < len(rightParts); index++ {
		left, right := leftParts[index], rightParts[index]
		if left == right {
			continue
		}
		leftNumeric, rightNumeric := numericSegment(left), numericSegment(right)
		if leftNumeric && rightNumeric {
			if result := compareNumericSegments(normalizeNumericSegment(left), normalizeNumericSegment(right)); result != 0 {
				return result
			}
			continue
		}
		if leftNumeric {
			return -1
		}
		if rightNumeric {
			return 1
		}
		return strings.Compare(left, right)
	}
	if len(leftParts) < len(rightParts) {
		return -1
	}
	if len(leftParts) > len(rightParts) {
		return 1
	}
	return 0
}

func splitVersion(versionString string) (numbers []string, prerelease string) {
	versionString = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(versionString), "v"), "V")
	if index := strings.IndexByte(versionString, '+'); index >= 0 {
		versionString = versionString[:index]
	}
	if index := strings.IndexByte(versionString, '-'); index >= 0 {
		versionString, prerelease = versionString[:index], versionString[index+1:]
	}
	for _, part := range strings.Split(versionString, ".") {
		if index := strings.IndexFunc(part, func(character rune) bool { return character < '0' || character > '9' }); index >= 0 {
			part = part[:index]
		}
		numbers = append(numbers, normalizeNumericSegment(part))
	}
	return numbers, prerelease
}

func normalizeNumericSegment(value string) string {
	value = strings.TrimLeft(value, "0")
	if value == "" {
		return "0"
	}
	return value
}

func numericSegment(value string) bool {
	return value != "" && strings.IndexFunc(value, func(character rune) bool { return character < '0' || character > '9' }) < 0
}

func compareNumericSegments(left, right string) int {
	if len(left) < len(right) {
		return -1
	}
	if len(left) > len(right) {
		return 1
	}
	return strings.Compare(left, right)
}
