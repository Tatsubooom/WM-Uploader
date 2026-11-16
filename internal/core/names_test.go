package core

import "testing"

func TestNormalizeArtist(t *testing.T) {
	ok := []string{"あいうえおか", "0123456789ab", "ｱｲｳｴｵｶｷｸｹｺｻｼ", "夏毛", "からまき", "全あ", "abcdあいうえ"}
	for _, s := range ok {
		if _, err := NormalizeArtist(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	ng := []string{"あいうえおかき", "0123456789abc", "全てあなたの所為です。", "あいうえおかa"}
	for _, s := range ng {
		if _, err := NormalizeArtist(s); err == nil {
			t.Errorf("%q should be rejected (width %d)", s, DisplayWidth(s))
		}
	}
	if s, _ := NormalizeArtist("  "); s != "Unknown" {
		t.Errorf("empty -> %q", s)
	}
}
