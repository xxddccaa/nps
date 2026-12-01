package install

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ehang.io/nps/lib/version"
)

const maxUpdateBytes int64 = 512 << 20

var updateDownloadTimeout = 2 * time.Minute

func releaseRequest(address string, timeout time.Duration) (*http.Response, error) {
	client := *http.DefaultClient
	client.Timeout = timeout
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "nps-updater")
	return client.Do(request)
}

func downloadRelease(binary, tag, parent string) (root string, resultError error) {
	name, err := releaseAssetName(runtime.GOOS, runtime.GOARCH, buildGOARM(), binary)
	if err != nil {
		return "", err
	}
	address := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", version.Repository, url.PathEscape(tag), name)
	response, err := releaseRequest(address, updateDownloadTimeout)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: HTTP %d", name, response.StatusCode)
	}
	root, err = os.MkdirTemp(parent, "nps-update-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if resultError != nil {
			os.RemoveAll(root)
		}
	}()
	if err := unpackUpdateArchive(io.LimitReader(response.Body, maxUpdateBytes+1), root); err != nil {
		return root, err
	}
	return root, nil
}

func unpackUpdateArchive(source io.Reader, root string) error {
	compressed, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	var expanded int64
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(header.Name))
		if strings.ContainsAny(header.Name, "\\:") || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) || header.Name == "" {
			return fmt.Errorf("unsafe update archive path %q", header.Name)
		}
		destination := filepath.Join(root, name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destination, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if name == "." || header.Size < 0 || header.Size > maxUpdateBytes-expanded {
				return fmt.Errorf("invalid update entry size")
			}
			expanded += header.Size
			if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
				return err
			}
			file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(file, archive, header.Size)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported update archive entry %q", header.Name)
		}
	}
	remaining, err := io.Copy(io.Discard, io.LimitReader(compressed, maxUpdateBytes-expanded+1))
	if err != nil {
		return err
	}
	if remaining > maxUpdateBytes-expanded {
		return fmt.Errorf("expanded update archive exceeds limit")
	}
	return nil
}
