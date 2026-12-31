package parser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

// pdfGlyph is an engine-agnostic character glyph positioned in PDF user-space points
// (origin at bottom-left, Y increases upwards, X increases rightwards).
type pdfGlyph struct {
	S           string
	X           float64
	Y           float64
	W           float64
	FontSize    float64
	SpaceBefore bool // true when PDFium emitted an explicit space before this glyph
	TightBox    bool // true when W is a tight ink box (FPDFText_GetCharBox) rather than font advance
	IsMono      bool // true when rendered with a monospace font (Courier, Consolas, Menlo, Fira Code, etc.)
}

// pdfPageImage holds an embedded raster image or cropped vector figure extracted from a PDF
// page along with its user-space bounding box for Y-ordered interleaving into Markdown.
type pdfPageImage struct {
	PageNo         int
	Filename       string
	Data           []byte
	Left           float64
	Bottom         float64
	Right          float64
	Top            float64
	Y              float64
	WidthPt        float64
	HeightPt       float64
	Hash           [32]byte
	IsVectorFigure bool
	FallbackText   string
}

type pdfiumPageGlyphs struct {
	PageNo int
	Glyphs []pdfGlyph
	Images []pdfPageImage
	Err    error
}

var (
	//go:embed fonts/wqy-microhei.ttc
	embeddedCJKFonts embed.FS

	pdfiumPoolOnce sync.Once
	pdfiumPoolInst pdfium.Pool
	pdfiumPoolErr  error
)

type pdfiumFontMount struct {
	rel  string // clean relative path under /usr, e.g. "share/fonts/cjk"
	fsys fs.FS
}

// buildPDFiumFontFSConfig maps the embedded WenQuanYi Micro Hei CJK fallback font
// (at /usr/share/fonts/cjk) together with existing host OS font directories into the Linux
// font paths scanned by WASM PDFium (/usr/share/fonts and /usr/local/share/fonts) as a
// read-only virtual filesystem rooted at /usr.
//
// Note: go-pdfium's webassembly.Config does not expose LibraryConfig.UserFontPaths and calls
// FPDF_InitLibrary() directly, which scans /usr/share/fonts and /usr/local/share/fonts.
// Mounting at /usr (instead of directly preopening /usr/share/fonts) is critical for WASI:
// PDFium's POSIX folder scanner calls stat("<dir>/..") on every readdir() entry before
// skipping "..". When /usr/share/fonts itself is the preopen root, stat("..") escapes the
// preopen and fails with EPERM, aborting directory scanning before any font is loaded.
// Hosting font mounts under a virtual /usr parent keeps ".." inside the preopen so PDFium
// reliably loads the embedded WenQuanYi Micro Hei font (matching PDFium's built-in Linux
// GB2312 fallback list) plus host CJK fonts across macOS, Windows, and Linux/Docker.
func buildPDFiumFontFSConfig() wazero.FSConfig {
	return buildPDFiumFontFSConfigWithHost(true)
}

func buildPDFiumFontFSConfigWithHost(includeHost bool) wazero.FSConfig {
	var mounts []pdfiumFontMount

	// Always mount the embedded open-source CJK fallback font at /usr/share/fonts/cjk
	// so unembedded STSong-Light / Adobe-GB1 / SimSun Chinese text renders reliably even
	// on macOS, Windows, or minimal Linux containers without CJK system fonts.
	if sub, err := fs.Sub(embeddedCJKFonts, "fonts"); err == nil {
		mounts = append(mounts, pdfiumFontMount{
			rel:  "share/fonts/cjk",
			fsys: sub,
		})
	}

	if includeHost {
		addHostDir := func(hostDir, relUnderUsr string) {
			if hostDir == "" || relUnderUsr == "" {
				return
			}
			info, err := os.Stat(hostDir)
			if err != nil || !info.IsDir() {
				return
			}
			mounts = append(mounts, pdfiumFontMount{
				rel:  relUnderUsr,
				fsys: os.DirFS(hostDir),
			})
		}

		switch runtime.GOOS {
		case "darwin":
			addHostDir("/System/Library/Fonts", "share/fonts/macos-sys")
			addHostDir("/System/Library/Fonts/Supplemental", "share/fonts/macos-supp")
			addHostDir("/Library/Fonts", "share/fonts/macos-lib")
		case "windows":
			winDir := strings.TrimSpace(os.Getenv("WINDIR"))
			if winDir == "" {
				winDir = `C:\Windows`
			}
			addHostDir(filepath.Join(winDir, "Fonts"), "share/fonts/win")
			if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
				addHostDir(filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"), "local/share/fonts/win-user")
			}
		default: // linux and other POSIX systems
			addHostDir("/usr/share/fonts", "share/fonts/host-sys")
			addHostDir("/usr/local/share/fonts", "local/share/fonts/host-local")
		}
	}

	if len(mounts) == 0 {
		return nil
	}
	usrFS := newPDFiumFontOverlayFS(mounts)
	if len(usrFS.mounts) == 0 {
		return nil
	}
	return wazero.NewFSConfig().WithFSMount(usrFS, "/usr")
}

// pdfiumFontOverlayFS exposes read-only font filesystems (embedded + host) beneath virtual
// directories under /usr (e.g. share/fonts/cjk, share/fonts/macos-sys) so WASI
// path_filestat_get("..") on /usr/share/fonts stays inside the /usr preopen.
type pdfiumFontOverlayFS struct {
	mounts map[string]fs.FS
	vdirs  map[string][]string
}

func newPDFiumFontOverlayFS(pairs []pdfiumFontMount) *pdfiumFontOverlayFS {
	m := &pdfiumFontOverlayFS{
		mounts: make(map[string]fs.FS, len(pairs)),
		vdirs:  make(map[string][]string),
	}
	vset := make(map[string]map[string]struct{})
	addChild := func(parent, child string) {
		if vset[parent] == nil {
			vset[parent] = make(map[string]struct{})
		}
		vset[parent][child] = struct{}{}
	}
	for _, p := range pairs {
		rel := strings.Trim(path.Clean(p.rel), "/")
		if rel == "" || rel == "." || p.fsys == nil {
			continue
		}
		m.mounts[rel] = p.fsys
		parts := strings.Split(rel, "/")
		cur := "."
		for _, seg := range parts {
			addChild(cur, seg)
			if cur == "." {
				cur = seg
			} else {
				cur = cur + "/" + seg
			}
		}
	}
	for dir, kids := range vset {
		list := make([]string, 0, len(kids))
		for k := range kids {
			list = append(list, k)
		}
		sort.Strings(list)
		m.vdirs[dir] = list
	}
	return m
}

func (m *pdfiumFontOverlayFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if subFS, ok := m.mounts[name]; ok {
		return subFS.Open(".")
	}
	for prefix, subFS := range m.mounts {
		if strings.HasPrefix(name, prefix+"/") {
			return subFS.Open(strings.TrimPrefix(name, prefix+"/"))
		}
	}
	if kids, ok := m.vdirs[name]; ok {
		base := path.Base(name)
		if name == "." {
			base = "usr"
		}
		return &pdfiumVirtualDir{name: base, kids: kids}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

type pdfiumVirtualDirInfo struct{ name string }

func (v pdfiumVirtualDirInfo) Name() string       { return v.name }
func (v pdfiumVirtualDirInfo) Size() int64        { return 0 }
func (v pdfiumVirtualDirInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (v pdfiumVirtualDirInfo) ModTime() time.Time { return time.Time{} }
func (v pdfiumVirtualDirInfo) IsDir() bool        { return true }
func (v pdfiumVirtualDirInfo) Sys() any           { return nil }

type pdfiumVirtualDirEntry struct{ name string }

func (v pdfiumVirtualDirEntry) Name() string               { return v.name }
func (v pdfiumVirtualDirEntry) IsDir() bool                { return true }
func (v pdfiumVirtualDirEntry) Type() fs.FileMode          { return fs.ModeDir }
func (v pdfiumVirtualDirEntry) Info() (fs.FileInfo, error) { return pdfiumVirtualDirInfo{v.name}, nil }

type pdfiumVirtualDir struct {
	name string
	kids []string
	off  int
}

func (f *pdfiumVirtualDir) Stat() (fs.FileInfo, error) { return pdfiumVirtualDirInfo{f.name}, nil }
func (f *pdfiumVirtualDir) Read([]byte) (int, error)   { return 0, io.EOF }
func (f *pdfiumVirtualDir) Close() error               { return nil }
func (f *pdfiumVirtualDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		rem := f.kids[f.off:]
		f.off = len(f.kids)
		out := make([]fs.DirEntry, len(rem))
		for i, k := range rem {
			out[i] = pdfiumVirtualDirEntry{k}
		}
		return out, nil
	}
	if f.off >= len(f.kids) {
		return nil, io.EOF
	}
	end := f.off + n
	if end > len(f.kids) {
		end = len(f.kids)
	}
	out := make([]fs.DirEntry, 0, end-f.off)
	for _, k := range f.kids[f.off:end] {
		out = append(out, pdfiumVirtualDirEntry{k})
	}
	f.off = end
	return out, nil
}

// getPDFiumPool lazily initializes a process-wide pure-Go WebAssembly (wazero) PDFium pool.
// MaxIdle=1, MaxTotal=2 matches the 2-worker background parse pool to keep memory compact.
func getPDFiumPool() (pdfium.Pool, error) {
	pdfiumPoolOnce.Do(func() {
		pdfiumPoolInst, pdfiumPoolErr = webassembly.Init(webassembly.Config{
			MinIdle:      0,
			MaxIdle:      1,
			MaxTotal:     2,
			ReuseWorkers: true,
			FSConfig:     buildPDFiumFontFSConfig(),
			Stdout:       io.Discard,
			Stderr:       io.Discard,
		})
	})
	if pdfiumPoolErr != nil {
		return nil, fmt.Errorf("初始化内置 PDFium 引擎失败: %w", pdfiumPoolErr)
	}
	return pdfiumPoolInst, nil
}

func hasPDFHeader(data []byte) bool {
	if len(data) < 5 {
		return false
	}
	headLen := len(data)
	if headLen > 1024 {
		headLen = 1024
	}
	return bytes.Contains(data[:headLen], []byte("%PDF-"))
}

// extractGlyphsWithPDFium reads per-page Unicode glyphs with exact bounding boxes (X, Y, W)
// and rendered font sizes using embedded WASM PDFium.
func extractGlyphsWithPDFium(data []byte) ([]pdfiumPageGlyphs, int, error) {
	return extractGlyphsWithPDFiumWithProgress(data, nil)
}

func extractGlyphsWithPDFiumWithProgress(
	data []byte,
	onProgress func(done, total int, stage string),
) (pages []pdfiumPageGlyphs, totalPages int, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("PDF 解析异常: %v", r)
		}
	}()

	if !hasPDFHeader(data) {
		return nil, 0, errors.New("PDF 文件读取失败: not a PDF file: invalid header")
	}

	pool, err := getPDFiumPool()
	if err != nil {
		return nil, 0, err
	}

	inst, err := pool.GetInstance(30 * time.Second)
	if err != nil {
		return nil, 0, fmt.Errorf("获取 PDFium 解析实例失败: %w", err)
	}
	defer func() { _ = inst.Close() }()

	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, 0, fmt.Errorf("PDF 文件读取失败: %w", err)
	}
	defer func() {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	countResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, 0, fmt.Errorf("获取 PDF 页数失败: %w", err)
	}
	totalPages = countResp.PageCount
	if totalPages <= 0 {
		return nil, 0, nil
	}

	pages = make([]pdfiumPageGlyphs, 0, totalPages)
	for idx := 0; idx < totalPages; idx++ {
		glyphs, images, pageErr := extractPDFiumPageData(inst, doc.Document, idx)
		if pageErr != nil {
			pages = append(pages, pdfiumPageGlyphs{PageNo: idx + 1, Err: pageErr})
		} else {
			pages = append(pages, pdfiumPageGlyphs{
				PageNo: idx + 1,
				Glyphs: glyphs,
				Images: images,
			})
		}
		reportProgress(onProgress, idx+1, totalPages, fmt.Sprintf("正在解析第 %d/%d 页", idx+1, totalPages))
	}

	dedupPDFPageImages(pages, totalPages)
	return pages, totalPages, nil
}

// extractPDFiumPageData reads per-character glyphs (using FPDFText_GetCharOrigin.Y baseline
// and FPDFText_GetFontInfo monospace detection) and embedded raster images from a single page.
func extractPDFiumPageData(inst pdfium.Pdfium, docRef references.FPDF_DOCUMENT, pageIndex int) ([]pdfGlyph, []pdfPageImage, error) {
	pageResp, err := inst.FPDF_LoadPage(&requests.FPDF_LoadPage{
		Document: docRef,
		Index:    pageIndex,
	})
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		_, _ = inst.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pageResp.Page})
	}()

	glyphs, err := extractPDFiumTextGlyphs(inst, pageResp.Page)
	if err != nil {
		return nil, nil, err
	}

	images := extractPDFiumPageImages(inst, docRef, pageResp.Page, pageIndex+1, len(glyphs) > 0)
	if len(glyphs) > 0 {
		pageLines := buildPDFLines(orderGlyphsReadingFlow(glyphs))
		if vecFigs := extractPDFiumVectorFigures(inst, docRef, pageResp.Page, pageIndex+1, images, pageLines); len(vecFigs) > 0 {
			images = append(images, vecFigs...)
			sort.SliceStable(images, func(i, j int) bool {
				if math.Abs(images[i].Y-images[j].Y) > 4.0 {
					return images[i].Y > images[j].Y
				}
				return images[i].Left < images[j].Left
			})
		}
	}
	return glyphs, images, nil
}

func extractPDFiumTextGlyphs(inst pdfium.Pdfium, pageRef references.FPDF_PAGE) ([]pdfGlyph, error) {
	tpResp, err := inst.FPDFText_LoadPage(&requests.FPDFText_LoadPage{
		Page: requests.Page{
			ByReference: &pageRef,
		},
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = inst.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tpResp.TextPage})
	}()

	countResp, err := inst.FPDFText_CountChars(&requests.FPDFText_CountChars{
		TextPage: tpResp.TextPage,
	})
	if err != nil {
		return nil, err
	}
	charCount := countResp.Count
	if charCount <= 0 {
		return nil, nil
	}

	textPage := tpResp.TextPage
	glyphs := make([]pdfGlyph, 0, charCount)
	sawSpace := false

	for i := 0; i < charCount; i++ {
		uniResp, err := inst.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{
			TextPage: textPage,
			Index:    i,
		})
		if err != nil || uniResp.Unicode == 0 {
			continue
		}
		raw := pdfLigatureReplacer.Replace(string(rune(uniResp.Unicode)))
		if raw == "" || raw == "\x00" {
			continue
		}
		if raw == "\n" || raw == "\r" {
			sawSpace = false
			continue
		}
		// Preserve PDFium's font-metric word space signal without emitting zero-box space glyphs.
		if strings.TrimSpace(raw) == "" {
			sawSpace = true
			continue
		}

		var (
			x, w, boxH  float64
			bottom, top float64
			hasBox      bool
			tightBox    = true
			looseY      float64
			hasLooseY   bool
		)

		fetchLoose := func() (ll, lr, lb, lt float64, ok bool) {
			looseResp, lerr := inst.FPDFText_GetLooseCharBox(&requests.FPDFText_GetLooseCharBox{
				TextPage: textPage,
				Index:    i,
			})
			if lerr != nil {
				return 0, 0, 0, 0, false
			}
			ll = float64(looseResp.Rect.Left)
			lr = float64(looseResp.Rect.Right)
			lb = float64(looseResp.Rect.Bottom)
			lt = float64(looseResp.Rect.Top)
			if math.IsNaN(ll) || math.IsNaN(lr) || math.IsNaN(lb) || math.IsNaN(lt) ||
				math.IsInf(ll, 0) || math.IsInf(lr, 0) || math.IsInf(lb, 0) || math.IsInf(lt, 0) {
				return 0, 0, 0, 0, false
			}
			looseY = (lb + lt) / 2.0
			hasLooseY = true
			return ll, lr, lb, lt, true
		}

		if boxResp, berr := inst.FPDFText_GetCharBox(&requests.FPDFText_GetCharBox{
			TextPage: textPage,
			Index:    i,
		}); berr == nil &&
			!math.IsNaN(boxResp.Left) && !math.IsNaN(boxResp.Right) &&
			!math.IsNaN(boxResp.Bottom) && !math.IsNaN(boxResp.Top) &&
			!math.IsInf(boxResp.Left, 0) && !math.IsInf(boxResp.Right, 0) &&
			!math.IsInf(boxResp.Bottom, 0) && !math.IsInf(boxResp.Top, 0) {
			x = boxResp.Left
			w = boxResp.Right - boxResp.Left
			if w < 0 {
				w = 0
			}
			bottom = boxResp.Bottom
			top = boxResp.Top
			boxH = math.Abs(top - bottom)
			hasBox = true
		} else if ll, lr, lb, lt, ok := fetchLoose(); ok {
			x = ll
			w = lr - ll
			if w < 0 {
				w = 0
			}
			bottom = lb
			top = lt
			boxH = math.Abs(lt - lb)
			hasBox = true
			tightBox = false
		}
		if !hasBox {
			continue
		}

		// Primary Y coordinate: font typographic baseline from FPDFText_GetCharOrigin.
		// Fallback: loose char box vertical center, then tight char box vertical center.
		y := 0.0
		hasY := false
		if origResp, oerr := inst.FPDFText_GetCharOrigin(&requests.FPDFText_GetCharOrigin{
			TextPage: textPage,
			Index:    i,
		}); oerr == nil && !math.IsNaN(origResp.Y) && !math.IsInf(origResp.Y, 0) {
			y = origResp.Y
			hasY = true
		}
		if !hasY {
			if !hasLooseY {
				_, _, _, _, _ = fetchLoose()
			}
			if hasLooseY {
				y = looseY
				hasY = true
			} else {
				y = (bottom + top) / 2.0
				hasY = true
			}
		}

		fs := 0.0
		if fsResp, ferr := inst.FPDFText_GetFontSize(&requests.FPDFText_GetFontSize{
			TextPage: textPage,
			Index:    i,
		}); ferr == nil && fsResp.FontSize > 0 && !math.IsNaN(fsResp.FontSize) && !math.IsInf(fsResp.FontSize, 0) {
			fs = fsResp.FontSize
			if matResp, merr := inst.FPDFText_GetMatrix(&requests.FPDFText_GetMatrix{
				TextPage: textPage,
				Index:    i,
			}); merr == nil {
				m := matResp.Matrix
				scale := math.Sqrt(float64(m.C)*float64(m.C) + float64(m.D)*float64(m.D))
				if scale > 0 && !math.IsNaN(scale) && !math.IsInf(scale, 0) {
					fs *= scale
				}
			}
		}
		if fs <= 0 {
			fs = math.Max(6.0, boxH)
		}

		isMono := false
		if fiResp, fiErr := inst.FPDFText_GetFontInfo(&requests.FPDFText_GetFontInfo{
			TextPage: textPage,
			Index:    i,
		}); fiErr == nil && fiResp.FontName != "" {
			isMono = isMonospaceFontName(fiResp.FontName)
		}

		glyphs = append(glyphs, pdfGlyph{
			S:           raw,
			X:           x,
			Y:           y,
			W:           w,
			FontSize:    fs,
			SpaceBefore: sawSpace,
			TightBox:    tightBox,
			IsMono:      isMono,
		})
		sawSpace = false
	}

	return glyphs, nil
}

func isMonospaceFontName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	// Strip PDF subset prefix like "ABCDEF+JetBrainsMono-Regular".
	if idx := strings.IndexByte(lower, '+'); idx >= 0 && idx+1 < len(lower) {
		lower = lower[idx+1:]
	}
	if strings.Contains(lower, "firasans") || strings.Contains(lower, "fira sans") {
		return false
	}
	for _, kw := range []string{
		"mono", "courier", "consolas", "menlo", "monaco",
		"fira", "jetbrains", "code", "fixed", "inconsolata",
		"cascadia", "iosevka", "hack", "andale", "lucideconsole", "lucida console",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

const (
	pdfMinImagePt = 48.0
	pdfMinImagePx = 64
)

// extractPDFiumPageImages extracts meaningful embedded raster images (>= 48pt x 48pt and
// >= 64px x 64px) from a loaded PDF page, freeing every WASM bitmap immediately after encoding.
func extractPDFiumPageImages(
	inst pdfium.Pdfium,
	docRef references.FPDF_DOCUMENT,
	pageRef references.FPDF_PAGE,
	pageNo int,
	pageHasText bool,
) []pdfPageImage {
	cntResp, err := inst.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{
		Page: requests.Page{ByReference: &pageRef},
	})
	if err != nil || cntResp.Count <= 0 {
		return nil
	}

	var pageW, pageH float64
	if !pageHasText {
		if wResp, wErr := inst.FPDF_GetPageWidthF(&requests.FPDF_GetPageWidthF{
			Page: requests.Page{ByReference: &pageRef},
		}); wErr == nil {
			pageW = float64(wResp.PageWidth)
		}
		if hResp, hErr := inst.FPDF_GetPageHeightF(&requests.FPDF_GetPageHeightF{
			Page: requests.Page{ByReference: &pageRef},
		}); hErr == nil {
			pageH = float64(hResp.PageHeight)
		}
	}

	var out []pdfPageImage
	seenOnPage := make(map[[32]byte]struct{})

	for idx := 0; idx < cntResp.Count; idx++ {
		objResp, err := inst.FPDFPage_GetObject(&requests.FPDFPage_GetObject{
			Page:  requests.Page{ByReference: &pageRef},
			Index: idx,
		})
		if err != nil {
			continue
		}
		typeResp, err := inst.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{
			PageObject: objResp.PageObject,
		})
		if err != nil || typeResp.Type != enums.FPDF_PAGEOBJ_IMAGE {
			continue
		}

		boundsResp, err := inst.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{
			PageObject: objResp.PageObject,
		})
		if err != nil {
			continue
		}
		left := float64(boundsResp.Left)
		bottom := float64(boundsResp.Bottom)
		right := float64(boundsResp.Right)
		top := float64(boundsResp.Top)
		wPt := right - left
		hPt := top - bottom
		if math.IsNaN(wPt) || math.IsNaN(hPt) || wPt < pdfMinImagePt || hPt < pdfMinImagePt {
			continue
		}
		// Skip full-page raster scans on textless pages so pure scanned PDFs stay fast
		// and cleanly trigger the scanned-PDF / VLM auto-escalation path.
		if !pageHasText && pageW > 0 && pageH > 0 && wPt >= pageW*0.85 && hPt >= pageH*0.85 {
			continue
		}

		if pxResp, pxErr := inst.FPDFImageObj_GetImagePixelSize(&requests.FPDFImageObj_GetImagePixelSize{
			ImageObject: objResp.PageObject,
		}); pxErr == nil && (pxResp.Width < pdfMinImagePx || pxResp.Height < pdfMinImagePx) {
			continue
		}

		var bmpRef references.FPDF_BITMAP
		if rendResp, rErr := inst.FPDFImageObj_GetRenderedBitmap(&requests.FPDFImageObj_GetRenderedBitmap{
			Document:    docRef,
			Page:        requests.Page{ByReference: &pageRef},
			ImageObject: objResp.PageObject,
		}); rErr == nil && rendResp.Bitmap != "" {
			bmpRef = rendResp.Bitmap
		} else if rawResp, bErr := inst.FPDFImageObj_GetBitmap(&requests.FPDFImageObj_GetBitmap{
			ImageObject: objResp.PageObject,
		}); bErr == nil && rawResp.Bitmap != "" {
			bmpRef = rawResp.Bitmap
		}
		if bmpRef == "" {
			continue
		}

		pngBytes, encErr := encodePDFiumBitmapToPNG(inst, bmpRef)
		if encErr != nil || len(pngBytes) == 0 {
			continue
		}
		hash := sha256.Sum256(pngBytes)
		if _, dup := seenOnPage[hash]; dup {
			continue
		}
		seenOnPage[hash] = struct{}{}

		out = append(out, pdfPageImage{
			PageNo:   pageNo,
			Data:     pngBytes,
			Left:     left,
			Bottom:   bottom,
			Right:    right,
			Top:      top,
			Y:        (bottom + top) / 2.0,
			WidthPt:  wPt,
			HeightPt: hPt,
			Hash:     hash,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if math.Abs(out[i].Y-out[j].Y) > 4.0 {
			return out[i].Y > out[j].Y
		}
		return out[i].Left < out[j].Left
	})
	return out
}

// encodePDFiumBitmapToPNG copies a PDFium bitmap out of WASM memory into an opaque
// white-composited PNG and unconditionally destroys the WASM bitmap handle before returning.
func encodePDFiumBitmapToPNG(inst pdfium.Pdfium, bmpRef references.FPDF_BITMAP) ([]byte, error) {
	defer func() {
		_, _ = inst.FPDFBitmap_Destroy(&requests.FPDFBitmap_Destroy{Bitmap: bmpRef})
	}()

	wResp, err := inst.FPDFBitmap_GetWidth(&requests.FPDFBitmap_GetWidth{Bitmap: bmpRef})
	if err != nil {
		return nil, err
	}
	hResp, err := inst.FPDFBitmap_GetHeight(&requests.FPDFBitmap_GetHeight{Bitmap: bmpRef})
	if err != nil {
		return nil, err
	}
	width, height := wResp.Width, hResp.Height
	if width < pdfMinImagePx || height < pdfMinImagePx {
		return nil, nil
	}

	strideResp, err := inst.FPDFBitmap_GetStride(&requests.FPDFBitmap_GetStride{Bitmap: bmpRef})
	if err != nil {
		return nil, err
	}
	fmtResp, err := inst.FPDFBitmap_GetFormat(&requests.FPDFBitmap_GetFormat{Bitmap: bmpRef})
	if err != nil {
		return nil, err
	}
	bufResp, err := inst.FPDFBitmap_GetBuffer(&requests.FPDFBitmap_GetBuffer{Bitmap: bmpRef})
	if err != nil {
		return nil, err
	}

	stride := strideResp.Stride
	src := bufResp.Buffer
	if stride <= 0 || len(src) < stride*height {
		return nil, errors.New("PDFium bitmap buffer truncated")
	}

	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	switch fmtResp.Format {
	case enums.FPDF_BITMAP_FORMAT_GRAY:
		for y := 0; y < height; y++ {
			rowOff := y * stride
			for x := 0; x < width; x++ {
				v := src[rowOff+x]
				dst.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
			}
		}
	case enums.FPDF_BITMAP_FORMAT_BGR:
		for y := 0; y < height; y++ {
			rowOff := y * stride
			for x := 0; x < width; x++ {
				p := rowOff + x*3
				dst.SetRGBA(x, y, color.RGBA{R: src[p+2], G: src[p+1], B: src[p], A: 255})
			}
		}
	case enums.FPDF_BITMAP_FORMAT_BGRX:
		for y := 0; y < height; y++ {
			rowOff := y * stride
			for x := 0; x < width; x++ {
				p := rowOff + x*4
				dst.SetRGBA(x, y, color.RGBA{R: src[p+2], G: src[p+1], B: src[p], A: 255})
			}
		}
	case enums.FPDF_BITMAP_FORMAT_BGRA:
		for y := 0; y < height; y++ {
			rowOff := y * stride
			for x := 0; x < width; x++ {
				p := rowOff + x*4
				b, g, r, a := uint32(src[p]), uint32(src[p+1]), uint32(src[p+2]), uint32(src[p+3])
				if a == 255 {
					dst.SetRGBA(x, y, color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255})
				} else if a == 0 {
					dst.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
				} else {
					inv := 255 - a
					dst.SetRGBA(x, y, color.RGBA{
						R: uint8((r*a + 255*inv) / 255),
						G: uint8((g*a + 255*inv) / 255),
						B: uint8((b*a + 255*inv) / 255),
						A: 255,
					})
				}
			}
		}
	default:
		return nil, fmt.Errorf("unsupported PDFium bitmap format: %d", fmtResp.Format)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// dedupPDFPageImages removes repeated cross-page header/footer decorations and recurring small
// logos by PNG SHA-256 hash, then assigns stable sequential filenames (pdf_p04_img01.png).
func dedupPDFPageImages(pages []pdfiumPageGlyphs, totalPages int) {
	if len(pages) == 0 {
		return
	}

	hashPageCount := make(map[[32]byte]int)
	hashIsSmallLogo := make(map[[32]byte]bool)
	for _, pg := range pages {
		seen := make(map[[32]byte]struct{})
		for _, img := range pg.Images {
			if _, ok := seen[img.Hash]; !ok {
				seen[img.Hash] = struct{}{}
				hashPageCount[img.Hash]++
			}
			if img.WidthPt < 160 && img.HeightPt < 120 {
				hashIsSmallLogo[img.Hash] = true
			}
		}
	}

	minRepeatPages := 0
	if totalPages >= 3 {
		minRepeatPages = int(math.Ceil(float64(totalPages) * 0.40))
		if minRepeatPages < 2 {
			minRepeatPages = 2
		}
	}

	dropHash := make(map[[32]byte]bool)
	for h, cnt := range hashPageCount {
		if cnt >= 2 && hashIsSmallLogo[h] {
			dropHash[h] = true
		} else if minRepeatPages > 0 && cnt >= minRepeatPages {
			dropHash[h] = true
		}
	}

	assignedName := make(map[[32]byte]string)
	for i := range pages {
		if len(pages[i].Images) == 0 {
			continue
		}
		kept := make([]pdfPageImage, 0, len(pages[i].Images))
		imgSeq := 0
		figSeq := 0
		for _, img := range pages[i].Images {
			if dropHash[img.Hash] {
				continue
			}
			if prevName, exists := assignedName[img.Hash]; exists {
				img.Filename = prevName
			} else if img.IsVectorFigure {
				figSeq++
				img.Filename = fmt.Sprintf("pdf_p%02d_fig%02d.png", pages[i].PageNo, figSeq)
				assignedName[img.Hash] = img.Filename
			} else {
				imgSeq++
				img.Filename = fmt.Sprintf("pdf_p%02d_img%02d.png", pages[i].PageNo, imgSeq)
				assignedName[img.Hash] = img.Filename
			}
			kept = append(kept, img)
		}
		pages[i].Images = kept
	}
}

// renderPDFPagesWithPDFium renders up to maxPages of a PDF to opaque white-background PNGs
// at 150 DPI using embedded WASM PDFium, returning both the PNG slices and real total page count.
func renderPDFPagesWithPDFium(ctx context.Context, data []byte, maxPages int) (pngs [][]byte, totalPages int, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("PDF 页面渲染异常: %v", r)
		}
	}()

	if !hasPDFHeader(data) {
		return nil, 0, errors.New("PDF 文件读取失败: not a PDF file: invalid header")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if maxPages <= 0 {
		maxPages = 12
	}

	pool, err := getPDFiumPool()
	if err != nil {
		return nil, 0, err
	}

	acqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	inst, err := pool.GetInstanceWithContext(acqCtx)
	if err != nil {
		return nil, 0, fmt.Errorf("获取 PDFium 渲染实例失败: %w", err)
	}
	defer func() { _ = inst.Close() }()

	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, 0, fmt.Errorf("PDF 文件读取失败: %w", err)
	}
	defer func() {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	countResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, 0, fmt.Errorf("获取 PDF 页数失败: %w", err)
	}
	totalPages = countResp.PageCount
	if totalPages <= 0 {
		return nil, 0, nil
	}

	limit := totalPages
	if limit > maxPages {
		limit = maxPages
	}

	pngs = make([][]byte, 0, limit)
	for idx := 0; idx < limit; idx++ {
		if err := ctx.Err(); err != nil {
			return nil, totalPages, err
		}

		rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
			Page: requests.Page{
				ByIndex: &requests.PageByIndex{
					Document: doc.Document,
					Index:    idx,
				},
			},
			DPI: 150,
		})
		if err != nil {
			return nil, totalPages, fmt.Errorf("PDFium 渲染第 %d 页失败: %w", idx+1, err)
		}

		pngBytes, encErr := encodeRenderedPageWhitePNG(rendered.Result.RenderedImage, rendered.Result.HasTransparency)
		// Immediately release WASM bitmap buffer before moving to the next page.
		rendered.Cleanup()
		if encErr != nil {
			return nil, totalPages, fmt.Errorf("编码第 %d 页 PNG 失败: %w", idx+1, encErr)
		}
		pngs = append(pngs, pngBytes)
	}

	return pngs, totalPages, nil
}

func encodeRenderedPageWhitePNG(src image.Image, hasTransparency bool) ([]byte, error) {
	if src == nil {
		return nil, errors.New("空渲染图像")
	}
	var outImg image.Image = src
	if hasTransparency {
		bounds := src.Bounds()
		canvas := image.NewRGBA(bounds)
		draw.Draw(canvas, bounds, image.White, image.Point{}, draw.Src)
		draw.Draw(canvas, bounds, src, bounds.Min, draw.Over)
		outImg = canvas
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, outImg); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// probePDFPageCountWithPDFium returns the exact total page count of a PDF via embedded PDFium.
func probePDFPageCountWithPDFium(data []byte) (n int) {
	defer func() {
		if recover() != nil {
			n = 0
		}
	}()
	if !hasPDFHeader(data) {
		return 0
	}
	pool, err := getPDFiumPool()
	if err != nil {
		return 0
	}
	inst, err := pool.GetInstance(15 * time.Second)
	if err != nil {
		return 0
	}
	defer func() { _ = inst.Close() }()

	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return 0
	}
	defer func() {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	countResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return 0
	}
	return countResp.PageCount
}
