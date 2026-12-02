package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ehang.io/nps/lib/version"
)

const (
	updateRepo     = version.Repository
	updateAPIURL   = "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	updateDownBase = "https://github.com/" + updateRepo + "/releases/download"

	updateBackupSuffix = ".old"
)

// UpdateInfo 版本检查结果，供前端展示
type UpdateInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseNotes    string `json:"releaseNotes"`
	PublishedAt     string `json:"publishedAt"`
	DownloadURL     string `json:"downloadUrl"`
	AssetName       string `json:"assetName"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	PublishedAt string    `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

// guiAssetName 当前平台对应的 GUI 发布包文件名
func guiAssetName() string {
	return guiAssetNameFor(runtime.GOOS, runtime.GOARCH)
}

func guiAssetNameFor(goos, goarch string) string {
	return fmt.Sprintf("npc-gui-%s-%s.zip", goos, goarch)
}

// fetchLatestRelease 拉取 GitHub 最新 release 信息
func fetchLatestRelease() (*ghRelease, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, updateAPIURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "npc-gui-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取版本信息失败: HTTP %d", resp.StatusCode)
	}
	rl := new(ghRelease)
	if err := json.NewDecoder(resp.Body).Decode(rl); err != nil {
		return nil, err
	}
	if rl.TagName == "" {
		return nil, errors.New("无法解析最新版本号")
	}
	return rl, nil
}

func findAsset(rl *ghRelease, name string) (*ghAsset, error) {
	for i := range rl.Assets {
		if rl.Assets[i].Name == name {
			return &rl.Assets[i], nil
		}
	}
	return nil, fmt.Errorf("发布资源中未找到 %s，当前平台暂不支持自动更新", name)
}

// CheckForUpdate 检查是否有新版本可用（检测升级）
func (a *App) CheckForUpdate() (*UpdateInfo, error) {
	rl, err := fetchLatestRelease()
	if err != nil {
		return nil, err
	}
	latest := strings.TrimPrefix(rl.TagName, "v")
	current := version.VERSION

	assetName := guiAssetName()
	downloadURL := ""
	if asset, err := findAsset(rl, assetName); err == nil {
		downloadURL = asset.BrowserDownloadURL
	}

	return &UpdateInfo{
		CurrentVersion:  current,
		LatestVersion:   latest,
		UpdateAvailable: downloadURL != "" && version.Compare(current, latest) < 0,
		ReleaseNotes:    rl.Body,
		PublishedAt:     rl.PublishedAt,
		DownloadURL:     downloadURL,
		AssetName:       assetName,
	}, nil
}

// DownloadAndInstallUpdate 下载最新版本并热替换当前可执行文件
func (a *App) DownloadAndInstallUpdate() error {
	rl, err := fetchLatestRelease()
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(rl.TagName, "v")
	if version.Compare(version.VERSION, latest) >= 0 {
		return fmt.Errorf("当前已是最新版本 %s，无需更新", version.VERSION)
	}

	exePath, err := getExecutablePath()
	if err != nil {
		return fmt.Errorf("获取当前程序路径失败: %w", err)
	}
	return installGUIRelease(rl, exePath)
}

func installGUIRelease(rl *ghRelease, exePath string) error {
	assetName := guiAssetName()
	asset, err := findAsset(rl, assetName)
	if err != nil {
		return err
	}
	checksumAsset, err := findAsset(rl, "SHA256SUMS")
	if err != nil {
		return fmt.Errorf("获取 SHA256SUMS 失败: %w", err)
	}
	if checksumAsset.BrowserDownloadURL == "" {
		return errors.New("SHA256SUMS 下载地址为空")
	}
	slog.Info("开始下载更新包", "url", asset.BrowserDownloadURL)

	tempDir, err := os.MkdirTemp("", "npc-gui-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)
	checksumPath := filepath.Join(tempDir, "SHA256SUMS")
	if err := downloadFile(checksumAsset.BrowserDownloadURL, checksumPath); err != nil {
		return err
	}
	expectedDigest, err := readGUIChecksum(checksumPath, assetName)
	if err != nil {
		return err
	}

	zipPath := filepath.Join(tempDir, assetName)
	if err := downloadFile(asset.BrowserDownloadURL, zipPath); err != nil {
		return err
	}
	if err := verifyGUIArchive(zipPath, expectedDigest); err != nil {
		return err
	}

	if err := replaceFromZip(zipPath, exePath, tempDir); err != nil {
		return err
	}

	slog.Info("更新完成，请重启程序生效")
	return nil
}

func readGUIChecksum(checksumPath, assetName string) ([]byte, error) {
	info, err := os.Stat(checksumPath)
	if err != nil {
		return nil, err
	}
	if info.Size() > 1<<20 {
		return nil, errors.New("SHA256SUMS 文件过大")
	}
	contents, err := os.ReadFile(checksumPath)
	if err != nil {
		return nil, err
	}
	var expected []byte
	for _, line := range strings.Split(string(contents), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, errors.New("SHA256SUMS 格式非法")
		}
		digest, err := hex.DecodeString(fields[0])
		if err != nil || len(digest) != sha256.Size {
			return nil, errors.New("SHA256SUMS 校验值非法")
		}
		if strings.TrimPrefix(fields[1], "*") != assetName {
			continue
		}
		if expected != nil && !bytes.Equal(expected, digest) {
			return nil, fmt.Errorf("SHA256SUMS 中 %s 的校验值冲突", assetName)
		}
		expected = digest
	}
	if expected == nil {
		return nil, fmt.Errorf("SHA256SUMS 缺少 %s 的校验值", assetName)
	}
	return expected, nil
}

func verifyGUIArchive(zipPath string, expectedDigest []byte) error {
	archive, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer archive.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, archive); err != nil {
		return err
	}
	if !bytes.Equal(digest.Sum(nil), expectedDigest) {
		return errors.New("更新包 SHA256 校验失败")
	}
	return nil
}

func safeGUIArchivePath(name string) bool {
	if name == "" || path.IsAbs(name) || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, component := range strings.Split(name, "/") {
		if component == ".." {
			return false
		}
	}
	return true
}

// startProcess launches a detached child; tests replace it.
var startProcess = func(path string, args []string) error {
	return exec.Command(path, args...).Start()
}

// RestartApp 重启当前程序（更新完成后调用）
func (a *App) RestartApp() error {
	exePath, err := getExecutablePath()
	if err != nil {
		return fmt.Errorf("获取当前程序路径失败: %w", err)
	}
	if err := startProcess(exePath, restartArgs(os.Getpid())); err != nil {
		return fmt.Errorf("启动新版本失败: %w", err)
	}
	// The new process waits for our PID to exit before it takes the single-instance lock, so quitting
	// right away is safe. The goroutine lets this bound call return to the frontend first.
	go func() {
		if a.app != nil {
			a.app.Quit()
		}
	}()
	return nil
}

func downloadFile(url, dest string) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "npc-gui-updater")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载更新包失败: HTTP %d", resp.StatusCode)
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

// replaceFromZip 从 zip 更新包中取出可执行文件并热替换正在运行的程序
func replaceFromZip(zipPath, exePath, tempDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开更新包失败: %w", err)
	}
	defer zr.Close()

	exeBase := "npc-gui" + guiExeExt()
	var found *zip.File
	for _, entry := range zr.File {
		if !safeGUIArchivePath(entry.Name) {
			return fmt.Errorf("更新包路径不安全: %s", entry.Name)
		}
		if path.Base(entry.Name) == exeBase {
			if !entry.Mode().IsRegular() {
				return fmt.Errorf("更新包可执行文件不是普通文件: %s", entry.Name)
			}
			if found != nil {
				return fmt.Errorf("更新包包含多个可执行文件 %s", exeBase)
			}
			found = entry
		}
	}
	if found == nil {
		return fmt.Errorf("更新包中未找到可执行文件 %s", exeBase)
	}

	rc, err := found.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	newBin := filepath.Join(tempDir, "npc-gui"+guiExeExt())
	out, err := os.Create(newBin)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	chmodExecutable(newBin, 0o755)

	return replaceExecutableFile(newBin, exePath)
}

func guiExeExt() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// removeUpdateBackup deletes the "<exe>.old" an in-place update leaves behind. Right after RestartApp
// the previous process can still hold that file open on Windows, so a failed removal is retried.
func removeUpdateBackup(exePath string, attempts int, delay time.Duration) error {
	backup := exePath + updateBackupSuffix
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			time.Sleep(delay)
		}
		if err = os.Remove(backup); err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	return err
}

func cleanupUpdateBackup() {
	exePath, err := getExecutablePath()
	if err != nil {
		return
	}
	if err := removeUpdateBackup(exePath, 15, time.Second); err != nil {
		slog.Warn("清理旧版本备份失败", "err", err)
	}
}

// replaceExecutableFile 用新文件替换正在运行的可执行文件。
// Windows 下运行中的 exe 不能直接覆盖，先改名备份再替换。
func replaceExecutableFile(srcBin, destBin string) error {
	if srcFi, err := os.Stat(srcBin); err == nil {
		if dstFi, err := os.Stat(destBin); err == nil {
			if os.SameFile(srcFi, dstFi) {
				return nil
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(destBin), 0o755); err != nil {
		return err
	}

	// 将当前程序改名为 .old 备份（Windows 上运行中的文件允许改名）
	if _, err := os.Stat(destBin); err == nil {
		bak := destBin + updateBackupSuffix
		_ = os.Remove(bak)
		if err := os.Rename(destBin, bak); err != nil {
			return fmt.Errorf("无法备份当前程序 %s: %w", destBin, err)
		}
	}

	// 同文件系统 rename 原子替换；跨卷回退为拷贝
	if err := os.Rename(srcBin, destBin); err != nil {
		if _, copyErr := copyFileForUpdate(srcBin, destBin); copyErr != nil {
			// 尽力恢复旧程序
			bak := destBin + updateBackupSuffix
			if _, statErr := os.Stat(bak); statErr == nil {
				_ = os.Rename(bak, destBin)
			}
			return fmt.Errorf("替换可执行文件失败: %w", copyErr)
		}
		_ = os.Remove(srcBin)
	}
	return nil
}

func copyFileForUpdate(src, dest string) (int64, error) {
	srcF, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer srcF.Close()
	dstF, err := os.Create(dest)
	if err != nil {
		return 0, err
	}
	defer dstF.Close()
	return io.Copy(dstF, srcF)
}

func chmodExecutable(path string, mode os.FileMode) {
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, mode)
	}
}
