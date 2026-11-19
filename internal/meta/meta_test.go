package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSearchAndGet(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-000000000001"
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "WM-Uploader/") {
			t.Errorf("User-Agent = %q", ua)
		}
		switch {
		case r.URL.Path == "/release":
			w.Write([]byte(`{"releases":[
			 {"id":"x","score":90,"title":"B","track-count":3,"artist-credit":[{"name":"P"}],"media":[{"format":"CD"}]},
			 {"id":"` + id + `","score":90,"title":"A","track-count":2,"date":"2020","country":"JP",
			  "artist-credit":[{"name":"X","joinphrase":" feat. "},{"name":"Y"}],
			  "release-group":{"id":"g","primary-type":"Album"},"media":[{"format":"CD"},{"format":"CD"}]}]}`))
		case r.URL.Path == "/release/"+id:
			w.Write([]byte(`{"id":"` + id + `","title":"A","artist-credit":[{"name":"X"}],
			 "release-group":{"id":"g","genres":[{"name":"pop","count":3},{"name":"rock","count":5}]},
			 "media":[{"position":1,"format":"CD","tracks":[{"position":1,"title":"一","length":200000},
			   {"position":2,"title":"Two","length":180000,"artist-credit":[{"name":"Z"}]}]}]}`))
		case strings.HasPrefix(r.URL.Path, "/release/") && strings.HasSuffix(r.URL.Path, "/front-500"):
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/release-group/"):
			w.Write([]byte("JPEG"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	MBBase, CAABase, minGap = srv.URL, srv.URL, 0

	rs, err := SearchReleases(context.Background(), `A "live"`, "X", 2, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seen[0], "query=release%3A%22A+%5C%22live%5C%22%22+AND+artist%3A%22X%22") || !strings.Contains(seen[0], "fmt=json") {
		t.Errorf("query = %s", seen[0])
	}
	if rs[0].ID != id || rs[0].Artist != "X feat. Y" || rs[0].Format != "2×CD" || rs[0].Type != "Album" {
		t.Errorf("results = %+v", rs)
	}
	d, err := GetRelease(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Genre != "rock" || len(d.Tracks) != 2 || d.Tracks[0].Artist != "X" || d.Tracks[1].Artist != "Z" || d.Tracks[1].Number != 2 {
		t.Errorf("detail = %+v", d)
	}
	if _, err := GetRelease(context.Background(), "../evil"); err == nil {
		t.Error("bad ID accepted")
	}
	// release has no front cover -> release group's
	b, err := FetchCover(context.Background(), id, "0a1b2c3d-0000-4000-8000-000000000002")
	if err != nil || string(b) != "JPEG" {
		t.Errorf("cover = %q %v", b, err)
	}
}

func TestMatch(t *testing.T) {
	rel := []Track{{Disc: 1, Number: 1, Title: "Intro", LengthMs: 60000}, {Disc: 1, Number: 2, Title: "Ｈｅｌｌｏ, World!", LengthMs: 200000},
		{Disc: 1, Number: 3, Title: "Outro", LengthMs: 90000}}
	local := []Local{
		{Title: "hello world", DurationMs: 1},             // title (width, punctuation)
		{Title: "track03", TrackNo: 3, DurationMs: 91000}, // number
		{Title: "?", DurationMs: 61500},                   // length
	}
	if got := Match(local, rel); !reflect.DeepEqual(got, []int{1, 2, 0}) {
		t.Errorf("Match = %v", got)
	}
	if got := Match([]Local{{Title: "a"}, {Title: "b"}}, rel[:2]); !reflect.DeepEqual(got, []int{0, 1}) {
		t.Errorf("by position = %v", got)
	}
	if got := Match([]Local{{Title: "zzz", DurationMs: 500000}}, rel); !reflect.DeepEqual(got, []int{-1}) {
		t.Errorf("no match = %v", got)
	}
}

func TestLookupDisc(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path + "?" + r.URL.RawQuery
		w.Write([]byte(`{"id":"I5l9cCSFccLKFEKS.7wqSZAorPU-","releases":[{"id":"r1","title":"Nevermind","artist-credit":[{"name":"Nirvana"}],"media":[{"format":"CD"}]}]}`))
	}))
	defer srv.Close()
	MBBase, minGap = srv.URL, 0
	rs, err := LookupDisc(context.Background(), "I5l9cCSFccLKFEKS.7wqSZAorPU-", "1 2 3000 150 1500")
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Title != "Nevermind" || rs[0].Artist != "Nirvana" {
		t.Errorf("releases = %+v", rs)
	}
	if !strings.HasPrefix(got, "/discid/I5l9cCSFccLKFEKS.7wqSZAorPU-?") || !strings.Contains(got, "toc=1+2+3000+150+1500") {
		t.Errorf("request = %s", got)
	}
	if _, err := LookupDisc(context.Background(), "../x", ""); err == nil {
		t.Error("bad disc ID accepted")
	}
}
