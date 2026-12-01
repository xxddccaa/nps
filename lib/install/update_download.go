package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s/", version.Repository, url.PathEscape(tag))
	expected, err := fetchAssetChecksum(base+"SHA256SUMS", name)
	if err != nil {
		return "", err
	}
	response, err := releaseRequest(base+name, updateDownloadTimeout)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: HTTP %d", name, response.StatusCode)
	}
	// The archive is hashed while it lands on disk and only unpacked after the
	// digest matches, so a tampered package never reaches the extractor.
	staging, err := os.CreateTemp(parent, "nps-download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(staging.Name())
	defer staging.Close()
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(staging, digest), io.LimitReader(response.Body, maxUpdateBytes+1))
	if err != nil {
		return "", err
	}
	if written > maxUpdateBytes {
		return "", fmt.Errorf("download %s exceeds the size limit", name)
	}
	if subtle.ConstantTimeCompare(digest.Sum(nil), expected) != 1 {
		return "", fmt.Errorf("SHA256 mismatch for %s", name)
	}
	if _, err := staging.Seek(0, io.SeekStart); err != nil {
		return "", err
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
	if err := unpackUpdateArchive(staging, root); err != nil {
		return root, err
	}
	return root, nil
}

const maxChecksumListBytes int64 = 1 << 20

func fetchAssetChecksum(address, name string) ([]byte, error) {
	response, err := releaseRequest(address, updateDownloadTimeout)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SHA256SUMS unavailable: HTTP %d", response.StatusCode)
	}
	return parseChecksumList(response.Body, name)
}

// parseChecksumList reads sha256sum output and returns the digest recorded for
// exactly name. Conflicting entries are rejected instead of picking one.
func parseChecksumList(source io.Reader, name string) ([]byte, error) {
	contents, err := io.ReadAll(io.LimitReader(source, maxChecksumListBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(contents)) > maxChecksumListBytes {
		return nil, fmt.Errorf("SHA256SUMS exceeds the size limit")
	}
	var found []byte
	for _, line := range strings.Split(string(contents), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		digest, err := hex.DecodeString(fields[0])
		if err != nil || len(digest) != sha256.Size {
			return nil, fmt.Errorf("invalid SHA256SUMS entry for %s", name)
		}
		if found != nil && !bytes.Equal(found, digest) {
			return nil, fmt.Errorf("conflicting SHA256SUMS entries for %s", name)
		}
		found = digest
	}
	if found == nil {
		return nil, fmt.Errorf("SHA256SUMS has no entry for %s", name)
	}
	return found, nil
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
