package r18

import (
	"errors"
	"net/http"
	"time"
)

var (
	ErrNotReady       = errors.New("r18 local database is not ready")
	ErrNotFound       = errors.New("r18 video not found")
	ErrSyncInProgress = errors.New("r18 database sync is already in progress")
)

type Config struct {
	Directory     string
	DumpURL       string
	ProxyURL      string
	Interval      time.Duration
	SyncTimeout   time.Duration
	SyncOnStart   bool
	KeepSnapshots int
	HTTPClient    *http.Client
}

type Status struct {
	Enabled         bool             `json:"enabled"`
	Ready           bool             `json:"ready"`
	Syncing         bool             `json:"syncing"`
	Version         string           `json:"version,omitempty"`
	RemoteVersion   string           `json:"remote_version,omitempty"`
	DatabaseFile    string           `json:"database_file,omitempty"`
	ETag            string           `json:"etag,omitempty"`
	LastModified    string           `json:"last_modified,omitempty"`
	ContentLength   int64            `json:"content_length,omitempty"`
	DownloadedBytes int64            `json:"downloaded_bytes,omitempty"`
	Rows            map[string]int64 `json:"rows,omitempty"`
	LastCheckedAt   *time.Time       `json:"last_checked_at,omitempty"`
	LastSyncedAt    *time.Time       `json:"last_synced_at,omitempty"`
	NextSyncAt      *time.Time       `json:"next_sync_at,omitempty"`
	LastError       string           `json:"last_error,omitempty"`
}

type SyncResult struct {
	Updated bool   `json:"updated"`
	Version string `json:"version"`
}

type Entity struct {
	ID         int64  `json:"id"`
	Name       string `json:"name,omitempty"`
	NameEN     string `json:"name_en,omitempty"`
	NameJA     string `json:"name_ja,omitempty"`
	NameKana   string `json:"name_kana,omitempty"`
	NameKanji  string `json:"name_kanji,omitempty"`
	NameRomaji string `json:"name_romaji,omitempty"`
}

type Person struct {
	ID         int64  `json:"id"`
	NameKana   string `json:"name_kana,omitempty"`
	NameKanji  string `json:"name_kanji,omitempty"`
	NameRomaji string `json:"name_romaji,omitempty"`
	ImageURL   string `json:"image_url,omitempty"`
	Ordinality int    `json:"ordinality,omitempty"`
}

type Category struct {
	ID     int64  `json:"id"`
	NameEN string `json:"name_en,omitempty"`
	NameJA string `json:"name_ja,omitempty"`
}

type GalleryImage struct {
	Full  string `json:"full,omitempty"`
	Thumb string `json:"thumb,omitempty"`
}

type Video struct {
	ContentID      string         `json:"content_id"`
	DVDID          string         `json:"dvd_id,omitempty"`
	TitleEN        string         `json:"title_en,omitempty"`
	TitleJA        string         `json:"title_ja,omitempty"`
	CommentEN      string         `json:"comment_en,omitempty"`
	CommentJA      string         `json:"comment_ja,omitempty"`
	RuntimeMins    int            `json:"runtime_mins,omitempty"`
	ReleaseDate    string         `json:"release_date,omitempty"`
	SampleURL      string         `json:"sample_url,omitempty"`
	JacketFullURL  string         `json:"jacket_full_url,omitempty"`
	JacketThumbURL string         `json:"jacket_thumb_url,omitempty"`
	ServiceCode    string         `json:"service_code,omitempty"`
	Site           *Entity        `json:"site,omitempty"`
	Maker          *Entity        `json:"maker,omitempty"`
	Label          *Entity        `json:"label,omitempty"`
	Series         *Entity        `json:"series,omitempty"`
	Actors         []Person       `json:"actors"`
	Actresses      []Person       `json:"actresses"`
	Authors        []Person       `json:"authors"`
	Directors      []Person       `json:"directors"`
	Categories     []Category     `json:"categories"`
	Gallery        []GalleryImage `json:"gallery"`
}
