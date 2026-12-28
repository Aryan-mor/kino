package indexqual

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aryan-mor/kino/internal/media"
)

func TestCleanTreatsEverySizeAsAll(t *testing.T) {
	all, err := Clean(nil)
	if err != nil || !all.All() || all.Key() != "all" || all.Env() != "" {
		t.Fatalf("empty %+v %v", all, err)
	}
	five, err := Clean([]string{"4k", "2K", "1080", "720", "480"})
	if err != nil || !five.All() {
		t.Fatalf("five %+v %v", five, err)
	}
	one, err := Clean([]string{"1080", "4K", "1080"})
	if err != nil || one.Key() != "1080,4k" {
		t.Fatalf("one %+v %v", one, err)
	}
	if _, err := Clean([]string{"360"}); err == nil {
		t.Fatal("360 was accepted")
	}
}

func TestBucketMapsReleaseNames(t *testing.T) {
	cases := []struct {
		name, caption, want string
	}{
		{"Film.480p.mkv", "", "480"},
		{"Film.360p.mkv", "", "480"},
		{"Film.240p.mkv", "", "480"},
		{"Film.144p.mkv", "", "480"},
		{"Film.720p.mkv", "", "720"},
		{"Film.1080p.mkv", "", "1080"},
		{"Film.1440p.mkv", "", "2k"},
		{"Film.2K.mkv", "", "2k"},
		{"Film.2160p.mkv", "", "4k"},
		{"Film.mkv", "4K", "4k"},
		{"Film.5K.mkv", "", "4k"},
		{"Film.8k.mkv", "", "4k"},
		{"Film.4320p.mkv", "", "4k"},
		{"Film.2020.mkv", "", ""},
		{"Film.1080p.2160p.mkv", "", "1080"},
	}
	for _, c := range cases {
		if got := Bucket(c.name, c.caption); got != c.want {
			t.Errorf("%s / %s = %q, want %q", c.name, c.caption, got, c.want)
		}
	}
	only, _ := Parse("1080,4k")
	if !only.Allows("A.1080p.mkv", "") || !only.Allows("A.2160p.mkv", "") || only.Allows("A.720p.mkv", "") || only.Allows("A.mkv", "") {
		t.Fatal("allows")
	}
	all, err := Parse("")
	if err != nil || !all.Allows("A.mkv", "") {
		t.Fatal("all rejected an unmarked file")
	}
	if !only.Keeps("Song.mp3", "", "audio/mpeg") || !only.Keeps("A.1080p.mkv", "", "video/mp4") || only.Keeps("A.720p.mkv", "", "video/mp4") {
		t.Fatal("keeps")
	}
	if !only.AllowsSize("Plain.mkv", "", 1920, 800) || only.AllowsSize("Plain.mkv", "", 1280, 720) || only.AllowsSize("Plain.mkv", "", 0, 0) {
		t.Fatal("pixels")
	}
	if BucketOf(1920, 1080) != "1080" || BucketOf(1280, 536) != "720" || BucketOf(2560, 1440) != "2k" || BucketOf(3840, 1600) != "4k" || BucketOf(720, 480) != "480" || BucketOf(1080, 1920) != "1080" || BucketOf(0, 0) != "" {
		t.Fatal("bucket of pixels")
	}
	if BucketOf(640, 360) != "480" || BucketOf(426, 240) != "480" || BucketOf(256, 144) != "480" || BucketOf(7680, 4320) != "4k" || BucketOf(5120, 2880) != "4k" {
		t.Fatal("small and large pixels")
	}
	small, _ := Parse("480")
	if !small.Allows("A.360p.mkv", "") || !small.AllowsSize("Plain.mkv", "", 640, 360) || small.Allows("A.720p.mkv", "") {
		t.Fatal("480 keeps smaller sizes")
	}
	big, _ := Parse("4k")
	if !big.Allows("A.8K.mkv", "") || !big.AllowsSize("Plain.mkv", "", 7680, 4320) || big.Allows("A.1080p.mkv", "") {
		t.Fatal("4k keeps larger sizes")
	}
	// The printed size wins over the real frame.
	if only.AllowsSize("A.720p.mkv", "", 1920, 1080) {
		t.Fatal("name lost to pixels")
	}
}

func TestSkipCAMDetectionAndFiltering(t *testing.T) {
	skipped := []struct{ name, caption string }{
		{"Movie.2026.1080p.HDCAM.mkv", ""},
		{"Movie.2026.TS.mkv", ""},
		{"Movie.2026.CAMRip.mp4", ""},
		{"Movie.2026.DVDSCR.mkv", ""},
		{"Movie.2026.[HDTS].mkv", ""},
		{"Movie.2026.(TELESYNC).mp4", ""},
		{"Movie.2026.TELECINE.mkv", ""},
		{"Movie.2026.SCREENER.mkv", ""},
		{"Movie.2026.WORKPRINT.mkv", ""},
		{"Movie.2026.HDTC.mkv", ""},
		{"Movie.2026.1080p.mkv", "New HDCAM release"},
	}
	allowed := []struct{ name, caption string }{
		{"The.Matrix.1999.1080p.BluRay.mkv", ""},
		{"Cats.2019.1080p.WEB-DL.mkv", ""},
		{"Parts.Unknown.S01E01.720p.mkv", ""},
		{"Camera.Obscura.2017.1080p.mkv", ""},
		{"Movie.2026.1080p.BluRay.ts", ""},
	}

	allNoCAM := Set{SkipCAM: true}
	if allNoCAM.All() {
		t.Fatal("SkipCAM should make All() false")
	}
	if allNoCAM.Key() != "all+nocam" || allNoCAM.Env() != "" || allNoCAM.IDs() != nil {
		t.Fatalf("unexpected allNoCAM metadata: key=%q env=%q ids=%v", allNoCAM.Key(), allNoCAM.Env(), allNoCAM.IDs())
	}

	only1080NoCAM, _ := Parse("1080")
	only1080NoCAM.SkipCAM = true
	if only1080NoCAM.Key() != "1080+nocam" {
		t.Fatalf("key = %q", only1080NoCAM.Key())
	}

	for _, c := range skipped {
		if !IsCAM(c.name, c.caption) {
			t.Errorf("IsCAM(%q, %q) = false, want true", c.name, c.caption)
		}
		if allNoCAM.Allows(c.name, c.caption) || allNoCAM.Forwards(c.name, c.caption, 1920, 1080) || allNoCAM.Keeps(c.name, c.caption, "video/x-matroska") {
			t.Errorf("allNoCAM allowed CAM %q / %q", c.name, c.caption)
		}
		if only1080NoCAM.Allows(c.name, c.caption) {
			t.Errorf("only1080NoCAM allowed CAM %q / %q", c.name, c.caption)
		}
		f := media.File{FileName: c.name, Caption: c.caption}
		dec, err := allNoCAM.Decide(context.Background(), nil, &f)
		if err != nil || !dec.Skip || dec.Measured {
			t.Errorf("Decide CAM %q = %+v, %v", c.name, dec, err)
		}
	}

	for _, c := range allowed {
		if IsCAM(c.name, c.caption) {
			t.Errorf("IsCAM(%q, %q) = true, want false", c.name, c.caption)
		}
		if !allNoCAM.Allows(c.name, c.caption) || !allNoCAM.Forwards(c.name, c.caption, 0, 0) || !allNoCAM.Keeps(c.name, c.caption, "video/x-matroska") {
			t.Errorf("allNoCAM rejected clean %q / %q", c.name, c.caption)
		}
		f := media.File{FileName: c.name, Caption: c.caption}
		dec, err := allNoCAM.Decide(context.Background(), nil, &f)
		if err != nil || dec.Skip || dec.Measured {
			t.Errorf("Decide clean %q = %+v, %v", c.name, dec, err)
		}
	}

	// Music is still kept even if its title has "CAM" in it.
	if !allNoCAM.Keeps("CAM.mp3", "", "audio/mpeg") {
		t.Fatal("music was dropped by SkipCAM")
	}
	// A manually kept file is still kept.
	kept := media.File{FileName: "Movie.2026.HDCAM.mkv", Kept: true}
	if dec, err := allNoCAM.Decide(context.Background(), nil, &kept); err != nil || dec.Skip {
		t.Fatalf("kept file dropped: %+v %v", dec, err)
	}
}

func TestLoadPrefersTheFile(t *testing.T) {
	t.Setenv(Key, "720")
	t.Setenv(SkipCAMKey, "true")
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(Key+"=1080\n"+SkipCAMKey+"=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := Load(path)
	if got.Key() != "1080" || got.SkipCAM {
		t.Fatalf("file = %+v", got)
	}
	miss := Load(filepath.Join(t.TempDir(), "missing"))
	if miss.Key() != "720+nocam" || !miss.SkipCAM {
		t.Fatalf("env = %+v", miss)
	}
	if err := os.WriteFile(path, []byte(Key+"=\n"+SkipCAMKey+"=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	onlyCAM := Load(path)
	if onlyCAM.Key() != "all+nocam" || !onlyCAM.SkipCAM || onlyCAM.All() {
		t.Fatalf("onlyCAM = %+v", onlyCAM)
	}
}

func TestIsForeignHardSub(t *testing.T) {
	for name, want := range map[string]bool{
		"Film.2026.1080p.HC.WEBRip.mkv":   true,
		"Film.2026.720p.KORSUB.HDRip.mkv": true,
		"Film 2026 [HC-Sub] 1080p.mp4":    true,
		"Film.2026.KOR.HardSub.mkv":       true,
		"Film.2026.1080p.WEB-DL.mkv":      false,
		"Film.2026.HardSub.Persian.mkv":   false,
		"HCA.Andersen.2026.1080p.mkv":     false,
		"The.Office.THC.2026.1080p.mkv":   false,
	} {
		if got := IsForeignHardSub(name, ""); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}
