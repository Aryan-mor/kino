package subtitles

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMergedReadsReturnTheSameBytes(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	data := make([]byte, 3<<20+77)
	rng.Read(data)
	size := int64(len(data))
	for range 50 {
		var pieces []piece
		for range rng.Intn(200) {
			off := rng.Int63n(size)
			pieces = append(pieces, piece{off, off + rng.Int63n(40<<10)})
		}
		m := mergeReads(bytes.NewReader(data), size, pieces)
		for i, w := range m.windows {
			if w.off < 0 || w.end > size || w.end <= w.off || (i > 0 && w.off < m.windows[i-1].end) {
				t.Fatalf("window %d is %d-%d", i, w.off, w.end)
			}
		}
		for range 300 {
			off := rng.Int63n(size)
			n := int(min(rng.Int63n(50<<10), size-off))
			got, err := readFullAt(m, off, n)
			if err != nil || !bytes.Equal(got, data[off:off+int64(n)]) {
				t.Fatalf("read %d+%d: %v", off, n, err)
			}
		}
	}
}

func TestNeighbouringPiecesComeInOneRead(t *testing.T) {
	tr := &traced{b: make([]byte, 1<<20)}
	var pieces []piece
	for i := range int64(40) {
		pieces = append(pieces, piece{100_000 + i*150, 100_000 + i*150 + 140})
	}
	pieces = append(pieces, piece{900_000, 900_100})
	m := mergeReads(tr, 1<<20, pieces)
	for _, p := range pieces {
		if _, err := readFullAt(m, p.off, int(p.end-p.off)); err != nil {
			t.Fatal(err)
		}
	}
	if len(tr.reads) != 2 {
		t.Fatalf("%d reads for two places in the file", len(tr.reads))
	}
}

func TestTheLanguageSampleIsNotTakenForPlayback(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode = r.Header.Get(BackgroundHeader)
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	name, err := saveSample(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(name)
	if mode != shortRead {
		t.Fatalf("header = %q", mode)
	}
}

// A file made by a real muxer, with many tracks whose lines share each moment.
func TestManyTracksFromARealMuxer(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	const tracks, lines = 12, 40
	for _, kind := range []struct{ ext, codec string }{{"mkv", "srt"}, {"mp4", "mov_text"}} {
		t.Run(kind.ext, func(t *testing.T) {
			dir := t.TempDir()
			args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=120"}
			maps := []string{"-map", "0:v"}
			var want []ExtractTrack
			for n := range tracks {
				var b strings.Builder
				for i := range lines {
					fmt.Fprintf(&b, "%d\n%s --> %s\ntrack %d line %d\n\n", i+1, srtClock(int64(i*3000)), srtClock(int64(i*3000+2000)), n, i)
				}
				sub := filepath.Join(dir, fmt.Sprintf("%d.srt", n))
				if err := os.WriteFile(sub, []byte(b.String()), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "-i", sub)
				maps = append(maps, "-map", fmt.Sprint(n+1))
				want = append(want, ExtractTrack{Position: n + 1, Codec: "subrip", Ext: "srt"})
			}
			file := filepath.Join(dir, "film."+kind.ext)
			args = append(append(args, maps...), "-c:v", "mpeg4", "-b:v", "2M", "-c:s", kind.codec, file)
			if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
				t.Skipf("this ffmpeg cannot make the sample: %v %s", err, out)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			tr := &traced{b: data}
			got, err := ExtractSparse(context.Background(), tr, int64(len(data)), want)
			if err != nil {
				t.Fatal(err)
			}
			for n := range tracks {
				text := string(got[n+1])
				if c := strings.Count(text, "-->"); c != lines {
					t.Fatalf("track %d has %d lines", n, c)
				}
				for i := range lines {
					if !strings.Contains(text, fmt.Sprintf("%s --> ", srtClock(int64(i*3000)))) || !strings.Contains(text, fmt.Sprintf("track %d line %d\n", n, i)) {
						t.Fatalf("track %d lost line %d:\n%s", n, i, text)
					}
				}
			}
			t.Logf("%d reads for %d lines in %d KiB", len(tr.reads), tracks*lines, len(data)>>10)
			if len(tr.reads) >= tracks*lines {
				t.Fatalf("%d reads for %d lines, nothing was merged", len(tr.reads), tracks*lines)
			}
		})
	}
}

// supSegment is one part of a picture subtitle, as a .sup file holds it.
func supSegment(kind byte, at time.Duration, body ...byte) []byte {
	out := binary.BigEndian.AppendUint32([]byte("PG"), uint32(at.Milliseconds()*90))
	out = append(out, 0, 0, 0, 0, kind)
	return append(binary.BigEndian.AppendUint16(out, uint16(len(body))), body...)
}

// Picture subtitles must come out as the file they were made from, with the time of each picture.
func TestPictureSubtitlesFromARealMuxer(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	var sup []byte
	for i, at := range []time.Duration{0, 2 * time.Second, 64500 * time.Millisecond} {
		sup = append(sup, supSegment(0x16, at, 2, 128, 1, 104, 0x10, 0, byte(i), 0x80, 0, 0, 1, 0, 0, 0, 0, 0, 10, 0, 10)...)
		sup = append(sup, supSegment(0x17, at, 1, 0, 0, 10, 0, 10, 0, 8, 0, 2)...)
		sup = append(sup, supSegment(0x14, at, 0, 0, 1, 235, 128, 128, 255)...)
		sup = append(sup, supSegment(0x15, at, 0, 0, 0, 0xC0, 0, 0, 12, 0, 8, 0, 2, 0, 0x88, 1, 0, 0, 0)...)
		sup = append(sup, supSegment(0x80, at)...)
	}
	dir := t.TempDir()
	in, film := filepath.Join(dir, "in.sup"), filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(in, sup, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=5:duration=70", "-i", in,
		"-map", "0:v", "-map", "1:s", "-c:v", "mpeg4", "-c:s", "copy", film).CombinedOutput()
	if err != nil {
		t.Skipf("this ffmpeg cannot make the sample: %v %s", err, out)
	}
	data, err := os.ReadFile(film)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExtractSparse(t.Context(), bytes.NewReader(data), int64(len(data)), []ExtractTrack{{Position: 1, Codec: "pgssub", Ext: "sup"}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[1], sup) {
		t.Fatalf("got %d bytes, want %d\n%x\n%x", len(got[1]), len(sup), got[1], sup)
	}
}

var _ io.ReaderAt = (*mergedReader)(nil)
