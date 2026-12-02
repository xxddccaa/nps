package file

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astaxie/beego"
)

func TestMigrateGlobalFromAppConfig(t *testing.T) {
	db := newTestDb(t)
	_ = beego.AppConfig.Set("allow_user_login", "true")
	_ = beego.AppConfig.Set("allow_ports", "9001-9009")
	_ = beego.AppConfig.Set("show_http_proxy_port", "false")
	_ = beego.AppConfig.Set("open_captcha", "true")

	db.MigrateGlobalFromAppConfig()

	settings := db.GetGlobalSettings()
	if !settings.AllowUserLogin {
		t.Fatal("allow_user_login should be migrated as true")
	}
	if settings.AllowPorts != "9001-9009" {
		t.Fatalf("unexpected allow_ports: %q", settings.AllowPorts)
	}
	if settings.ShowHttpProxyPort {
		t.Fatal("show_http_proxy_port should be migrated as false")
	}
	if !settings.OpenCaptcha {
		t.Fatal("open_captcha should be migrated as true")
	}
	if db.GetGlobal() == nil {
		t.Fatal("global settings should be created")
	}
	if _, err := os.Stat(filepath.Join(db.JsonDb.RunPath, "conf", "global.json")); err != nil {
		t.Fatalf("global.json should be written: %v", err)
	}

	// 已经通过 Web 保存过的值，后续启动不能再被 nps.conf 覆盖。
	webValue := false
	db.GetGlobal().AllowUserLogin = &webValue
	db.MigrateGlobalFromAppConfig()
	if db.GetGlobalSettings().AllowUserLogin {
		t.Fatal("migration must not overwrite an existing global value")
	}
}

func writeGlobalFile(t *testing.T, db *DbUtils, content string) string {
	t.Helper()
	path := filepath.Join(db.JsonDb.RunPath, "conf", "global.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// startGlobal repeats the sequence GetDb runs at startup plus the migration
// that nps.go performs right after it.
func startGlobal(db *DbUtils) error {
	db.JsonDb.LoadGlobalFromJsonFile()
	return db.MigrateGlobalFromAppConfig()
}

func TestMigrateGlobalRefusesCorruptFile(t *testing.T) {
	cases := map[string]string{
		"truncated": `{"BlackIpList":["10.0.0.1"],"AllowPorts":"9001-90`,
		"null":      `null`,
		"garbage":   `not json at all`,
		"empty":     ``,
		"array":     `[]`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			db := newTestDb(t)
			path := writeGlobalFile(t, db, content)

			err := startGlobal(db)
			if err == nil {
				t.Fatal("a corrupt global.json must stop startup")
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error must name the file %q, got: %v", path, err)
			}

			// Neither the Web save path nor the periodic flush may replace the file.
			if err := db.SaveGlobal(&Glob{BlackIpList: []string{"1.1.1.1"}}); err == nil {
				t.Fatal("SaveGlobal must refuse while the file failed to load")
			}
			db.JsonDb.StoreGlobalToJsonFile()

			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != content {
				t.Fatalf("global.json was modified: %q", got)
			}
			if _, statErr := os.Stat(path + ".tmp"); statErr == nil {
				t.Fatal("no temporary file may be left behind")
			}
		})
	}
}

func TestMigrateGlobalInitializesMissingFile(t *testing.T) {
	db := newTestDb(t)
	_ = beego.AppConfig.Set("allow_ports", "9001-9009")

	if err := startGlobal(db); err != nil {
		t.Fatalf("a missing global.json is a fresh install, got: %v", err)
	}
	if db.GetGlobal() == nil || db.GetGlobalSettings().AllowPorts != "9001-9009" {
		t.Fatal("global settings should be initialized from nps.conf")
	}
	if _, err := os.Stat(filepath.Join(db.JsonDb.RunPath, "conf", "global.json")); err != nil {
		t.Fatalf("global.json should be written: %v", err)
	}
}

func TestMigrateGlobalKeepsSavedValuesOfLegacyFile(t *testing.T) {
	db := newTestDb(t)
	_ = beego.AppConfig.Set("allow_ports", "9001-9009")
	_ = beego.AppConfig.Set("open_captcha", "true")
	writeGlobalFile(t, db, `{"BlackIpList":["10.0.0.1"],"AllowPorts":"7000-7010"}`)

	if err := startGlobal(db); err != nil {
		t.Fatalf("a valid partial global.json must migrate, got: %v", err)
	}
	global := db.GetGlobal()
	if len(global.BlackIpList) != 1 || global.BlackIpList[0] != "10.0.0.1" {
		t.Fatalf("saved BlackIpList was lost: %v", global.BlackIpList)
	}
	if got := db.GetGlobalSettings().AllowPorts; got != "7000-7010" {
		t.Fatalf("saved AllowPorts must win over nps.conf, got %q", got)
	}
	if !db.GetGlobalSettings().OpenCaptcha {
		t.Fatal("missing fields should be filled from nps.conf")
	}

	reloaded := &DbUtils{JsonDb: NewJsonDb(db.JsonDb.RunPath)}
	reloaded.JsonDb.LoadGlobalFromJsonFile()
	if reloaded.GetGlobal() == nil || len(reloaded.GetGlobal().BlackIpList) != 1 {
		t.Fatal("persisted global.json lost the saved values")
	}
}
