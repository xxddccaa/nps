package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astaxie/beego/logs"
)

func TestNpcFileLoggerUsesPrivatePermissions(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "npc.log")
	configuration, err := npcFileLoggerConfig(path, "7")
	if err != nil {
		testingContext.Fatal(err)
	}
	logger := logs.NewLogger(100)
	if err := logger.SetLogger(logs.AdapterFile, configuration); err != nil {
		testingContext.Fatal(err)
	}
	logger.Info("private log")
	logger.Close()
	info, err := os.Stat(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		testingContext.Fatalf("npc log mode = %o", info.Mode().Perm())
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(configuration), &decoded); err != nil {
		testingContext.Fatal(err)
	}
	if decoded["rotateperm"] != "0600" {
		testingContext.Fatal("rotated logs are not private")
	}
}

func TestNpcFileLoggerEscapesPathsAndRejectsInvalidLevels(testingContext *testing.T) {
	path := `C:\logs\quoted"npc.log`
	configuration, err := npcFileLoggerConfig(path, "7")
	if err != nil {
		testingContext.Fatal(err)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(configuration), &decoded); err != nil || decoded["filename"] != path {
		testingContext.Fatalf("log path damaged: %v, %s", err, configuration)
	}
	for _, level := range []string{"invalid", "-1", "8"} {
		if _, err := npcFileLoggerConfig("npc.log", level); err == nil {
			testingContext.Errorf("invalid level %q accepted", level)
		}
	}
}
