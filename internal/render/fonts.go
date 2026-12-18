package render

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// fontRef points at one face inside a font file (index > 0 only for .ttc collections).
type fontRef struct {
	path  string
	index int
}

type family struct {
	name    string
	regular *fontRef
	bold    *fontRef
	any     *fontRef // fallback if neither regular nor bold was found
}

var (
	fontMu     sync.Mutex
	families   = map[string]*family{} // key: lower-case family name
	scanDone   bool
	parsed     = map[fontRef]*opentype.Font{}
	faces      = map[string]font.Face{}
	fallbackR  *opentype.Font
	fallbackB  *opentype.Font
	fallbackOK bool
)

// ScanFonts indexes all font files in dirs (only the name tables are read).
func ScanFonts(dirs []string) {
	found := map[string]*family{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				continue
			}
			indexFile(filepath.Join(dir, e.Name()), ext == ".ttc", found)
		}
	}
	fontMu.Lock()
	families = found
	scanDone = true
	fontMu.Unlock()
}

func indexFile(path string, collection bool, out map[string]*family) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var fonts []*sfnt.Font
	if collection {
		c, err := sfnt.ParseCollectionReaderAt(f)
		if err != nil {
			return
		}
		for i := 0; i < c.NumFonts(); i++ {
			ft, err := c.Font(i)
			if err == nil {
				fonts = append(fonts, ft)
			}
		}
	} else {
		ft, err := sfnt.ParseReaderAt(f)
		if err != nil {
			return
		}
		fonts = append(fonts, ft)
	}
	var buf sfnt.Buffer
	for i, ft := range fonts {
		fam, _ := ft.Name(&buf, sfnt.NameIDTypographicFamily)
		sub, _ := ft.Name(&buf, sfnt.NameIDTypographicSubfamily)
		if fam == "" {
			fam, _ = ft.Name(&buf, sfnt.NameIDFamily)
			sub, _ = ft.Name(&buf, sfnt.NameIDSubfamily)
		}
		fam = strings.TrimSpace(fam)
		if fam == "" || strings.HasPrefix(fam, ".") {
			continue
		}
		key := strings.ToLower(fam)
		fe := out[key]
		if fe == nil {
			fe = &family{name: fam}
			out[key] = fe
		}
		ref := &fontRef{path: path, index: i}
		s := strings.ToLower(strings.TrimSpace(sub))
		switch {
		case strings.Contains(s, "italic") || strings.Contains(s, "oblique"):
			if fe.any == nil {
				fe.any = ref
			}
		case s == "bold":
			fe.bold = ref
		case s == "regular" || s == "normal" || s == "book" || s == "roman" || s == "":
			fe.regular = ref
		default:
			if fe.any == nil {
				fe.any = ref
			}
		}
	}
}

// Families returns the sorted list of installed font family names.
func Families() []string {
	fontMu.Lock()
	defer fontMu.Unlock()
	out := make([]string, 0, len(families))
	for _, f := range families {
		if f.regular != nil || f.bold != nil {
			out = append(out, f.name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func loadRef(r fontRef) *opentype.Font {
	if f, ok := parsed[r]; ok {
		return f
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		parsed[r] = nil
		return nil
	}
	var f *opentype.Font
	if r.index > 0 || strings.HasSuffix(strings.ToLower(r.path), ".ttc") {
		c, err := opentype.ParseCollection(data)
		if err == nil {
			f, _ = c.Font(r.index)
		}
	} else {
		f, _ = opentype.Parse(data)
	}
	parsed[r] = f
	return f
}

func fallback(bold bool) *opentype.Font {
	if !fallbackOK {
		fallbackR, _ = opentype.Parse(goregular.TTF)
		fallbackB, _ = opentype.Parse(gobold.TTF)
		fallbackOK = true
	}
	if bold {
		return fallbackB
	}
	return fallbackR
}

// faceFor returns a cached face; unknown families fall back to Go's bundled font.
func faceFor(name string, bold bool, px float64) font.Face {
	fontMu.Lock()
	defer fontMu.Unlock()
	px = float64(int(px*2+0.5)) / 2
	if px < 4 {
		px = 4
	}
	key := strings.ToLower(name) + "|" + boolStr(bold) + "|" + ftoa(px)
	if f, ok := faces[key]; ok {
		return f
	}
	var ft *opentype.Font
	if fe := families[strings.ToLower(strings.TrimSpace(name))]; fe != nil {
		pick := fe.regular
		if bold && fe.bold != nil {
			pick = fe.bold
		}
		if pick == nil {
			pick = fe.bold
		}
		if pick == nil {
			pick = fe.any
		}
		if pick != nil {
			ft = loadRef(*pick)
		}
	}
	if ft == nil {
		ft = fallback(bold)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		face, _ = opentype.NewFace(fallback(bold), &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingNone})
	}
	if len(faces) > 400 { // keep the cache bounded
		faces = map[string]font.Face{}
	}
	faces[key] = face
	return face
}

func boolStr(b bool) string {
	if b {
		return "b"
	}
	return "r"
}
