package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"geoip-api/internal/config"
	"geoip-api/internal/geoip"
	"github.com/oschwald/maxminddb-golang"
	"github.com/robfig/cron/v3"
)

type Updater struct {
	cfg     config.Config
	manager *geoip.Manager
	client  *http.Client
	log     *slog.Logger
	cron    *cron.Cron
	locks   map[geoip.Kind]*sync.Mutex
}

type metadata struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

func New(cfg config.Config, manager *geoip.Manager, log *slog.Logger) *Updater {
	return &Updater{cfg: cfg, manager: manager, client: &http.Client{Timeout: 30 * time.Minute}, log: log, locks: map[geoip.Kind]*sync.Mutex{geoip.KindASN: &sync.Mutex{}, geoip.KindCity: &sync.Mutex{}, geoip.KindCountry: &sync.Mutex{}}}
}

// Start registers the cron job and performs an initial update check.
func (u *Updater) Start(ctx context.Context) error {
	if !u.cfg.AutoUpdate {
		return nil
	}
	u.cron = cron.New()
	if _, err := u.cron.AddFunc(u.cfg.UpdateInterval, func() { u.UpdateAll(ctx) }); err != nil {
		return err
	}
	u.cron.Start()
	u.UpdateAll(ctx)
	return nil
}

func (u *Updater) Stop() {
	if u.cron != nil {
		ctx := u.cron.Stop()
		<-ctx.Done()
	}
}

func (u *Updater) UpdateAll(ctx context.Context) {
	for _, item := range []struct {
		kind geoip.Kind
		url  string
	}{{geoip.KindASN, u.cfg.MaxMindASNURL}, {geoip.KindCity, u.cfg.MaxMindCityURL}, {geoip.KindCountry, u.cfg.MaxMindCountryURL}} {
		if item.url == "" {
			continue
		}
		if err := u.Update(ctx, item.kind, item.url); err != nil {
			u.log.Warn("geoip database update failed", "database", item.kind, "error", err)
		}
	}
}

func (u *Updater) Update(ctx context.Context, kind geoip.Kind, url string) error {
	lock := u.locks[kind]
	if !lock.TryLock() {
		return nil
	}
	defer lock.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	metaPath := u.metadataPath(kind)
	previousMeta := u.readMetadata(metaPath)
	if previousMeta.ETag != "" {
		req.Header.Set("If-None-Match", previousMeta.ETag)
	}
	if previousMeta.LastModified != "" {
		req.Header.Set("If-Modified-Since", previousMeta.LastModified)
	}
	// Conditional headers avoid downloading a database that the server knows is unchanged.
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(u.cfg.DataDir, ".geoip-download-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err = io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	mmdbPath, cleanup, err := extractMMDB(tmpPath, u.cfg.DataDir, filepath.Base(u.cfg.DatabasePath(string(kind))))
	if err != nil {
		return err
	}
	defer cleanup()
	reader, err := maxminddb.Open(mmdbPath)
	if err != nil {
		return fmt.Errorf("validate mmdb: %w", err)
	}
	_ = reader.Close()
	// Hash the extracted MMDB rather than the archive so different archive metadata
	// cannot trigger an unnecessary database reload.
	newHash := hashFile(mmdbPath)
	if newHash == "" {
		return fmt.Errorf("calculate mmdb sha256: empty hash")
	}
	destination := u.cfg.DatabasePath(string(kind))
	if previousMeta.SHA256 == "" && geoip.FileExists(destination) {
		previousMeta.SHA256 = hashFile(destination)
	}
	if previousMeta.SHA256 == newHash && geoip.FileExists(destination) {
		if err := u.writeMetadata(metaPath, metadata{ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"), SHA256: newHash}); err != nil {
			u.log.Warn("write geoip update metadata failed", "database", kind, "error", err)
		}
		return nil
	}
	if err := os.Rename(mmdbPath, destination); err != nil {
		return err
	}
	if err := u.manager.Load(kind, destination); err != nil {
		return fmt.Errorf("load replaced mmdb: %w", err)
	}
	if err := u.writeMetadata(metaPath, metadata{ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"), SHA256: newHash}); err != nil {
		u.log.Warn("write geoip update metadata failed", "database", kind, "error", err)
	}
	u.log.Info("geoip database updated", "database", kind, "sha256", newHash)
	return nil
}

func (u *Updater) metadataPath(kind geoip.Kind) string {
	return filepath.Join(u.cfg.DataDir, ".GeoLite2-"+strings.ToUpper(string(kind))+".meta.json")
}

// readMetadata returns an empty value when the sidecar is missing or invalid.
func (u *Updater) readMetadata(path string) metadata {
	data, err := os.ReadFile(path)
	if err != nil {
		return metadata{}
	}
	var result metadata
	if err := json.Unmarshal(data, &result); err != nil {
		return metadata{}
	}
	return result
}

func (u *Updater) writeMetadata(path string, value metadata) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(u.cfg.DataDir, ".geoip-meta-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// extractMMDB accepts a direct MMDB file or extracts the requested file from a tar.gz archive.
func extractMMDB(source, dir, wanted string) (string, func(), error) {
	file, err := os.Open(source)
	if err != nil {
		return "", func() {}, err
	}
	defer func() { _ = file.Close() }()
	magic := make([]byte, 2)
	if _, err := io.ReadFull(file, magic); err != nil {
		return "", func() {}, err
	}
	if magic[0] != 0x1f || magic[1] != 0x8b {
		return source, func() {}, nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", func() {}, err
	}
	gz, err := gzip.NewReader(file)
	if err != nil {
		return "", func() {}, fmt.Errorf("read gzip archive: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tarReader := tar.NewReader(gz)
	for {
		header, readErr := tarReader.Next()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", func() {}, readErr
		}
		if header.Typeflag != tar.TypeReg || !strings.HasSuffix(header.Name, wanted) {
			continue
		}
		out, err := os.CreateTemp(dir, ".geoip-mmdb-*")
		if err != nil {
			return "", func() {}, err
		}
		path := out.Name()
		if _, err = io.Copy(out, tarReader); err != nil {
			_ = out.Close()
			_ = os.Remove(path)
			return "", func() {}, err
		}
		if err = out.Close(); err != nil {
			_ = os.Remove(path)
			return "", func() {}, err
		}
		return path, func() { _ = os.Remove(path) }, nil
	}
	return "", func() {}, fmt.Errorf("database %s not found in archive", wanted)
}

func hashFile(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}
