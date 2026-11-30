package r18

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

const video_query = `
SELECT
    v.content_id,
    COALESCE(v.dvd_id, ''),
    COALESCE(v.title_en, ''),
    COALESCE(v.title_ja, ''),
    COALESCE(v.comment_en, ''),
    COALESCE(v.comment_ja, ''),
    COALESCE(v.runtime_mins, 0),
    COALESCE(v.release_date, ''),
    COALESCE(v.sample_url, ''),
    COALESCE(v.jacket_full_url, ''),
    COALESCE(v.jacket_thumb_url, ''),
    COALESCE(v.gallery_full_first, ''),
    COALESCE(v.gallery_full_last, ''),
    COALESCE(v.gallery_thumb_first, ''),
    COALESCE(v.gallery_thumb_last, ''),
    v.service_code,
    m.id, COALESCE(m.name_en, ''), COALESCE(m.name_ja, ''),
    l.id, COALESCE(l.name_en, ''), COALESCE(l.name_ja, ''),
    se.id, COALESCE(se.name_en, ''), COALESCE(se.name_ja, ''),
    si.id, COALESCE(si.name, '')
FROM derived_video v
LEFT JOIN derived_maker m ON m.id = v.maker_id
LEFT JOIN derived_label l ON l.id = v.label_id
LEFT JOIN derived_series se ON se.id = v.series_id
LEFT JOIN derived_site si ON si.id = v.site_id
WHERE v.content_id = ? COLLATE NOCASE
   OR v.dvd_id = ? COLLATE NOCASE
   OR UPPER(REPLACE(REPLACE(v.dvd_id, '-', ''), ' ', '')) = ?
ORDER BY
    CASE WHEN v.content_id = ? COLLATE NOCASE THEN 0 ELSE 1 END,
    CASE v.service_code WHEN 'digital' THEN 0 WHEN 'mono' THEN 1 ELSE 2 END,
    v.release_date DESC
LIMIT 20
`

func (store *Store) Lookup(ctx context.Context, id string) ([]Video, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrNotFound
	}

	store.db_mu.RLock()
	defer store.db_mu.RUnlock()
	if store.db == nil {
		return nil, ErrNotReady
	}

	normalized_id := normalize_dvd_id(id)
	rows, err := store.db.QueryContext(ctx, video_query, id, id, normalized_id, id)
	if err != nil {
		return nil, fmt.Errorf("query local r18 videos: %w", err)
	}
	defer rows.Close()

	videos := make([]Video, 0)
	type gallery_bounds struct {
		full_first  string
		full_last   string
		thumb_first string
		thumb_last  string
	}
	bounds := make([]gallery_bounds, 0)
	for rows.Next() {
		var video Video
		var gallery gallery_bounds
		var maker_id sql.NullInt64
		var maker_name_en string
		var maker_name_ja string
		var label_id sql.NullInt64
		var label_name_en string
		var label_name_ja string
		var series_id sql.NullInt64
		var series_name_en string
		var series_name_ja string
		var site_id sql.NullInt64
		var site_name string
		if err := rows.Scan(
			&video.ContentID,
			&video.DVDID,
			&video.TitleEN,
			&video.TitleJA,
			&video.CommentEN,
			&video.CommentJA,
			&video.RuntimeMins,
			&video.ReleaseDate,
			&video.SampleURL,
			&video.JacketFullURL,
			&video.JacketThumbURL,
			&gallery.full_first,
			&gallery.full_last,
			&gallery.thumb_first,
			&gallery.thumb_last,
			&video.ServiceCode,
			&maker_id, &maker_name_en, &maker_name_ja,
			&label_id, &label_name_en, &label_name_ja,
			&series_id, &series_name_en, &series_name_ja,
			&site_id, &site_name,
		); err != nil {
			return nil, fmt.Errorf("scan local r18 video: %w", err)
		}
		if maker_id.Valid {
			video.Maker = &Entity{ID: maker_id.Int64, NameEN: maker_name_en, NameJA: maker_name_ja}
		}
		if label_id.Valid {
			video.Label = &Entity{ID: label_id.Int64, NameEN: label_name_en, NameJA: label_name_ja}
		}
		if series_id.Valid {
			video.Series = &Entity{ID: series_id.Int64, NameEN: series_name_en, NameJA: series_name_ja}
		}
		if site_id.Valid {
			video.Site = &Entity{ID: site_id.Int64, Name: site_name}
		}
		video.Actors = make([]Person, 0)
		video.Actresses = make([]Person, 0)
		video.Authors = make([]Person, 0)
		video.Directors = make([]Person, 0)
		video.Categories = make([]Category, 0)
		video.Gallery = make([]GalleryImage, 0)
		videos = append(videos, video)
		bounds = append(bounds, gallery)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate local r18 videos: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close local r18 video rows: %w", err)
	}
	if len(videos) == 0 {
		return nil, ErrNotFound
	}

	for index := range videos {
		video := &videos[index]
		video.Actors, err = query_people(ctx, store.db, actor_query, video.ContentID)
		if err != nil {
			return nil, err
		}
		video.Actresses, err = query_people(ctx, store.db, actress_query, video.ContentID)
		if err != nil {
			return nil, err
		}
		video.Authors, err = query_people(ctx, store.db, author_query, video.ContentID)
		if err != nil {
			return nil, err
		}
		video.Directors, err = query_people(ctx, store.db, director_query, video.ContentID)
		if err != nil {
			return nil, err
		}
		video.Categories, err = query_categories(ctx, store.db, video.ContentID)
		if err != nil {
			return nil, err
		}
		video.Gallery = build_gallery(bounds[index].full_first, bounds[index].full_last, bounds[index].thumb_first, bounds[index].thumb_last)
	}
	return videos, nil
}

const actor_query = `
SELECT a.id, COALESCE(a.name_kana, ''), COALESCE(a.name_kanji, ''), '', '', COALESCE(va.ordinality, 0)
FROM derived_video_actor va
JOIN derived_actor a ON a.id = va.actor_id
WHERE va.content_id = ? COLLATE NOCASE
ORDER BY COALESCE(va.ordinality, 2147483647), a.id
`

const actress_query = `
SELECT a.id, COALESCE(a.name_kana, ''), COALESCE(a.name_kanji, ''), COALESCE(a.name_romaji, ''), COALESCE(a.image_url, ''), COALESCE(va.ordinality, 0)
FROM derived_video_actress va
JOIN derived_actress a ON a.id = va.actress_id
WHERE va.content_id = ? COLLATE NOCASE
ORDER BY COALESCE(va.ordinality, 2147483647), a.id
`

const author_query = `
SELECT a.id, COALESCE(a.name_kana, ''), COALESCE(a.name_kanji, ''), '', '', 0
FROM derived_video_author va
JOIN derived_author a ON a.id = va.author_id
WHERE va.content_id = ? COLLATE NOCASE
ORDER BY a.id
`

const director_query = `
SELECT d.id, COALESCE(d.name_kana, ''), COALESCE(d.name_kanji, ''), COALESCE(d.name_romaji, ''), '', 0
FROM derived_video_director vd
JOIN derived_director d ON d.id = vd.director_id
WHERE vd.content_id = ? COLLATE NOCASE
ORDER BY d.id
`

func query_people(ctx context.Context, db *sql.DB, query string, content_id string) ([]Person, error) {
	rows, err := db.QueryContext(ctx, query, content_id)
	if err != nil {
		return nil, fmt.Errorf("query local r18 people: %w", err)
	}
	defer rows.Close()
	people := make([]Person, 0)
	for rows.Next() {
		var person Person
		if err := rows.Scan(&person.ID, &person.NameKana, &person.NameKanji, &person.NameRomaji, &person.ImageURL, &person.Ordinality); err != nil {
			return nil, fmt.Errorf("scan local r18 person: %w", err)
		}
		people = append(people, person)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate local r18 people: %w", err)
	}
	return people, nil
}

func query_categories(ctx context.Context, db *sql.DB, content_id string) ([]Category, error) {
	rows, err := db.QueryContext(ctx, `
SELECT c.id, COALESCE(c.name_en, ''), COALESCE(c.name_ja, '')
FROM derived_video_category vc
JOIN derived_category c ON c.id = vc.category_id
WHERE vc.content_id = ? COLLATE NOCASE
ORDER BY c.id
`, content_id)
	if err != nil {
		return nil, fmt.Errorf("query local r18 categories: %w", err)
	}
	defer rows.Close()
	categories := make([]Category, 0)
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.NameEN, &category.NameJA); err != nil {
			return nil, fmt.Errorf("scan local r18 category: %w", err)
		}
		categories = append(categories, category)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate local r18 categories: %w", err)
	}
	return categories, nil
}

func normalize_dvd_id(id string) string {
	var builder strings.Builder
	for _, character := range id {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			builder.WriteRune(unicode.ToUpper(character))
		}
	}
	return builder.String()
}

func build_gallery(full_first, full_last, thumb_first, thumb_last string) []GalleryImage {
	full_urls := expand_url_range(full_first, full_last)
	thumb_urls := expand_url_range(thumb_first, thumb_last)
	length := len(full_urls)
	if len(thumb_urls) > length {
		length = len(thumb_urls)
	}
	gallery := make([]GalleryImage, 0, length)
	for index := 0; index < length; index++ {
		image := GalleryImage{}
		if index < len(full_urls) {
			image.Full = full_urls[index]
		}
		if index < len(thumb_urls) {
			image.Thumb = thumb_urls[index]
		}
		gallery = append(gallery, image)
	}
	return gallery
}

func expand_url_range(first_url, last_url string) []string {
	if first_url == "" && last_url == "" {
		return []string{}
	}
	if first_url == "" {
		return []string{last_url}
	}
	if last_url == "" || first_url == last_url {
		return []string{first_url}
	}

	first_prefix, first_number, first_suffix, first_width, first_ok := split_last_number(first_url)
	last_prefix, last_number, last_suffix, _, last_ok := split_last_number(last_url)
	if !first_ok || !last_ok || first_prefix != last_prefix || first_suffix != last_suffix || last_number < first_number || last_number-first_number > 200 {
		return []string{first_url, last_url}
	}
	urls := make([]string, 0, last_number-first_number+1)
	for number := first_number; number <= last_number; number++ {
		formatted_number := strconv.Itoa(number)
		if first_width > 1 {
			formatted_number = fmt.Sprintf("%0*d", first_width, number)
		}
		urls = append(urls, first_prefix+formatted_number+first_suffix)
	}
	return urls
}

func split_last_number(value string) (string, int, string, int, bool) {
	end_index := -1
	for index := len(value) - 1; index >= 0; index-- {
		if value[index] >= '0' && value[index] <= '9' {
			end_index = index + 1
			break
		}
	}
	if end_index == -1 {
		return "", 0, "", 0, false
	}
	start_index := end_index - 1
	for start_index > 0 && value[start_index-1] >= '0' && value[start_index-1] <= '9' {
		start_index--
	}
	number_text := value[start_index:end_index]
	number, err := strconv.Atoi(number_text)
	if err != nil {
		return "", 0, "", 0, false
	}
	return value[:start_index], number, value[end_index:], len(number_text), true
}
