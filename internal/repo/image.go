package repo

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
)

// Limits of ReadImage. The web view turns a picture into four bytes a pixel, so
// a file of a few KB can ask for gigabytes: the pixels are counted from its head
// before anything is drawn.
//
// Nothing else on the screen moves while it is decoded. A JPEG may go over all
// its pixels again in any number of scans (131 KB with 990 of them took 22 s),
// so scans times pixels have a limit: 30 of the largest picture, where
// progressive ones have about 10. The frames after the first are not drawn, but
// they are looked at: 80,000 of a WebP took 5 s, 10,000 no time.
const (
	MaxImageSize   = 8 << 20
	MaxImagePixels = 40_000_000
	MaxImageScans  = 30 * MaxImagePixels
	MaxImageFrames = 10_000
)

// Why ReadImage gives no picture (Image.Reason).
const (
	ImageNot       = "notImage"      // by its first bytes, or its head is broken
	ImageTooLarge  = "tooLarge"      // more than MaxImageSize
	ImageTooManyPx = "tooManyPixels" // more than MaxImagePixels
	ImageTooSlow   = "tooSlow"       // more than MaxImageScans or MaxImageFrames
	ImageMissing   = "missing"
)

// Image is a picture of the folder. Data is set only when Reason is ""; it is
// the file without what no picture needs (drawnPNG).
type Image struct {
	Path   string `json:"path"`
	Hash   string `json:"hash"` // sha256 of the bytes, "" when they were not all read
	Mime   string `json:"mime"` // image/png, image/jpeg, image/gif, image/webp; from the first bytes, never from the name
	Size   int64  `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Data   []byte `json:"data"` // base64 in JSON
	Reason string `json:"reason"`
}

// ReadImage returns the picture at rel. The name is judged and the file opened
// as in Read. What it is and how many pixels it has is read from its bytes;
// nothing is decoded here.
func (r *Repo) ReadImage(rel string) (Image, error) {
	name, f, fi, err := r.openName(rel)
	if err != nil {
		return Image{}, err
	}
	out := Image{Path: name}
	if f == nil {
		out.Reason = ImageMissing
		return out, nil
	}
	defer f.Close()
	out.Size = fi.Size()
	if !fi.Mode().IsRegular() {
		out.Reason = ImageNot
		return out, nil
	}
	head := make([]byte, imageHead)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return Image{}, err
	}
	head = head[:n]
	kind := imageKind(head)
	if kind == "" {
		out.Reason = ImageNot
		return out, nil
	}
	out.Mime = "image/" + kind
	if out.Size > MaxImageSize {
		out.Reason = ImageTooLarge
		return out, nil
	}
	data, err := io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(head), f), MaxImageSize+1))
	if err != nil {
		return Image{}, err
	}
	out.Size = int64(len(data))
	if len(data) > MaxImageSize { // grew between Stat and read
		out.Reason = ImageTooLarge
		return out, nil
	}
	sum := sha256.Sum256(data)
	out.Hash = hex.EncodeToString(sum[:])
	out.Width, out.Height = imageSize(kind, data)
	switch {
	case out.Width <= 0 || out.Height <= 0:
		out.Width, out.Height, out.Reason = 0, 0, ImageNot
	case !imageFits(out.Width, out.Height):
		out.Reason = ImageTooManyPx
	case imageScans(kind, data) > MaxImageScans/(out.Width*out.Height) || imageFrames(kind, data) > MaxImageFrames:
		out.Reason = ImageTooSlow
	case kind == "png":
		out.Data = drawnPNG(data)
	default:
		out.Data = data
	}
	return out, nil
}

// imageFits tells whether a picture of this size may be drawn. Each side is
// looked at first: the product of two sides of 32 bits does not fit an int.
func imageFits(w, h int) bool {
	return w > 0 && h > 0 && w <= MaxImagePixels && h <= MaxImagePixels && w <= MaxImagePixels/h
}

// imageHead is how many bytes imageKind looks at.
const imageHead = 16

// imageKind names the picture b begins like: "png", "jpeg", "gif", "webp" or "".
func imageKind(b []byte) string {
	has := func(at int, s string) bool { return len(b) >= at+len(s) && string(b[at:at+len(s)]) == s }
	switch {
	case has(0, "\x89PNG\r\n\x1a\n") && has(12, "IHDR"):
		return "png"
	case has(0, "\xff\xd8\xff"):
		return "jpeg"
	case has(0, "GIF87a"), has(0, "GIF89a"):
		return "gif"
	case has(0, "RIFF") && has(8, "WEBPVP8"):
		return "webp"
	}
	return ""
}

// imageSize gives the width and height a picture claims, 0, 0 when they cannot
// be told. Where a file says a size more than once (a frame larger than its
// GIF, the picture inside a WebP), the largest counts: which one a decoder
// believes is not known here.
func imageSize(kind string, b []byte) (w, h int) {
	switch kind {
	case "png":
		if len(b) >= 24 {
			return int(binary.BigEndian.Uint32(b[16:])), int(binary.BigEndian.Uint32(b[20:]))
		}
	case "jpeg":
		return jpegSize(b)
	case "gif":
		return gifSize(b)
	case "webp":
		if len(b) >= 12 {
			return webpSize(b[12:], true)
		}
	}
	return 0, 0
}

func jpegSize(b []byte) (w, h int) {
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xff {
			return 0, 0
		}
		m := b[i+1]
		switch {
		case m == 0xff: // filling
			i++
			continue
		case m == 0x01 || m >= 0xd0 && m <= 0xd8: // no length
			i += 2
			continue
		case m == 0xda || m == 0xd9: // the pixels begin, or the file ends
			return w, h
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 {
			return 0, 0
		}
		// SOF0 to SOF15, without DHT, JPG and DAC
		if m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc && i+9 <= len(b) {
			h = max(h, int(binary.BigEndian.Uint16(b[i+5:])))
			w = max(w, int(binary.BigEndian.Uint16(b[i+7:])))
		}
		i += 2 + n
	}
	return w, h
}

// imageScans counts how often a picture goes over its pixels: the scans of a
// JPEG, whatever stands between them, as a decoder looks for the next marker.
func imageScans(kind string, b []byte) int {
	if kind != "jpeg" {
		return 1
	}
	n := 0
	for i := 2; i+4 <= len(b); {
		m := b[i+1]
		switch {
		case b[i] != 0xff: // the pixels of a scan, or nothing known
			at := bytes.IndexByte(b[i:], 0xff)
			if at < 0 {
				return n
			}
			i += at
			continue
		case m == 0xff: // filling
			i++
			continue
		case m <= 0x01 || m >= 0xd0 && m <= 0xd8: // a 0xff of the pixels, or no length
			i += 2
			continue
		case m == 0xd9:
			return n
		case m == 0xda:
			n++
		}
		i += 2 + max(2, int(binary.BigEndian.Uint16(b[i+2:])))
	}
	return n
}

// imageFrames counts the pictures of a moving one. Those of a PNG are not
// counted: as many as fit in MaxImageSize take no time.
func imageFrames(kind string, b []byte) int {
	n := 0
	switch kind {
	case "gif":
		_, _, n = gifFrames(b)
	case "webp":
		for b = b[min(len(b), 12):]; len(b) >= 8; {
			if string(b[:4]) == "ANMF" {
				n++
			}
			size := int(binary.LittleEndian.Uint32(b[4:]))
			b = b[min(len(b), 8+size+size&1):]
		}
	}
	return n
}

// drawnPNG takes the texts out of a PNG. Nobody sees them, and the web view
// unpacks each: 900 of 8 KB, 7.9 MB each when unpacked, held the screen for 12 s
// and took 6.6 GB. Colours (iCCP) and the turn of the camera (eXIf) stay. The
// lengths are the file's own word: one that leads out of it ends the walk.
func drawnPNG(b []byte) []byte {
	out := append(make([]byte, 0, len(b)), b[:min(len(b), 8)]...)
	for b = b[len(out):]; len(b) >= 8; {
		name := string(b[4:8])
		n := int(min(int64(len(b)), int64(binary.BigEndian.Uint32(b))+12))
		if name == "IEND" {
			n = len(b)
		}
		if name != "tEXt" && name != "zTXt" && name != "iTXt" {
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	return append(out, b...)
}

func gifSize(b []byte) (w, h int) {
	w, h, frames := gifFrames(b)
	if frames == 0 {
		return 0, 0
	}
	return w, h
}

func gifFrames(b []byte) (w, h, frames int) {
	if len(b) < 13 {
		return 0, 0, 0
	}
	u16 := func(at int) int { return int(binary.LittleEndian.Uint16(b[at:])) }
	table := func(flags byte) int { // of colours
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	blocks := func(i int) int { // past the data blocks at i
		for i < len(b) && b[i] != 0 {
			i += 1 + int(b[i])
		}
		return i + 1
	}
	w, h = u16(6), u16(8)
	for i := 13 + table(b[10]); i < len(b); {
		switch b[i] {
		case 0x21: // extension: label, data
			i = blocks(i + 2)
		case 0x2c: // frame: left, top, width, height, flags, colours, code size, data
			if i+10 > len(b) {
				return 0, 0, 0
			}
			frames++
			w, h = max(w, u16(i+1)+u16(i+5)), max(h, u16(i+3)+u16(i+7))
			i = blocks(i + 10 + table(b[i+9]) + 1)
		default: // the end, or nothing a decoder goes on from
			i = len(b)
		}
	}
	return w, h, frames
}

// webpSize looks at the chunks in b, and with deep into the frames of a moving
// picture.
func webpSize(b []byte, deep bool) (w, h int) {
	u24 := func(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }
	add := func(x, y int) { w, h = max(w, x), max(h, y) }
	for len(b) >= 8 {
		name, n := string(b[:4]), int(binary.LittleEndian.Uint32(b[4:]))
		p := b[8:min(len(b), 8+n)]
		switch {
		case name == "VP8X" && len(p) >= 10:
			add(u24(p[4:])+1, u24(p[7:])+1)
		case name == "VP8 " && len(p) >= 10:
			add(int(binary.LittleEndian.Uint16(p[6:]))&0x3fff, int(binary.LittleEndian.Uint16(p[8:]))&0x3fff)
		case name == "VP8L" && len(p) >= 5:
			v := int(binary.LittleEndian.Uint32(p[1:]))
			add(v&0x3fff+1, v>>14&0x3fff+1)
		case name == "ANMF" && deep && len(p) >= 16:
			add(2*u24(p)+u24(p[6:])+1, 2*u24(p[3:])+u24(p[9:])+1)
			add(webpSize(p[16:], false))
		}
		b = b[min(len(b), 8+n+n&1):]
	}
	return w, h
}
