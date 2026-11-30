package r18

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const test_dump = `-- PostgreSQL database dump
COPY public.derived_actress (id, name_romaji, image_url, name_kanji, name_kana) FROM stdin;
1039157	Momo Sakura	sakura_momo4.jpg	桜空もも	さくらもも
\.
COPY public.derived_category (id, name_en, name_ja) FROM stdin;
2001	Big Tits	巨乳
\.
COPY public.derived_director (id, name_kanji, name_kana, name_romaji) FROM stdin;
108180	ZAMPA	ざんぱ	ZAMPA
\.
COPY public.derived_label (id, name_en, name_ja) FROM stdin;
1561	Dish	ティッシュ
\.
COPY public.derived_maker (id, name_en, name_ja) FROM stdin;
1219	Idea Pocket	アイデアポケット
\.
COPY public.derived_series (id, name_en, name_ja) FROM stdin;
201541	Instant Sex?	いきなりSEX
\.
COPY public.derived_site (id, name) FROM stdin;
2	DMM
\.
COPY public.derived_video (content_id, dvd_id, title_en, title_ja, comment_en, comment_ja, runtime_mins, release_date, sample_url, maker_id, label_id, series_id, jacket_full_url, jacket_thumb_url, gallery_full_first, gallery_full_last, gallery_thumb_first, gallery_thumb_last, site_id, service_code) FROM stdin;
ipx00535	IPX-535	English\tTitle	日本語タイトル	\N	\N	119	2020-09-13	https://example.test/sample.mp4	1219	1561	201541	https://example.test/cover.jpg	https://example.test/thumb.jpg	https://example.test/image-1.jpg	https://example.test/image-2.jpg	https://example.test/thumb-1.jpg	https://example.test/thumb-2.jpg	2	digital
\.
COPY public.derived_video_actress (content_id, actress_id, ordinality, release_date) FROM stdin;
ipx00535	1039157	1	2020-09-13
\.
COPY public.derived_video_category (content_id, category_id, release_date) FROM stdin;
ipx00535	2001	2020-09-13
\.
COPY public.derived_video_director (content_id, director_id) FROM stdin;
ipx00535	108180
\.
`

func TestStoreSyncAndLookup(t *testing.T) {
	compressed_dump := gzip_test_dump(t, test_dump)
	var get_count int64

	test_server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/latest" {
			http.Redirect(response, request, "/dumps/r18dotdev_dump_2026-08-25.sql.gz", http.StatusTemporaryRedirect)
			return
		}
		if request.URL.Path != "/dumps/r18dotdev_dump_2026-08-25.sql.gz" {
			http.NotFound(response, request)
			return
		}
		response.Header().Set("ETag", `"test-etag"`)
		response.Header().Set("Last-Modified", "Tue, 25 Aug 2026 03:03:08 GMT")
		response.Header().Set("Content-Length", strconv.Itoa(len(compressed_dump)))
		if request.Method == http.MethodHead {
			return
		}
		atomic.AddInt64(&get_count, 1)
		_, _ = response.Write(compressed_dump)
	}))
	defer test_server.Close()

	store_directory := t.TempDir()
	store, err := NewStore(Config{
		Directory:     store_directory,
		DumpURL:       test_server.URL + "/latest",
		Interval:      time.Hour,
		SyncTimeout:   time.Minute,
		KeepSnapshots: 2,
		HTTPClient:    test_server.Client(),
	})
	require.NoError(t, err)
	defer store.Close()

	result, err := store.Sync(context.Background())
	require.NoError(t, err)
	require.True(t, result.Updated)
	require.Equal(t, "r18dotdev_dump_2026-08-25", result.Version)
	require.EqualValues(t, 1, atomic.LoadInt64(&get_count))

	status := store.Status()
	require.True(t, status.Ready)
	require.False(t, status.Syncing)
	require.EqualValues(t, 1, status.Rows["derived_video"])

	videos, err := store.Lookup(context.Background(), "IPX-535")
	require.NoError(t, err)
	require.Len(t, videos, 1)
	video := videos[0]
	require.Equal(t, "ipx00535", video.ContentID)
	require.Equal(t, "English\tTitle", video.TitleEN)
	require.Equal(t, "Idea Pocket", video.Maker.NameEN)
	require.Equal(t, "Momo Sakura", video.Actresses[0].NameRomaji)
	require.Equal(t, "Big Tits", video.Categories[0].NameEN)
	require.Equal(t, "ZAMPA", video.Directors[0].NameRomaji)
	require.Equal(t, []GalleryImage{
		{Full: "https://example.test/image-1.jpg", Thumb: "https://example.test/thumb-1.jpg"},
		{Full: "https://example.test/image-2.jpg", Thumb: "https://example.test/thumb-2.jpg"},
	}, video.Gallery)

	videos, err = store.Lookup(context.Background(), "ipx00535")
	require.NoError(t, err)
	require.Len(t, videos, 1)

	_, err = store.Lookup(context.Background(), "UNKNOWN-001")
	require.ErrorIs(t, err, ErrNotFound)

	result, err = store.Sync(context.Background())
	require.NoError(t, err)
	require.False(t, result.Updated)
	require.EqualValues(t, 1, atomic.LoadInt64(&get_count), "unchanged snapshot must not be downloaded again")

	require.NoError(t, store.Close())
	reopened_store, err := NewStore(Config{Directory: store_directory, HTTPClient: test_server.Client()})
	require.NoError(t, err)
	defer reopened_store.Close()
	reopened_videos, err := reopened_store.Lookup(context.Background(), "IPX-535")
	require.NoError(t, err)
	require.Len(t, reopened_videos, 1)
	require.Equal(t, "ipx00535", reopened_videos[0].ContentID)
}

func TestDecodeCopyValue(t *testing.T) {
	test_cases := []struct {
		name     string
		raw      string
		expected interface{}
	}{
		{name: "null", raw: `\N`, expected: nil},
		{name: "plain", raw: "title", expected: "title"},
		{name: "escaped", raw: `a\tb\nc\\d`, expected: "a\tb\nc\\d"},
		{name: "hex", raw: `A\x42`, expected: "AB"},
		{name: "octal", raw: `A\102`, expected: "AB"},
	}
	for _, test_case := range test_cases {
		t.Run(test_case.name, func(t *testing.T) {
			actual, err := decode_copy_value(test_case.raw)
			require.NoError(t, err)
			require.Equal(t, test_case.expected, actual)
		})
	}

	_, err := decode_copy_value(`bad\`)
	require.Error(t, err)
}

func gzip_test_dump(t *testing.T, dump string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzip_writer := gzip.NewWriter(&buffer)
	_, err := gzip_writer.Write([]byte(dump))
	require.NoError(t, err)
	require.NoError(t, gzip_writer.Close())
	return buffer.Bytes()
}
