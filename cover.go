package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

// Noto Serif SC Black cut down to common simplified and traditional characters (SIL OFL 1.1).
//
//go:embed coverfont/muse.ttf
var coverTTF []byte

var coverFont = sync1(func() *opentype.Font {
	f, err := opentype.Parse(coverTTF)
	if err != nil {
		panic(err)
	}
	return f
})

type skin struct{ field, ink color.RGBA }

var skins = map[string]skin{
	"clean": {color.RGBA{0xfb, 0xb8, 0xad, 255}, color.RGBA{0x12, 0x21, 0x1c, 255}},
	"night": {color.RGBA{0x4a, 0x35, 0xa8, 255}, color.RGBA{0xef, 0xea, 0xfb, 255}},
	"paper": {color.RGBA{0xff, 0xd8, 0x4a, 255}, color.RGBA{0x1b, 0x1b, 0x1b, 255}},
}

const coverW, coverH = 1200, 630

// drawCover renders the picture social networks show for a link.
func drawCover(theme, title, sub string, faces [][]byte) ([]byte, error) {
	sk, ok := skins[theme]
	if !ok {
		sk = skins["clean"]
	}
	dst := image.NewRGBA(image.Rect(0, 0, coverW, coverH))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(sk.field), image.Point{}, draw.Src)
	imgs := []image.Image{}
	for _, b := range faces {
		// Check the size first: a tiny file can claim a huge canvas.
		if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width < 1 || c.Height < 1 || c.Width*c.Height > 4<<20 {
			continue
		}
		if m, _, err := image.Decode(bytes.NewReader(b)); err == nil {
			imgs = append(imgs, m)
		}
	}
	n, width := 0, coverW-160
	for _, k := range []int{4, 3, 2} {
		if len(imgs) >= k*k {
			n, width = k, coverW/2-120
			break
		}
	}
	for i := range n * n {
		x, y := i%n, i/n
		r := image.Rect(600+600*x/n, coverH*y/n, 600+600*(x+1)/n, coverH*(y+1)/n)
		paste(dst, r, imgs[i], sk, i%5 != 3)
	}
	size, lines := 112.0, []string(nil)
	for ; ; size -= 6 {
		lines = wrap(title, size, width)
		// Shrink a little rather than leave one character alone on the last line.
		alone := len(lines) > 1 && len([]rune(strings.TrimSpace(lines[len(lines)-1]))) == 1 && size > 70
		if len(lines) <= 3 && !alone || size <= 46 {
			break
		}
	}
	if len(lines) > 5 {
		lines = lines[:5]
	}
	step := int(size * 1.16)
	y := (coverH-step*len(lines)-70)/2 + int(size*.9)
	for _, l := range lines {
		write(dst, l, size, 80, y, sk.ink)
		y += step
	}
	write(dst, sub, 28, 80, y, sk.ink)
	var out bytes.Buffer
	err := png.Encode(&out, dst)
	return out.Bytes(), err
}

// paste fills r with m, cropped to fit and optionally printed in the skin's own inks.
func paste(dst *image.RGBA, r image.Rectangle, m image.Image, sk skin, tint bool) {
	b := m.Bounds()
	if w := b.Dy() * r.Dx() / r.Dy(); w < b.Dx() {
		b.Min.X += (b.Dx() - w) / 2
		b.Max.X = b.Min.X + w
	} else if h := b.Dx() * r.Dy() / r.Dx(); h < b.Dy() {
		b.Min.Y += (b.Dy() - h) / 2
		b.Max.Y = b.Min.Y + h
	}
	draw.CatmullRom.Scale(dst, r, m, b, draw.Over, nil)
	if !tint {
		return
	}
	mix := func(a, b uint8, t int) uint8 { return uint8((int(a)*(255-t) + int(b)*t) / 255) }
	dark := color.RGBA{0x20, 0x10, 0x12, 255}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			l := int(color.GrayModel.Convert(dst.RGBAAt(x, y)).(color.Gray).Y)
			lo, hi, t := dark, sk.field, l*255/170
			if l > 170 {
				lo, hi, t = sk.field, color.RGBA{255, 255, 255, 255}, (l-170)*3
			}
			dst.SetRGBA(x, y, color.RGBA{mix(lo.R, hi.R, t), mix(lo.G, hi.G, t), mix(lo.B, hi.B, t), 255})
		}
	}
}

func face(size float64) font.Face {
	f, err := opentype.NewFace(coverFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err) // only for invalid options
	}
	return f
}

func write(dst draw.Image, s string, size float64, x, y int, c color.Color) {
	f := face(size)
	defer f.Close()
	(&font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, y)}).DrawString(known(s))
}

// known drops characters the font lacks, such as emoji.
func known(s string) string {
	return strings.Map(func(r rune) rune {
		if i, err := coverFont().GlyphIndex(nil, r); err != nil || i == 0 {
			return -1
		}
		return r
	}, s)
}

// wrap breaks between Chinese characters or between Latin words.
func wrap(s string, size float64, width int) []string {
	f := face(size)
	defer f.Close()
	var words []string
	for _, r := range known(s) {
		if n := len(words); r < 0x2e80 && r != ' ' && n > 0 && []rune(words[n-1])[0] < 0x2e80 && !strings.HasSuffix(words[n-1], " ") {
			words[n-1] += string(r)
		} else {
			words = append(words, string(r))
		}
	}
	lines := []string{""}
	for _, w := range words {
		last := &lines[len(lines)-1]
		if *last != "" && font.MeasureString(f, strings.TrimSpace(*last+w)).Ceil() > width {
			lines = append(lines, strings.TrimLeft(w, " "))
			continue
		}
		*last += w
	}
	return lines
}

// coverCache keeps finished pictures; drawing is serialized so bursts cannot use up the CPU.
type coverCache struct {
	mu   sync.Mutex
	pics map[string]coverPic
}

type coverPic struct {
	key string
	png []byte
}

func (s *Server) sendCover(w http.ResponseWriter, name string, v *Site, title, sub string) error {
	icons, err := s.st.ReadyIcons(v)
	if err != nil {
		return err
	}
	key := fmt.Sprint(v.ID, v.Rev, len(icons), title, sub, v.Theme)
	s.covers.mu.Lock()
	defer s.covers.mu.Unlock()
	pic, ok := s.covers.pics[name]
	if !ok || pic.key != key {
		var faces [][]byte
		for _, it := range v.Faces(icons, 20) {
			var b []byte
			if s.st.db.QueryRow(`SELECT data FROM icons WHERE id=?`, it.IconID()).Scan(&b) == nil {
				faces = append(faces, b)
			}
		}
		b, err := drawCover(v.Theme, title, sub, faces)
		if err != nil {
			return err
		}
		if len(s.covers.pics) >= 100 {
			clear(s.covers.pics)
		}
		pic = coverPic{key, b}
		s.covers.pics[name] = pic
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, err = w.Write(pic.png)
	return err
}

func (s *Server) siteCover(w http.ResponseWriter, r *http.Request) {
	v, err := s.st.PublicSite(r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.sendCover(w, "s/"+v.Slug, v, v.Title, fmt.Sprintf("%s 编，收录 %d 条", v.Owner, v.Count())); err != nil {
		writeErr(w, err)
	}
}

func (s *Server) homeCover(w http.ResponseWriter, _ *http.Request) {
	l, err := s.listed()
	if err != nil {
		writeErr(w, err)
		return
	}
	v := &Site{Theme: "clean"}
	if len(l) > 0 {
		v = l[0]
	}
	if err := s.sendCover(w, "", v, projectName, "把好链接，编成一本导航"); err != nil {
		writeErr(w, err)
	}
}
