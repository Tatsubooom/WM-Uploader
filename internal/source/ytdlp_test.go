package source

import "testing"

func TestTitleArtist(t *testing.T) {
	cases := []struct {
		in            Info
		title, artist string
	}{
		{Info{Title: "YOASOBI - アイドル (Official Music Video)"}, "アイドル", "YOASOBI"},
		{Info{Title: "米津玄師 - Lemon【MV】"}, "Lemon", "米津玄師"},
		{Info{Title: "Lemon", Track: "Lemon", Artist: "米津玄師, Someone"}, "Lemon", "米津玄師"},
		{Info{Title: "just a title"}, "just a title", ""},
		{Info{Title: "lofi hip hop radio 📚 beats to relax/study to"}, "lofi hip hop radio 📚 beats to relax/study to", ""},
		{Info{Title: "ドラマツルギー / Eve"}, "ドラマツルギー", "Eve"},
		{Info{Title: "ドラマツルギー - Eve  MV", Channel: "Eve"}, "ドラマツルギー", "Eve"},
		{Info{Title: "Eve - ドラマツルギー", Channel: "Eve Official"}, "ドラマツルギー", "Eve"},
		{Info{Title: "【カラオケ】ドラマツルギー / Eve", Channel: "カラオケ歌っちゃ王"}, "【カラオケ】ドラマツルギー", "Eve"},
		{Info{Title: "I sang Dramaturgy / EVE 【Rikako】", Channel: "里佳子 -Rikako-"}, "I sang Dramaturgy", "EVE 【Rikako】"},
	}
	for _, c := range cases {
		if got := c.in.SongTitle(); got != c.title {
			t.Errorf("SongTitle(%q) = %q, want %q", c.in.Title, got, c.title)
		}
		if got := c.in.ArtistName(); got != c.artist {
			t.Errorf("ArtistName(%q) = %q, want %q", c.in.Title, got, c.artist)
		}
	}
}

func TestIsURL(t *testing.T) {
	if !IsURL(" https://youtu.be/x") || IsURL("lemon") {
		t.Fatal("IsURL")
	}
}

func TestSiteAndVideoURL(t *testing.T) {
	for in, want := range map[string]string{
		"sm15630734":               "https://www.nicovideo.jp/watch/sm15630734",
		"so123":                    "https://www.nicovideo.jp/watch/so123",
		"jJzw1h5CR-I":              "https://www.youtube.com/watch?v=jJzw1h5CR-I",
		"smile":                    "https://www.youtube.com/watch?v=smile",
		"https://x.com/a/status/1": "https://x.com/a/status/1",
	} {
		if got := VideoURL(in); got != want {
			t.Errorf("VideoURL(%q) = %q", in, got)
		}
	}
	for _, c := range [][]string{
		{"Youtube", "", "youtube"},
		{"", "https://www.nicovideo.jp/watch/sm1", "niconico"},
		{"Twitter", "https://twitter.com/a/status/1", "x"},
		{"", "https://x.com/a/status/1", "x"},
		{"Bandcamp", "https://a.bandcamp.com/track/b", "bandcamp"},
	} {
		if got := siteOf(c[0], c[1]); got != c[2] {
			t.Errorf("siteOf(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestChapterTitle(t *testing.T) {
	for in, want := range map[string]string{
		"01. Intro":      "Intro",
		"3) 夜明け":         "夜明け",
		"[03:21] Song":   "Song",
		"12:05 - Song B": "Song B",
		"#2 曲名":          "曲名",
		"Artist - Title": "Title",
		"M1":             "M1",
		"1999":           "1999",
	} {
		if got := ChapterTitle(in); got != want {
			t.Errorf("ChapterTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploaderName(t *testing.T) {
	cases := []struct {
		in   Info
		want string
	}{
		{Info{Channel: "YOASOBI", Uploader: "Ayase / YOASOBI"}, "YOASOBI"}, // YouTube: the channel
		{Info{Channel: "Ado - Topic"}, "Ado"},                              // YouTube Music topic channel
		{Info{Uploader: "ニコニコ太郎"}, "ニコニコ太郎"},                               // niconico user
		{Info{Uploader: "X User", Artist: "Someone Else"}, "X User"},       // X: the account, not the tag
		{Info{}, ""},
	}
	for _, c := range cases {
		if got := c.in.UploaderName(); got != c.want {
			t.Errorf("UploaderName(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanThumbnail(t *testing.T) {
	in := &Info{Extractor: "Niconico"}
	for _, id := range []string{"url", "largeUrl", "player", "ogp"} {
		in.Thumbnails = append(in.Thumbnails, struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		}{id, "u-" + id})
	}
	if got := in.cleanThumbnail(); got != "u-player" {
		t.Errorf("niconico: %q, want the player thumbnail", got)
	}
	in.Extractor = "Youtube"
	if got := in.cleanThumbnail(); got != "" {
		t.Errorf("youtube: %q, want yt-dlp's choice", got)
	}
}
