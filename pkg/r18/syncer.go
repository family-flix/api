package r18

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	_ "github.com/glebarez/go-sqlite"
)

const (
	default_dump_url       = "https://r18.dev/dumps/latest"
	default_sync_interval  = 24 * time.Hour
	default_sync_timeout   = 3 * time.Hour
	default_keep_snapshots = 2
	manifest_filename      = "r18-manifest.json"
)

type manifest struct {
	Version       string           `json:"version"`
	SourceURL     string           `json:"source_url"`
	ETag          string           `json:"etag,omitempty"`
	LastModified  string           `json:"last_modified,omitempty"`
	ContentLength int64            `json:"content_length,omitempty"`
	DatabaseFile  string           `json:"database_file"`
	SyncedAt      time.Time        `json:"synced_at"`
	Rows          map[string]int64 `json:"rows"`
}

type remote_dump struct {
	version        string
	url            string
	etag           string
	last_modified  string
	content_length int64
}

type Store struct {
	config      Config
	http_client *http.Client

	db_mu            sync.RWMutex
	db               *sql.DB
	current_manifest manifest

	status_mu sync.RWMutex
	status    Status

	sync_gate chan struct{}
}

type progress_reader struct {
	reader       io.Reader
	store        *Store
	read_bytes   int64
	last_publish time.Time
}

func NewStore(config Config) (*Store, error) {
	config = with_config_defaults(config)
	if err := os.MkdirAll(config.Directory, 0755); err != nil {
		return nil, fmt.Errorf("create r18 data directory: %w", err)
	}
	cleanup_temporary_files(config.Directory)

	http_client := config.HTTPClient
	if http_client == nil {
		var err error
		http_client, err = build_http_client(config.ProxyURL)
		if err != nil {
			return nil, err
		}
	}

	store := &Store{
		config:      config,
		http_client: http_client,
		status: Status{
			Enabled: true,
			Rows:    make(map[string]int64),
		},
		sync_gate: make(chan struct{}, 1),
	}
	if err := store.load_local_database(); err != nil {
		return nil, err
	}
	if store.current_manifest.DatabaseFile != "" {
		store.cleanup_snapshots(store.current_manifest.DatabaseFile)
	}
	return store, nil
}

func (store *Store) Run(ctx context.Context) {
	if store.config.SyncOnStart {
		_, _ = store.Sync(ctx)
	}

	for {
		next_sync_at := time.Now().Add(store.config.Interval)
		store.set_next_sync(next_sync_at)
		timer := time.NewTimer(time.Until(next_sync_at))
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			store.clear_next_sync()
			_, _ = store.Sync(ctx)
		}
	}
}

func (store *Store) StartSync(ctx context.Context) error {
	if !store.try_acquire_sync() {
		return ErrSyncInProgress
	}
	store.begin_sync()
	go func() {
		defer store.release_sync()
		_, _ = store.sync_with_timeout(ctx)
	}()
	return nil
}

func (store *Store) Sync(ctx context.Context) (SyncResult, error) {
	if !store.try_acquire_sync() {
		return SyncResult{}, ErrSyncInProgress
	}
	defer store.release_sync()
	return store.sync_with_timeout(ctx)
}

func (store *Store) Status() Status {
	store.status_mu.RLock()
	defer store.status_mu.RUnlock()
	status := store.status
	status.Rows = clone_row_counts(store.status.Rows)
	return status
}

func (store *Store) Close() error {
	store.db_mu.Lock()
	defer store.db_mu.Unlock()
	if store.db == nil {
		return nil
	}
	err := store.db.Close()
	store.db = nil
	return err
}

func (reader *progress_reader) Read(buffer []byte) (int, error) {
	read_count, err := reader.reader.Read(buffer)
	reader.read_bytes += int64(read_count)
	now := time.Now()
	if now.Sub(reader.last_publish) >= time.Second || err != nil {
		reader.store.set_downloaded_bytes(reader.read_bytes)
		reader.last_publish = now
	}
	return read_count, err
}

func with_config_defaults(config Config) Config {
	if config.Directory == "" {
		config.Directory = filepath.Join("data", "r18")
	}
	if config.DumpURL == "" {
		config.DumpURL = default_dump_url
	}
	if config.Interval <= 0 {
		config.Interval = default_sync_interval
	}
	if config.SyncTimeout <= 0 {
		config.SyncTimeout = default_sync_timeout
	}
	if config.KeepSnapshots <= 0 {
		config.KeepSnapshots = default_keep_snapshots
	}
	return config
}

func build_http_client(proxy_url string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 45 * time.Second
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.IdleConnTimeout = 90 * time.Second
	if proxy_url != "" {
		parsed_proxy, err := url.Parse(proxy_url)
		if err != nil {
			return nil, fmt.Errorf("parse r18 proxy URL: %w", err)
		}
		transport.Proxy = http.ProxyURL(parsed_proxy)
	}
	return &http.Client{Transport: transport}, nil
}

func (store *Store) sync_with_timeout(ctx context.Context) (result SyncResult, result_err error) {
	sync_ctx, cancel := context.WithTimeout(ctx, store.config.SyncTimeout)
	defer cancel()
	store.begin_sync()
	defer func() {
		store.finish_sync(result_err)
	}()

	remote, err := store.inspect_remote(sync_ctx)
	if err != nil {
		return SyncResult{}, err
	}
	store.mark_checked(remote)
	if store.remote_is_current(remote) {
		return SyncResult{Updated: false, Version: remote.version}, nil
	}

	new_manifest, database_path, err := store.download_and_import(sync_ctx, remote)
	if err != nil {
		return SyncResult{}, err
	}
	if err := store.activate_database(database_path, new_manifest); err != nil {
		return SyncResult{}, err
	}
	store.cleanup_snapshots(new_manifest.DatabaseFile)
	return SyncResult{Updated: true, Version: new_manifest.Version}, nil
}

func (store *Store) inspect_remote(ctx context.Context) (remote_dump, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, store.config.DumpURL, nil)
	if err != nil {
		return remote_dump{}, fmt.Errorf("create r18 dump HEAD request: %w", err)
	}
	set_request_headers(request)
	response, err := store.http_client.Do(request)
	if err != nil {
		return remote_dump{}, fmt.Errorf("inspect r18 dump: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return remote_dump{}, fmt.Errorf("inspect r18 dump: unexpected HTTP status %s", response.Status)
	}
	return remote_from_response(response), nil
}

func (store *Store) download_and_import(ctx context.Context, inspected remote_dump) (result_manifest manifest, result_path string, result_err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, store.config.DumpURL, nil)
	if err != nil {
		return manifest{}, "", fmt.Errorf("create r18 dump GET request: %w", err)
	}
	set_request_headers(request)
	response, err := store.http_client.Do(request)
	if err != nil {
		return manifest{}, "", fmt.Errorf("download r18 dump: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return manifest{}, "", fmt.Errorf("download r18 dump: unexpected HTTP status %s", response.Status)
	}

	remote := remote_from_response(response)
	if remote.version == "" {
		remote = inspected
	}
	store.mark_checked(remote)

	temporary_file, err := os.CreateTemp(store.config.Directory, "r18-import-*.sqlite.tmp")
	if err != nil {
		return manifest{}, "", fmt.Errorf("create temporary r18 database: %w", err)
	}
	temporary_path := temporary_file.Name()
	if err := temporary_file.Close(); err != nil {
		return manifest{}, "", fmt.Errorf("close temporary r18 database: %w", err)
	}
	keep_temporary := false
	defer func() {
		if !keep_temporary {
			_ = os.Remove(temporary_path)
		}
	}()

	build_db, err := open_database(temporary_path, false)
	if err != nil {
		return manifest{}, "", err
	}
	build_open := true
	defer func() {
		if build_open {
			_ = build_db.Close()
		}
	}()
	if err := create_schema(ctx, build_db); err != nil {
		return manifest{}, "", err
	}

	compressed_reader := &progress_reader{reader: response.Body, store: store}
	gzip_reader, err := gzip.NewReader(compressed_reader)
	if err != nil {
		return manifest{}, "", fmt.Errorf("open r18 gzip dump: %w", err)
	}
	row_counts, err := import_dump(ctx, build_db, gzip_reader)
	close_err := gzip_reader.Close()
	if err != nil {
		return manifest{}, "", err
	}
	if close_err != nil {
		return manifest{}, "", fmt.Errorf("close r18 gzip dump: %w", close_err)
	}
	if err := create_indexes(ctx, build_db); err != nil {
		return manifest{}, "", err
	}
	if err := validate_database(ctx, build_db); err != nil {
		return manifest{}, "", err
	}
	if err := build_db.Close(); err != nil {
		return manifest{}, "", fmt.Errorf("close imported r18 database: %w", err)
	}
	build_open = false

	version := remote.version
	if version == "" {
		version = time.Now().UTC().Format("20060102T150405Z")
	}
	final_filename := fmt.Sprintf("r18-%s-%d.sqlite", sanitize_filename(version), time.Now().UnixNano())
	final_path := filepath.Join(store.config.Directory, final_filename)
	if err := os.Rename(temporary_path, final_path); err != nil {
		return manifest{}, "", fmt.Errorf("publish imported r18 database: %w", err)
	}
	keep_temporary = true
	if err := os.Chmod(final_path, 0644); err != nil {
		_ = os.Remove(final_path)
		return manifest{}, "", fmt.Errorf("set r18 database permissions: %w", err)
	}

	new_manifest := manifest{
		Version:       version,
		SourceURL:     remote.url,
		ETag:          remote.etag,
		LastModified:  remote.last_modified,
		ContentLength: remote.content_length,
		DatabaseFile:  final_filename,
		SyncedAt:      time.Now().UTC(),
		Rows:          row_counts,
	}
	return new_manifest, final_path, nil
}

func (store *Store) activate_database(database_path string, new_manifest manifest) error {
	new_db, err := open_database(database_path, true)
	if err != nil {
		return err
	}
	if err := new_db.Ping(); err != nil {
		_ = new_db.Close()
		return fmt.Errorf("open imported r18 database: %w", err)
	}
	if err := store.save_manifest(new_manifest); err != nil {
		_ = new_db.Close()
		return err
	}

	store.db_mu.Lock()
	old_db := store.db
	store.db = new_db
	store.current_manifest = new_manifest
	store.db_mu.Unlock()
	if old_db != nil {
		_ = old_db.Close()
	}
	store.mark_ready(new_manifest)
	return nil
}

func (store *Store) load_local_database() error {
	manifest_path := filepath.Join(store.config.Directory, manifest_filename)
	manifest_data, err := os.ReadFile(manifest_path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read r18 manifest: %w", err)
	}

	var saved_manifest manifest
	if err := json.Unmarshal(manifest_data, &saved_manifest); err != nil {
		return fmt.Errorf("decode r18 manifest: %w", err)
	}
	if saved_manifest.DatabaseFile == "" || filepath.Base(saved_manifest.DatabaseFile) != saved_manifest.DatabaseFile {
		return fmt.Errorf("invalid r18 database filename in manifest")
	}
	database_path := filepath.Join(store.config.Directory, saved_manifest.DatabaseFile)
	local_db, err := open_database(database_path, true)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := local_db.Ping(); err != nil {
		_ = local_db.Close()
		return fmt.Errorf("ping local r18 database: %w", err)
	}
	store.db = local_db
	store.current_manifest = saved_manifest
	store.mark_ready(saved_manifest)
	return nil
}

func (store *Store) save_manifest(new_manifest manifest) error {
	temporary_file, err := os.CreateTemp(store.config.Directory, "r18-manifest-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temporary r18 manifest: %w", err)
	}
	temporary_path := temporary_file.Name()
	defer os.Remove(temporary_path)

	encoder := json.NewEncoder(temporary_file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(new_manifest); err != nil {
		_ = temporary_file.Close()
		return fmt.Errorf("encode r18 manifest: %w", err)
	}
	if err := temporary_file.Sync(); err != nil {
		_ = temporary_file.Close()
		return fmt.Errorf("sync r18 manifest: %w", err)
	}
	if err := temporary_file.Close(); err != nil {
		return fmt.Errorf("close r18 manifest: %w", err)
	}

	manifest_path := filepath.Join(store.config.Directory, manifest_filename)
	if err := os.Rename(temporary_path, manifest_path); err != nil {
		if runtime.GOOS != "windows" {
			return fmt.Errorf("publish r18 manifest: %w", err)
		}
		if remove_err := os.Remove(manifest_path); remove_err != nil && !os.IsNotExist(remove_err) {
			return fmt.Errorf("replace r18 manifest: %w", remove_err)
		}
		if err := os.Rename(temporary_path, manifest_path); err != nil {
			return fmt.Errorf("publish r18 manifest: %w", err)
		}
	}
	return nil
}

func (store *Store) remote_is_current(remote remote_dump) bool {
	store.db_mu.RLock()
	defer store.db_mu.RUnlock()
	if store.db == nil || store.current_manifest.Version == "" {
		return false
	}
	current := store.current_manifest
	if current.Version != remote.version {
		return false
	}
	if current.ETag != "" && remote.etag != "" {
		return current.ETag == remote.etag
	}
	if current.ContentLength > 0 && remote.content_length > 0 && current.ContentLength != remote.content_length {
		return false
	}
	if current.LastModified != "" && remote.last_modified != "" {
		return current.LastModified == remote.last_modified
	}
	return true
}

func remote_from_response(response *http.Response) remote_dump {
	final_url := response.Request.URL.String()
	filename := filepath.Base(response.Request.URL.Path)
	version := strings.TrimSuffix(strings.TrimSuffix(filename, ".gz"), ".sql")
	content_length := response.ContentLength
	if content_length < 0 {
		content_length = 0
	}
	return remote_dump{
		version:        version,
		url:            final_url,
		etag:           response.Header.Get("ETag"),
		last_modified:  response.Header.Get("Last-Modified"),
		content_length: content_length,
	}
}

func set_request_headers(request *http.Request) {
	request.Header.Set("Accept", "application/sql, application/gzip, application/octet-stream")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "FamilyFlix-R18-Sync/1.0")
}

func open_database(database_path string, read_only bool) (*sql.DB, error) {
	absolute_path, err := filepath.Abs(database_path)
	if err != nil {
		return nil, fmt.Errorf("resolve r18 database path: %w", err)
	}
	if read_only {
		if _, err := os.Stat(absolute_path); err != nil {
			return nil, err
		}
	}
	database_url := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute_path)}).String()
	if read_only {
		database_url += "?mode=ro"
	}
	db, err := sql.Open("sqlite", database_url)
	if err != nil {
		return nil, fmt.Errorf("open r18 SQLite database: %w", err)
	}
	if read_only {
		db.SetMaxOpenConns(8)
	} else {
		db.SetMaxOpenConns(1)
	}
	return db, nil
}

func validate_database(ctx context.Context, db *sql.DB) error {
	var video_count int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM derived_video").Scan(&video_count); err != nil {
		return fmt.Errorf("validate r18 video count: %w", err)
	}
	if video_count == 0 {
		return fmt.Errorf("validate r18 database: no videos imported")
	}
	var integrity_result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity_result); err != nil {
		return fmt.Errorf("validate r18 database integrity: %w", err)
	}
	if integrity_result != "ok" {
		return fmt.Errorf("validate r18 database integrity: %s", integrity_result)
	}
	return nil
}

func sanitize_filename(value string) string {
	var builder strings.Builder
	for _, character := range value {
		if unicode.IsLetter(character) || unicode.IsDigit(character) || character == '-' || character == '_' || character == '.' {
			builder.WriteRune(character)
		} else {
			builder.WriteByte('_')
		}
	}
	result := strings.Trim(builder.String(), "._-")
	if result == "" {
		return "snapshot"
	}
	return result
}

func (store *Store) cleanup_snapshots(active_filename string) {
	entries, err := os.ReadDir(store.config.Directory)
	if err != nil {
		return
	}
	type snapshot_file struct {
		name     string
		modified time.Time
	}
	snapshots := make([]snapshot_file, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "r18-") || !strings.HasSuffix(entry.Name(), ".sqlite") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		snapshots = append(snapshots, snapshot_file{name: entry.Name(), modified: info.ModTime()})
	}
	sort.Slice(snapshots, func(left_index, right_index int) bool {
		return snapshots[left_index].modified.After(snapshots[right_index].modified)
	})
	remaining_old_snapshots := store.config.KeepSnapshots - 1
	for _, snapshot := range snapshots {
		if snapshot.name == active_filename {
			continue
		}
		if remaining_old_snapshots > 0 {
			remaining_old_snapshots--
			continue
		}
		_ = os.Remove(filepath.Join(store.config.Directory, snapshot.name))
	}
}

func cleanup_temporary_files(directory string) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		if !strings.HasPrefix(entry.Name(), "r18-import-") && !strings.HasPrefix(entry.Name(), "r18-manifest-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		_ = os.Remove(filepath.Join(directory, entry.Name()))
	}
}

func (store *Store) try_acquire_sync() bool {
	select {
	case store.sync_gate <- struct{}{}:
		return true
	default:
		return false
	}
}

func (store *Store) release_sync() {
	<-store.sync_gate
}

func (store *Store) begin_sync() {
	store.status_mu.Lock()
	store.status.Syncing = true
	store.status.LastError = ""
	store.status.DownloadedBytes = 0
	store.status_mu.Unlock()
}

func (store *Store) finish_sync(sync_err error) {
	store.status_mu.Lock()
	store.status.Syncing = false
	if sync_err != nil {
		store.status.LastError = sync_err.Error()
	}
	store.status_mu.Unlock()
}

func (store *Store) mark_checked(remote remote_dump) {
	now := time.Now().UTC()
	store.status_mu.Lock()
	store.status.LastCheckedAt = &now
	store.status.RemoteVersion = remote.version
	store.status.ETag = remote.etag
	store.status.LastModified = remote.last_modified
	store.status.ContentLength = remote.content_length
	store.status_mu.Unlock()
}

func (store *Store) mark_ready(saved_manifest manifest) {
	synced_at := saved_manifest.SyncedAt
	store.status_mu.Lock()
	store.status.Ready = true
	store.status.Version = saved_manifest.Version
	store.status.RemoteVersion = saved_manifest.Version
	store.status.DatabaseFile = saved_manifest.DatabaseFile
	store.status.ETag = saved_manifest.ETag
	store.status.LastModified = saved_manifest.LastModified
	store.status.ContentLength = saved_manifest.ContentLength
	store.status.Rows = clone_row_counts(saved_manifest.Rows)
	store.status.LastSyncedAt = &synced_at
	store.status.LastError = ""
	store.status_mu.Unlock()
}

func (store *Store) set_downloaded_bytes(downloaded_bytes int64) {
	store.status_mu.Lock()
	store.status.DownloadedBytes = downloaded_bytes
	store.status_mu.Unlock()
}

func (store *Store) set_next_sync(next_sync_at time.Time) {
	store.status_mu.Lock()
	store.status.NextSyncAt = &next_sync_at
	store.status_mu.Unlock()
}

func (store *Store) clear_next_sync() {
	store.status_mu.Lock()
	store.status.NextSyncAt = nil
	store.status_mu.Unlock()
}

func clone_row_counts(source map[string]int64) map[string]int64 {
	if source == nil {
		return nil
	}
	clone := make(map[string]int64, len(source))
	for table_name, row_count := range source {
		clone[table_name] = row_count
	}
	return clone
}
