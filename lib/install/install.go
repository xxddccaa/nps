package install

import (
	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/version"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// Keep it in sync with the template from service_sysv_linux.go file
// Use "ps | grep -v grep | grep $(get_pid)" because "ps PID" may not work on OpenWrt
const SysvScript = `#!/bin/sh
# For RedHat and cousins:
# chkconfig: - 99 01
# description: {{.Description}}
# processname: {{.Path}}
### BEGIN INIT INFO
# Provides:          {{.Path}}
# Required-Start:
# Required-Stop:
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: {{.DisplayName}}
# Description:       {{.Description}}
### END INIT INFO
cmd="{{.Path}}{{range .Arguments}} {{.|cmd}}{{end}}"
name=$(basename $(readlink -f $0))
pid_file="/var/run/$name.pid"
stdout_log="/var/log/$name.log"
stderr_log="/var/log/$name.err"
[ -e /etc/sysconfig/$name ] && . /etc/sysconfig/$name
get_pid() {
    cat "$pid_file"
}
is_running() {
    [ -f "$pid_file" ] && ps | grep -v grep | grep $(get_pid) > /dev/null 2>&1
}
case "$1" in
    start)
        if is_running; then
            echo "Already started"
        else
            echo "Starting $name"
            {{if .WorkingDirectory}}cd '{{.WorkingDirectory}}'{{end}}
            $cmd >> "$stdout_log" 2>> "$stderr_log" &
            echo $! > "$pid_file"
            if ! is_running; then
                echo "Unable to start, see $stdout_log and $stderr_log"
                exit 1
            fi
        fi
    ;;
    stop)
        if is_running; then
            echo -n "Stopping $name.."
            kill $(get_pid)
            for i in $(seq 1 10)
            do
                if ! is_running; then
                    break
                fi
                echo -n "."
                sleep 1
            done
            echo
            if is_running; then
                echo "Not stopped; may still be shutting down or shutdown may have failed"
                exit 1
            else
                echo "Stopped"
                if [ -f "$pid_file" ]; then
                    rm "$pid_file"
                fi
            fi
        else
            echo "Not running"
        fi
    ;;
    restart)
        $0 stop
        if is_running; then
            echo "Unable to stop, will not attempt to start"
            exit 1
        fi
        $0 start
    ;;
    status)
        if is_running; then
            echo "Running"
        else
            echo "Stopped"
            exit 1
        fi
    ;;
    *)
    echo "Usage: $0 {start|stop|restart|status}"
    exit 1
    ;;
esac
exit 0
`

const SystemdScript = `[Unit]
Description={{.Description}}
ConditionFileIsExecutable={{.Path|cmdEscape}}
{{range $i, $dep := .Dependencies}} 
{{$dep}} {{end}}
[Service]
LimitNOFILE=65536
StartLimitInterval=5
StartLimitBurst=10
ExecStart={{.Path|cmdEscape}}{{range .Arguments}} {{.|cmd}}{{end}}
{{if .ChRoot}}RootDirectory={{.ChRoot|cmd}}{{end}}
{{if .WorkingDirectory}}WorkingDirectory={{.WorkingDirectory|cmdEscape}}{{end}}
{{if .UserName}}User={{.UserName}}{{end}}
{{if .ReloadSignal}}ExecReload=/bin/kill -{{.ReloadSignal}} "$MAINPID"{{end}}
{{if .PIDFile}}PIDFile={{.PIDFile|cmd}}{{end}}
{{if and .LogOutput .HasOutputFileSupport -}}
StandardOutput=file:/var/log/{{.Name}}.out
StandardError=file:/var/log/{{.Name}}.err
{{- end}}
Restart=always
RestartSec=120
[Install]
WantedBy=multi-user.target
`

func UpdateNps() {
	destPath, err := downloadLatest("server")
	if err != nil {
		log.Println("下载更新失败：", err)
		return
	}
	//复制文件到对应目录
	defer os.RemoveAll(destPath)
	if err := replaceCurrentExecutable(destPath, "nps"); err != nil {
		log.Println("替换服务端文件失败：", err)
		return
	}
	fmt.Println("Update completed, please restart")
}

func UpdateNpsNew() {
	latest, err := fetchLatestVersion()
	if err != nil {
		log.Println("获取最新版本失败：", err)
		return
	}
	fmt.Println("最新版本为：", latest)
	if version.Compare(version.VERSION, latest) >= 0 {
		fmt.Println("当前已是最新版本，无需更新")
		return
	}
	destPath, err := downloadRelease("server", latest, "")
	if err != nil {
		log.Println("下载更新失败：", err)
		return
	}
	//复制文件到对应目录
	defer os.RemoveAll(destPath)
	if err := replaceCurrentExecutable(destPath, "nps"); err != nil {
		log.Println("替换服务端文件失败：", err)
		return
	}
	fmt.Println("更新成功，请重启服务")
}

func fetchLatestVersion() (string, error) {
	resp, err := releaseRequest("https://api.github.com/repos/"+version.Repository+"/releases/latest", metadataClient.Timeout)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := ioutil.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	rl := new(release)
	if err := json.Unmarshal(b, rl); err != nil {
		return "", err
	}
	if rl.TagName == "" {
		return "", errors.New("无法解析最新版本号")
	}
	return rl.TagName, nil
}

func UpdateNpc() {
	destPath, err := downloadLatest("client")
	if err != nil {
		log.Println("下载更新失败：", err)
		return
	}
	//复制文件到对应目录
	defer os.RemoveAll(destPath)
	if err := replaceCurrentExecutable(destPath, "npc"); err != nil {
		log.Println("替换客户端文件失败：", err)
		return
	}
	fmt.Println("Update completed, please restart")
}

func UpdateNpcNew() {
	latest, err := fetchLatestVersion()
	if err != nil {
		log.Println("获取最新版本失败：", err)
		return
	}
	fmt.Println("最新版本为：", latest)
	if version.Compare(version.VERSION, latest) >= 0 {
		fmt.Println("当前已是最新版本，无需更新")
		return
	}
	destPath, err := downloadRelease("client", latest, "")
	if err != nil {
		log.Println("下载更新失败：", err)
		return
	}
	defer os.RemoveAll(destPath)
	if err := replaceCurrentExecutable(destPath, "npc"); err != nil {
		log.Println("替换客户端文件失败：", err)
		return
	}
	fmt.Println("更新成功，请重启客户端")
}

type release struct {
	TagName string `json:"tag_name"`
}

func downloadLatest(bin string) (string, error) {
	return downloadAndUnpack(bin, "")
}

func downloadLatest2(bin string, path string) (string, error) {
	return downloadAndUnpack(bin, path)
}

// downloadAndUnpack fetches the latest release package for the current OS/arch.
// Releases ship as .tar.gz (see build.assets.sh / release.yml).
func downloadAndUnpack(bin, unpackPath string) (string, error) {
	latest, err := fetchLatestVersion()
	if err != nil {
		return "", err
	}
	return downloadRelease(bin, latest, unpackPath)
}

func buildGOARM() string {
	if version.BuildGOARM != "" {
		return version.BuildGOARM
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "GOARM" {
				return strings.Split(setting.Value, ",")[0]
			}
		}
	}
	return ""
}

func releaseAssetName(goos, goarch, goarm, kind string) (string, error) {
	if kind != "client" && kind != "server" {
		return "", fmt.Errorf("unknown release binary: %s", kind)
	}
	if goos == "linux" && goarch == "arm" {
		if goarm != "5" && goarm != "6" && goarm != "7" {
			return "", fmt.Errorf("cannot select ARM update without GOARM 5, 6 or 7")
		}
		goarch += "_v" + goarm
	}
	return goos + "_" + goarch + "_" + kind + ".tar.gz", nil
}

func copyStaticFile(srcPath, bin string) (string, error) {
	return copyStaticFileToDirs(srcPath, bin, []string{"/usr/bin", "/usr/local/bin"})
}

func copyStaticFileToDirs(srcPath, bin string, unixBinDirs []string) (string, error) {
	// nps web UI is embedded in the binary; no web/ files to copy.
	binPath, _ := filepath.Abs(os.Args[0])
	srcBin := filepath.Join(srcPath, bin)
	if common.IsWindows() {
		srcBin += ".exe"
	}
	if _, err := os.Stat(srcBin); err != nil {
		return "", fmt.Errorf("更新包中未找到可执行文件 %s: %w", srcBin, err)
	}
	if !common.IsWindows() {
		var err error
		for _, dir := range unixBinDirs {
			binPath = filepath.Join(dir, bin)
			if _, err = copyFile(srcBin, binPath); err == nil {
				break
			}
		}
		if err != nil {
			return "", err
		}
	} else {
		destBin := filepath.Join(common.GetAppPath(), bin+".exe")
		if err := replaceExecutable(srcBin, destBin); err != nil {
			return "", err
		}
		binPath = destBin
	}
	chMod(binPath, 0755)
	return binPath, nil
}

func copyStaticFileReplaceNps(srcPath, descPath string) error {
	// Web UI is embedded in the binary; only replace the executable.
	return replaceBinFromPackage(srcPath, descPath, "nps")
}

func copyStaticFileReplaceNpc(srcPath, descPath string) error {
	return replaceBinFromPackage(srcPath, descPath, "npc")
}

func replaceBinFromPackage(srcPath, descPath, bin string) error {
	srcBin := filepath.Join(srcPath, bin)
	destBin := filepath.Join(descPath, bin)
	if common.IsWindows() {
		srcBin += ".exe"
		destBin += ".exe"
	}
	if _, err := os.Stat(srcBin); err != nil {
		// unpackit may return a nested root dir; search one level if needed
		if found, findErr := findBinInDir(srcPath, filepath.Base(srcBin)); findErr == nil {
			srcBin = found
		} else {
			return fmt.Errorf("更新包中未找到可执行文件 %s: %w", srcBin, err)
		}
	}
	if err := replaceExecutable(srcBin, destBin); err != nil {
		return err
	}
	chMod(destBin, 0755)
	return nil
}

func findBinInDir(root, name string) (string, error) {
	var found string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		if info.Name() == name && info.Mode().IsRegular() {
			found = path
			return errors.New("found")
		}
		return nil
	})
	if found != "" {
		return found, nil
	}
	if err != nil {
		return "", err
	}
	return "", os.ErrNotExist
}

// replaceExecutable places srcBin at destBin. On Windows a running executable
// cannot be overwritten, but it can be renamed aside first.
func replaceExecutable(srcBin, destBin string) error {
	sourceInfo, err := os.Lstat(srcBin)
	if err != nil {
		return fmt.Errorf("源文件不存在: %s: %w", srcBin, err)
	}
	if !sourceInfo.Mode().IsRegular() || sourceInfo.Size() == 0 {
		return fmt.Errorf("update executable must be a non-empty regular file")
	}
	if dstFi, err := os.Stat(destBin); err == nil {
		if srcFi, err := os.Stat(srcBin); err == nil {
			if os.SameFile(srcFi, dstFi) {
				return nil
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(destBin), 0755); err != nil {
		return err
	}

	source, err := os.Open(srcBin)
	if err != nil {
		return err
	}
	defer source.Close()
	staging, err := os.CreateTemp(filepath.Dir(destBin), ".nps-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(staging.Name())
	defer staging.Close()
	if _, err := io.Copy(staging, source); err != nil {
		return err
	}
	if err := staging.Chmod(0755); err != nil {
		return err
	}
	if err := staging.Sync(); err != nil {
		return err
	}
	if err := staging.Close(); err != nil {
		return err
	}
	backup := ""
	if common.IsWindows() {
		if _, err := os.Stat(destBin); err == nil {
			backup = destBin + ".old"
			if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := os.Rename(destBin, backup); err != nil {
				return err
			}
		}
	}
	if err := os.Rename(staging.Name(), destBin); err != nil {
		if backup != "" {
			os.Rename(backup, destBin)
		}
		return err
	}
	return nil
}

func InstallNpc() string {
	path := common.GetInstallPath()
	if !common.FileExists(path) {
		err := os.Mkdir(path, 0755)
		if err != nil {
			log.Fatal(err)
		}
	}
	binPath, err := copyStaticFile(common.GetAppPath(), "npc")
	if err != nil {
		log.Fatalln(err)
	}
	return binPath
}

func InstallNps() string {
	path := common.GetInstallPath()
	log.Println("install path:" + path)
	if !common.FileExists(path) {
		// not copy config if the config file is exist
		if err := installConfig(filepath.Join(common.GetAppPath(), "conf"), filepath.Join(path, "conf")); err != nil {
			log.Fatalln(err)
		}
	}
	binPath, err := copyStaticFile(common.GetAppPath(), "nps")
	if err != nil {
		log.Fatalln(err)
	}
	log.Println("install ok!")
	log.Println("Web UI is embedded in the nps binary; no web/ directory is required")
	log.Println("The new configuration file is located in", path, "you can edit them")
	if !common.IsWindows() {
		log.Println(`You can start with:
nps start|stop|restart|uninstall|update
anywhere!`)
	} else {
		log.Println(`You can copy executable files to any directory and start working with:
nps.exe start|stop|restart|uninstall|update
now!`)
	}
	if err := prepareLogFile(common.GetLogPath()); err != nil {
		log.Println("prepare log file:", err)
	}
	return binPath
}

func installConfig(source, destination string) error {
	if err := os.MkdirAll(destination, 0700); err != nil {
		return err
	}
	if err := CopyDir(source, destination); err != nil {
		return err
	}
	chMod(destination, 0700)
	return nil
}

// prepareLogFile makes sure the log exists with owner-write, group-read access
// so that request logs, which include client addresses, are not world-writable.
func prepareLogFile(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0640)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	chMod(path, 0640)
	return nil
}

func InstallNpsToCurrentDir() string {
	path := common.GetAppPath()
	log.Println("install path:" + path)
	log.Println("install ok!")
	if err := prepareLogFile(filepath.Join(path, "nps.log")); err != nil {
		log.Println("prepare log file:", err)
	}

	if !common.IsWindows() {
		path = filepath.Join(path, "nps")
	} else {
		path = filepath.Join(path, "nps.exe")
	}
	return path
}

func MkidrDirAll(path string, v ...string) {
	for _, item := range v {
		if err := os.MkdirAll(filepath.Join(path, item), 0755); err != nil {
			log.Fatalf("Failed to create directory %s error:%s", path, err.Error())
		}
	}
}

func CopyDir(srcPath string, destPath string) error {
	//检测目录正确性
	if srcInfo, err := os.Stat(srcPath); err != nil {
		fmt.Println(err.Error())
		return err
	} else {
		if !srcInfo.IsDir() {
			e := errors.New("SrcPath is not the right directory!")
			return e
		}
	}
	if destInfo, err := os.Stat(destPath); err != nil {
		return err
	} else {
		if !destInfo.IsDir() {
			e := errors.New("DestInfo is not the right directory!")
			return e
		}
	}
	err := filepath.Walk(srcPath, func(path string, f os.FileInfo, err error) error {
		if f == nil {
			return err
		}
		if !f.IsDir() {
			destNewPath := strings.Replace(path, srcPath, destPath, -1)
			log.Println("copy file ::" + path + " to " + destNewPath)
			// Config files carry the web password and public_vkey, so they are
			// never group- or world-accessible.
			if _, err := copyFileMode(path, destNewPath, 0600, 0700); err != nil {
				return err
			}
			chMod(destNewPath, 0600)
		}
		return nil
	})
	return err
}

// 生成目录并拷贝文件
func copyFile(src, dest string) (w int64, err error) {
	return copyFileMode(src, dest, 0666, os.ModePerm)
}

func copyFileMode(src, dest string, fileMode, dirMode os.FileMode) (w int64, err error) {
	srcFile, err := os.Open(src)
	if err != nil {
		return
	}
	defer srcFile.Close()
	//分割path目录
	destSplitPathDirs := strings.Split(dest, string(filepath.Separator))

	//检测时候存在目录
	destSplitPath := ""
	for index, dir := range destSplitPathDirs {
		if index < len(destSplitPathDirs)-1 {
			destSplitPath = destSplitPath + dir + string(filepath.Separator)
			b, _ := pathExists(destSplitPath)
			if b == false {
				log.Println("mkdir:" + destSplitPath)
				//创建目录
				err := os.Mkdir(destSplitPath, dirMode)
				if err != nil {
					log.Fatalln(err)
				}
			}
		}
	}
	dstFile, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fileMode)
	if err != nil {
		return
	}
	defer dstFile.Close()

	return io.Copy(dstFile, srcFile)
}

// 检测文件夹路径时候存在
func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func chMod(name string, mode os.FileMode) {
	if !common.IsWindows() {
		os.Chmod(name, mode)
	}
}
