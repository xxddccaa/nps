package version

const VERSION = "0.26.39"

const Repository = "xxddccaa/nps"

// BuildGOARM is supplied by the release build for ARM package selection.
var BuildGOARM string

var Commit = "development"

// Compulsory minimum version, Minimum downward compatibility to this version
func GetVersion() string {
	return "0.26.0"
}
