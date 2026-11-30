package r18config

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/family-flix/api/internal/config"
	"github.com/family-flix/api/pkg/r18"
)

func Load(app_config *config.Config) (bool, r18.Config, error) {
	enabled := app_config.GetBool("r18.enabled")
	directory := app_config.GetString("r18.directory")
	if directory == "" {
		directory = filepath.Join("data", "r18")
	}
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(app_config.BaseDir, directory)
	}

	interval, err := parse_duration(app_config.GetString("r18.sync_interval"), 24*time.Hour)
	if err != nil {
		return false, r18.Config{}, fmt.Errorf("parse r18.sync_interval: %w", err)
	}
	sync_timeout, err := parse_duration(app_config.GetString("r18.sync_timeout"), 3*time.Hour)
	if err != nil {
		return false, r18.Config{}, fmt.Errorf("parse r18.sync_timeout: %w", err)
	}

	sync_on_start := true
	if app_config.Get("r18.sync_on_start") != nil {
		sync_on_start = app_config.GetBool("r18.sync_on_start")
	}
	keep_snapshots := app_config.GetInt("r18.keep_snapshots")
	if keep_snapshots <= 0 {
		keep_snapshots = 2
	}

	return enabled, r18.Config{
		Directory:     directory,
		DumpURL:       app_config.GetString("r18.dump_url"),
		ProxyURL:      app_config.GetString("r18.proxy"),
		Interval:      interval,
		SyncTimeout:   sync_timeout,
		SyncOnStart:   sync_on_start,
		KeepSnapshots: keep_snapshots,
	}, nil
}

func parse_duration(value string, fallback time.Duration) (time.Duration, error) {
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, err
	}
	if duration <= 0 {
		return 0, fmt.Errorf("duration must be greater than zero")
	}
	return duration, nil
}
