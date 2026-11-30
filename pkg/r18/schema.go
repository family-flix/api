package r18

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type table_spec struct {
	columns []string
}

var imported_tables = map[string]table_spec{
	"derived_actor": {
		columns: []string{"id", "name_kanji", "name_kana"},
	},
	"derived_actress": {
		columns: []string{"id", "name_romaji", "image_url", "name_kanji", "name_kana"},
	},
	"derived_author": {
		columns: []string{"id", "name_kanji", "name_kana"},
	},
	"derived_category": {
		columns: []string{"id", "name_en", "name_ja"},
	},
	"derived_director": {
		columns: []string{"id", "name_kanji", "name_kana", "name_romaji"},
	},
	"derived_label": {
		columns: []string{"id", "name_en", "name_ja"},
	},
	"derived_maker": {
		columns: []string{"id", "name_en", "name_ja"},
	},
	"derived_series": {
		columns: []string{"id", "name_en", "name_ja"},
	},
	"derived_site": {
		columns: []string{"id", "name"},
	},
	"derived_video": {
		columns: []string{
			"content_id", "dvd_id", "title_en", "title_ja", "comment_en", "comment_ja",
			"runtime_mins", "release_date", "sample_url", "maker_id", "label_id", "series_id",
			"jacket_full_url", "jacket_thumb_url", "gallery_full_first", "gallery_full_last",
			"gallery_thumb_first", "gallery_thumb_last", "site_id", "service_code",
		},
	},
	"derived_video_actor": {
		columns: []string{"content_id", "actor_id", "ordinality", "release_date"},
	},
	"derived_video_actress": {
		columns: []string{"content_id", "actress_id", "ordinality", "release_date"},
	},
	"derived_video_author": {
		columns: []string{"content_id", "author_id"},
	},
	"derived_video_category": {
		columns: []string{"content_id", "category_id", "release_date"},
	},
	"derived_video_director": {
		columns: []string{"content_id", "director_id"},
	},
}

const sqlite_schema = `
PRAGMA journal_mode = OFF;
PRAGMA synchronous = OFF;
PRAGMA temp_store = MEMORY;
PRAGMA locking_mode = EXCLUSIVE;

CREATE TABLE derived_actor (
    id INTEGER NOT NULL,
    name_kanji TEXT,
    name_kana TEXT
);
CREATE TABLE derived_actress (
    id INTEGER NOT NULL,
    name_romaji TEXT,
    image_url TEXT,
    name_kanji TEXT,
    name_kana TEXT
);
CREATE TABLE derived_author (
    id INTEGER NOT NULL,
    name_kanji TEXT,
    name_kana TEXT
);
CREATE TABLE derived_category (
    id INTEGER NOT NULL,
    name_en TEXT,
    name_ja TEXT
);
CREATE TABLE derived_director (
    id INTEGER NOT NULL,
    name_kanji TEXT,
    name_kana TEXT,
    name_romaji TEXT
);
CREATE TABLE derived_label (
    id INTEGER NOT NULL,
    name_en TEXT,
    name_ja TEXT
);
CREATE TABLE derived_maker (
    id INTEGER NOT NULL,
    name_en TEXT,
    name_ja TEXT
);
CREATE TABLE derived_series (
    id INTEGER NOT NULL,
    name_en TEXT,
    name_ja TEXT
);
CREATE TABLE derived_site (
    id INTEGER NOT NULL,
    name TEXT NOT NULL
);
CREATE TABLE derived_video (
    content_id TEXT NOT NULL,
    dvd_id TEXT,
    title_en TEXT,
    title_ja TEXT,
    comment_en TEXT,
    comment_ja TEXT,
    runtime_mins INTEGER,
    release_date TEXT,
    sample_url TEXT,
    maker_id INTEGER,
    label_id INTEGER,
    series_id INTEGER,
    jacket_full_url TEXT,
    jacket_thumb_url TEXT,
    gallery_full_first TEXT,
    gallery_full_last TEXT,
    gallery_thumb_first TEXT,
    gallery_thumb_last TEXT,
    site_id INTEGER NOT NULL,
    service_code TEXT NOT NULL
);
CREATE TABLE derived_video_actor (
    content_id TEXT NOT NULL,
    actor_id INTEGER NOT NULL,
    ordinality INTEGER,
    release_date TEXT
);
CREATE TABLE derived_video_actress (
    content_id TEXT NOT NULL,
    actress_id INTEGER NOT NULL,
    ordinality INTEGER,
    release_date TEXT
);
CREATE TABLE derived_video_author (
    content_id TEXT NOT NULL,
    author_id INTEGER NOT NULL
);
CREATE TABLE derived_video_category (
    content_id TEXT NOT NULL,
    category_id INTEGER NOT NULL,
    release_date TEXT
);
CREATE TABLE derived_video_director (
    content_id TEXT NOT NULL,
    director_id INTEGER NOT NULL
);
`

var sqlite_indexes = []string{
	"CREATE INDEX idx_derived_video_content_id ON derived_video(content_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_dvd_id ON derived_video(dvd_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_dvd_id_normalized ON derived_video(UPPER(REPLACE(REPLACE(dvd_id, '-', ''), ' ', '')))",
	"CREATE INDEX idx_derived_actor_id ON derived_actor(id)",
	"CREATE INDEX idx_derived_actress_id ON derived_actress(id)",
	"CREATE INDEX idx_derived_author_id ON derived_author(id)",
	"CREATE INDEX idx_derived_category_id ON derived_category(id)",
	"CREATE INDEX idx_derived_director_id ON derived_director(id)",
	"CREATE INDEX idx_derived_label_id ON derived_label(id)",
	"CREATE INDEX idx_derived_maker_id ON derived_maker(id)",
	"CREATE INDEX idx_derived_series_id ON derived_series(id)",
	"CREATE INDEX idx_derived_site_id ON derived_site(id)",
	"CREATE INDEX idx_derived_video_actor_content ON derived_video_actor(content_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_actress_content ON derived_video_actress(content_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_author_content ON derived_video_author(content_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_category_content ON derived_video_category(content_id COLLATE NOCASE)",
	"CREATE INDEX idx_derived_video_director_content ON derived_video_director(content_id COLLATE NOCASE)",
}

func create_schema(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, sqlite_schema); err != nil {
		return fmt.Errorf("create local r18 schema: %w", err)
	}
	return nil
}

func create_indexes(ctx context.Context, db *sql.DB) error {
	for _, statement := range sqlite_indexes {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("create local r18 index: %w", err)
		}
	}
	return nil
}

func selected_columns(table_name string, dump_columns []string) ([]int, []string, error) {
	spec, ok := imported_tables[table_name]
	if !ok {
		return nil, nil, nil
	}

	allowed := make(map[string]struct{}, len(spec.columns))
	for _, column_name := range spec.columns {
		allowed[column_name] = struct{}{}
	}

	indices := make([]int, 0, len(dump_columns))
	columns := make([]string, 0, len(dump_columns))
	for index, column_name := range dump_columns {
		if _, exists := allowed[column_name]; exists {
			indices = append(indices, index)
			columns = append(columns, column_name)
		}
	}
	if len(columns) == 0 {
		return nil, nil, fmt.Errorf("r18 table %s has no recognized columns", table_name)
	}

	missing := make([]string, 0)
	available := make(map[string]struct{}, len(columns))
	for _, column_name := range columns {
		available[column_name] = struct{}{}
	}
	for _, required_column := range required_columns(table_name) {
		if _, exists := available[required_column]; !exists {
			missing = append(missing, required_column)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, nil, fmt.Errorf("r18 table %s is missing required columns: %s", table_name, strings.Join(missing, ", "))
	}
	return indices, columns, nil
}

func required_columns(table_name string) []string {
	switch table_name {
	case "derived_video":
		return []string{"content_id", "site_id", "service_code"}
	case "derived_video_actor":
		return []string{"content_id", "actor_id"}
	case "derived_video_actress":
		return []string{"content_id", "actress_id"}
	case "derived_video_author":
		return []string{"content_id", "author_id"}
	case "derived_video_category":
		return []string{"content_id", "category_id"}
	case "derived_video_director":
		return []string{"content_id", "director_id"}
	default:
		return []string{"id"}
	}
}
