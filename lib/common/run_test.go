package common

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApplicationPathDoesNotTrustArgvZero(testingContext *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		testingContext.Fatal(err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		testingContext.Fatal(err)
	}
	previousArguments := os.Args
	defer func() { os.Args = previousArguments }()
	os.Args = []string{"./untrusted/npc"}
	if GetAppPath() != filepath.Dir(executable) {
		testingContext.Fatalf("application path trusts argv[0]: %s", GetAppPath())
	}
}
