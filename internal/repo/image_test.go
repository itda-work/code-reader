package repo

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// pictures of 30x20 made by the standard library, and a WebP of 1x1.
func pictures(t testing.TB) map[string][]byte {
	img := image.NewPaletted(image.Rect(0, 0, 30, 20), color.Palette{color.Black, color.White})
	out := map[string][]byte{}
	for kind, enc := range map[string]func(*bytes.Buffer) error{
		"png":  func(b *bytes.Buffer) error { return png.Encode(b, img) },
		"jpeg": func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) },
		"gif":  func(b *bytes.Buffer) error { return gif.Encode(b, img, nil) },
	} {
		var b bytes.Buffer
		if err := enc(&b); err != nil {
			t.Fatal(err)
		}
		out[kind] = b.Bytes()
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
	if err != nil {
		t.Fatal(err)
	}
	out["webp"] = webp
	return out
}

// claims gives small files that say they are w by h.
func claims(t testing.TB, w, h uint32) map[string][]byte {
	pics := pictures(t)
	be16, le16 := binary.BigEndian.PutUint16, binary.LittleEndian.PutUint16
	out := map[string][]byte{}

	p := bytes.Clone(pics["png"])
	binary.BigEndian.PutUint32(p[16:], w)
	binary.BigEndian.PutUint32(p[20:], h)
	out["png"] = p
	if w > 0xffff || h > 0xffff {
		return out // the others have no room for it
	}
	j := bytes.Clone(pics["jpeg"])
	at := bytes.Index(j, []byte{0xff, 0xc0, 0x00, 0x11, 0x08})
	be16(j[at+5:], uint16(h))
	be16(j[at+7:], uint16(w))
	out["jpeg"] = j

	g := bytes.Clone(pics["gif"])
	le16(g[6:], uint16(w))
	le16(g[8:], uint16(h))
	out["gif"] = g
	// the picture says 30x20, the frame in it more
	f := bytes.Clone(pics["gif"])
	at = bytes.Index(f, []byte{0x2c, 0, 0, 0, 0, 30, 0, 20, 0})
	le16(f[at+5:], uint16(w))
	le16(f[at+7:], uint16(h))
	out["gif frame"] = f

	chunk := func(name string, body []byte) []byte {
		b := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(body)))
		if b = append(b, body...); len(body)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	riff := func(chunks ...[]byte) []byte {
		body := append([]byte("WEBP"), bytes.Join(chunks, nil)...)
		return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
	}
	u24 := func(b []byte, n uint32) []byte { return append(b, byte(n), byte(n>>8), byte(n>>16)) }
	vp8x := chunk("VP8X", u24(u24(make([]byte, 4), w-1), h-1))
	small := chunk("VP8X", u24(u24(make([]byte, 4), 29), 19))
	out["webp"] = riff(vp8x)
	out["webp frame"] = riff(small, chunk("ANMF", append(u24(u24(make([]byte, 6), w-1), h-1), make([]byte, 4)...)))
	if w <= 0x3fff && h <= 0x3fff {
		lossy := append([]byte{0x30, 1, 0, 0x9d, 1, 0x2a}, byte(w), byte(w>>8), byte(h), byte(h>>8))
		lossless := binary.LittleEndian.AppendUint32([]byte{0x2f}, (w-1)|(h-1)<<14)
		out["webp lossy"] = riff(chunk("VP8 ", lossy))
		out["webp lossless"] = riff(chunk("VP8L", lossless))
		out["webp lossy inside"] = riff(small, chunk("ICCP", []byte{1, 2, 3}), chunk("VP8 ", lossy))
		out["webp in a frame"] = riff(small, chunk("ANMF", append(make([]byte, 16), chunk("VP8L", lossless)...)))
	}
	return out
}

func TestReadImage(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir)
	for kind, b := range pictures(t) {
		name := "pic." + kind + ".txt" // the name says nothing
		write(t, dir, name, b)
		img, err := r.ReadImage(name)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := r.Read(name)
		w, h := 30, 20
		if kind == "webp" {
			w, h = 1, 1
		}
		if img.Reason != "" || img.Mime != "image/"+kind || img.Width != w || img.Height != h || img.Size != int64(len(b)) ||
			!bytes.Equal(img.Data, b) || img.Hash != f.Hash || img.Path != name {
			t.Errorf("%s: %+v", kind, img)
		}
		if f.Kind != KindBinary || f.Image != kind {
			t.Errorf("%s: Read says %s %q", kind, f.Kind, f.Image)
		}
		var back struct{ Data string }
		js, _ := json.Marshal(img)
		json.Unmarshal(js, &back)
		if got, err := base64.StdEncoding.DecodeString(back.Data); err != nil || !bytes.Equal(got, b) {
			t.Errorf("%s: the screen gets no base64: %v", kind, err)
		}
	}
	// text stays text, whatever its first letters
	write(t, dir, "notes.gif", []byte("GIF89a is a format.\n"))
	if f, _ := r.Read("notes.gif"); f.Kind != KindText || f.Image != "" {
		t.Errorf("%+v", f)
	}
}

// What is not a picture, by its bytes and not by its name.
func TestReadImageNot(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir)
	pics := pictures(t)
	for name, body := range map[string][]byte{
		"fake.png":   []byte("fn main() {}\n"),
		"empty.png":  {},
		"short.png":  pics["png"][:18],
		"short.jpg":  pics["jpeg"][:30],
		"short.gif":  pics["gif"][:12],
		"short.webp": pics["webp"][:16],
		"page.svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>`),
		"icon.ico":   append([]byte{0, 0, 1, 0, 1, 0}, make([]byte, 40)...),
		"photo.avif": append([]byte("\x00\x00\x00\x1cftypavif"), make([]byte, 40)...),
		"scan.bmp":   append([]byte("BM"), make([]byte, 60)...),
		"none.png":   claims(t, 0, 20)["png"],
	} {
		write(t, dir, name, body)
		img, err := r.ReadImage(name)
		if err != nil || img.Reason != ImageNot || img.Data != nil || img.Width != 0 || img.Height != 0 {
			t.Errorf("%s: %+v %v", name, img, err)
		}
	}
	if img, err := r.ReadImage("gone.png"); err != nil || img.Reason != ImageMissing || img.Data != nil {
		t.Errorf("gone: %+v %v", img, err)
	}
}

// Small files that say they are huge: refused from the head, never decoded.
func TestImagePixels(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir)
	try := func(kind string, b []byte) Image {
		t.Helper()
		write(t, dir, "pic", b)
		img, err := r.ReadImage("pic")
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	// control: as many as are allowed
	for kind, b := range claims(t, 8000, 5000) {
		if img := try(kind, b); img.Reason != "" || img.Width != 8000 || img.Height != 5000 || img.Data == nil {
			t.Errorf("%s 8000x5000: %dx%d %q", kind, img.Width, img.Height, img.Reason)
		}
	}
	for _, s := range [][2]uint32{{8000, 5001}, {16383, 16383}, {65535, 65535}, {1 << 31, 1}, {1, 1 << 31}, {1 << 32 / 2, 1 << 32 / 2}, {0xffffffff, 0xffffffff}, {MaxImagePixels + 1, 1}} {
		for kind, b := range claims(t, s[0], s[1]) {
			img := try(kind, b)
			if img.Reason != ImageTooManyPx || img.Data != nil {
				t.Errorf("%s %v: %dx%d %q, %d bytes given", kind, s, img.Width, img.Height, img.Reason, len(img.Data))
			}
		}
	}
	// control: these sides multiplied do not look large at all
	w, h := 1<<31, 1<<31
	if p := int32(w * h & 0xffffffff); p > MaxImagePixels {
		t.Error("the product of 32 bits is not small")
	}
}

func TestReadImageTooLarge(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir)
	head := pictures(t)["png"]
	write(t, dir, "most.png", append(bytes.Clone(head), make([]byte, MaxImageSize-len(head))...))
	write(t, dir, "over.png", append(bytes.Clone(head), make([]byte, MaxImageSize-len(head)+1)...))
	if img, err := r.ReadImage("most.png"); err != nil || img.Reason != "" || len(img.Data) != MaxImageSize {
		t.Errorf("control: %q %v", img.Reason, err)
	}
	img, err := r.ReadImage("over.png")
	if err != nil || img.Reason != ImageTooLarge || img.Data != nil || img.Size != MaxImageSize+1 {
		t.Errorf("%+v %v", img, err)
	}
	// a file too large for text still says what it is
	for _, n := range []string{"most.png", "over.png"} {
		if f, _ := r.Read(n); f.Kind != KindTooLarge || f.Image != "png" || f.Content != "" {
			t.Errorf("%s: %s %q", n, f.Kind, f.Image)
		}
	}
	write(t, dir, "log.txt", bytes.Repeat([]byte("a line\n"), MaxImageSize/7+2))
	if img, _ := r.ReadImage("log.txt"); img.Reason != ImageNot {
		t.Errorf("a long text: %+v", img)
	}
}

// The ways out of the folder that Read refuses are refused here too, and nothing
// that blocks or is no file is read.
func TestReadImageConfinement(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	pic := pictures(t)["png"]
	write(t, base, "secret.png", pic)
	write(t, dir, "in/pic.png", pic)
	for link, to := range map[string]string{
		"out.png": "../secret.png", "abs.png": filepath.Join(base, "secret.png"), "up": "..", "loop.png": "loop.png",
		"hop.png": "out.png", "fine.png": "in/pic.png",
	} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "out.png")); err != nil || !bytes.Equal(b, pic) {
		t.Fatalf("control: the link does not lead out: %v", err)
	}
	r := open(t, dir)
	if img, err := r.ReadImage("fine.png"); err != nil || img.Reason != "" {
		t.Errorf("control: a link inside: %+v %v", img, err)
	}
	for _, p := range []string{"", ".", "..", "../secret.png", "in/../../secret.png", "in/../in/pic.png", filepath.Join(base, "secret.png"),
		"/etc/hosts", "in/pic.png\x00", "out.png", "abs.png", "hop.png", "up/secret.png", "up/repo/in/pic.png", "loop.png"} {
		img, err := r.ReadImage(p)
		if !errors.Is(err, ErrRejected) || img.Data != nil {
			t.Errorf("%q: %+v %v", p, img, err)
		}
	}

	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.png"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, p := range []string{"pipe.png", "in"} {
			if img, err := r.ReadImage(p); err != nil || img.Reason != ImageNot || img.Data != nil {
				t.Errorf("%s: %+v %v", p, img, err)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a FIFO holds the reader up")
	}
}

func FuzzImageSize(f *testing.F) {
	for _, b := range pictures(f) {
		f.Add(b)
	}
	for _, b := range claims(f, 8000, 5001) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		kind := imageKind(b)
		if kind == "" {
			return
		}
		w, h := imageSize(kind, b)
		if w < 0 || h < 0 {
			t.Errorf("%s %d %d", kind, w, h)
		}
		if imageFits(w, h) && (w < 1 || h < 1 || int64(w)*int64(h) > MaxImagePixels) {
			t.Errorf("%s %dx%d fits", kind, w, h)
		}
		if cfg, name, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && name == kind && (cfg.Width > w || cfg.Height > h) && imageFits(w, h) {
			t.Errorf("%s: %dx%d here, %dx%d for the decoder", kind, w, h, cfg.Width, cfg.Height)
		}
	})
}
