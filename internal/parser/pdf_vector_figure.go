package parser

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/draw"
	"image/png"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

const (
	vectorMinPathPt           = 2.0
	vectorClusterGapPt        = 16.0
	vectorMinClusterCount     = 6
	vectorMinRichClusterCount = 3
	vectorMinFigureW          = 180.0
	vectorMinFigureH          = 90.0
	vectorMinRichFigureW      = 110.0
	vectorMinRichFigureH      = 80.0
	vectorOuterLabelLRGapPt   = 40.0
	vectorOuterLabelLRYPadPt  = 24.0
	vectorOuterLabelTBGapPt   = 30.0
	vectorOuterLabelTBXPadPt  = 24.0
	vectorOuterLabelMaxRunes  = 24
	vectorCropPadPt           = 6.0
	vectorRenderDPI           = 150
)

var (
	reChartCaptionPrefix = regexp.MustCompile(`^(?:图|表|Fig(?:ure)?\.?|Table)\s*\d+`)
	reChartHeadingPrefix = regexp.MustCompile(`^(?:第[一二三四五六七八九十百\d]+[章节篇部]|[1-9]\d*\.\d+(?:\.\d+)*\s+(?:[\p{Han}]|[A-Za-z]{4,}))`)
	reChartPageNoOnly    = regexp.MustCompile(`^第\s*\d+\s*页$`)
)

// pdfVectorBox represents a single filtered vector path bounding box on a PDF page
// together with lightweight visual features used to separate diagrams from plain table grids.
type pdfVectorBox struct {
	Left            float64
	Bottom          float64
	Right           float64
	Top             float64
	HasCurve        bool // path contains at least one cubic Bezier segment (rounded box / arc / curve)
	HasNonWhiteFill bool // path has a visible non-white fill color (colored block / badge / bar)
	IsSmallShape    bool // small visual element such as an arrowhead, connector dot, or node icon
	IsThinAxisLine  bool // axis-aligned stroke line (width <= 4pt or height <= 4pt)
}

// pdfVectorCluster is a connected bounding box formed by merging overlapping or nearby
// (<= 16pt) vector paths on a PDF page.
type pdfVectorCluster struct {
	Left             float64
	Bottom           float64
	Right            float64
	Top              float64
	Count            int
	CurveCount       int
	FilledShapeCount int
	SmallShapeCount  int
	ThinAxisCount    int
}

type pdfRect struct {
	Left, Bottom, Right, Top float64
}

// extractPDFiumVectorFigures detects vector architecture diagrams / flowcharts / charts drawn
// with FPDF_PAGEOBJ_PATH objects, renders the page once at 150 DPI if at least one candidate
// region exists, crops each figure box in pixel coordinates, and returns PNG pdfPageImages.
func extractPDFiumVectorFigures(
	inst pdfium.Pdfium,
	docRef references.FPDF_DOCUMENT,
	pageRef references.FPDF_PAGE,
	pageNo int,
	existingImages []pdfPageImage,
	pageLines []pdfLine,
) []pdfPageImage {
	cntResp, err := inst.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{
		Page: requests.Page{ByReference: &pageRef},
	})
	if err != nil || cntResp.Count <= 0 {
		return nil
	}

	wResp, wErr := inst.FPDF_GetPageWidthF(&requests.FPDF_GetPageWidthF{
		Page: requests.Page{ByReference: &pageRef},
	})
	hResp, hErr := inst.FPDF_GetPageHeightF(&requests.FPDF_GetPageHeightF{
		Page: requests.Page{ByReference: &pageRef},
	})
	if wErr != nil || hErr != nil {
		return nil
	}
	pageW, pageH := float64(wResp.PageWidth), float64(hResp.PageHeight)
	if pageW <= 0 || pageH <= 0 {
		return nil
	}

	// 1. Collect candidate vector paths and horizontal divider/border lines.
	rawBoxes, hLines := collectPDFiumVectorPaths(inst, pageRef, cntResp.Count, pageW*pageH, existingImages)
	if len(rawBoxes) < vectorMinRichClusterCount {
		return nil
	}

	// 2. Cluster vector paths, filter diagrams/charts, and absorb nearby outer labels/axis ticks.
	bodyFS := computeBodyFontSizeFromLines(pageLines)
	tableRects := detectPDFTableRects(pageLines, bodyFS)
	clusters := clusterVectorBoxes(rawBoxes, vectorClusterGapPt)
	candidates := filterVectorFigureClusters(clusters, existingImages, tableRects, pageW, pageH)
	if len(candidates) == 0 {
		return nil
	}
	origCandidates := make([]pdfVectorCluster, len(candidates))
	copy(origCandidates, candidates)
	for i := range candidates {
		candidates[i] = expandVectorClusterWithOuterLabels(candidates[i], pageLines, tableRects, bodyFS, pageW, pageH)
	}

	// 3. Render the page once at 150 DPI.
	rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByReference: &pageRef},
		DPI:  vectorRenderDPI,
	})
	if err != nil {
		return nil
	}
	defer rendered.Cleanup()

	pageImg := ensureOpaqueWhiteImage(rendered.Result.RenderedImage, rendered.Result.HasTransparency)
	if pageImg == nil {
		return nil
	}

	bounds := pageImg.Bounds()
	imgW, imgH := float64(bounds.Dx()), float64(bounds.Dy())
	if imgW <= 0 || imgH <= 0 {
		return nil
	}
	scaleX := imgW / pageW
	scaleY := imgH / pageH

	// 4. Clamp each crop box against adjacent borders/text and crop into PNG assets.
	out := make([]pdfPageImage, 0, len(candidates))
	for i, cl := range candidates {
		cropLeft, cropBottom, cropRight, cropTop := clampVectorCropBox(
			cl, origCandidates[i], pageLines, tableRects, hLines, vectorCropPadPt, pageW, pageH,
		)
		// Convert PDF coordinates (bottom-left origin, Y upwards) to image pixel coordinates
		// (top-left origin, Y downwards).
		x0 := clampInt(int(math.Floor(cropLeft*scaleX)), 0, bounds.Dx())
		x1 := clampInt(int(math.Ceil(cropRight*scaleX)), 0, bounds.Dx())
		y0 := clampInt(int(math.Floor((pageH-cropTop)*scaleY)), 0, bounds.Dy())
		y1 := clampInt(int(math.Ceil((pageH-cropBottom)*scaleY)), 0, bounds.Dy())

		cropW, cropH := x1-x0, y1-y0
		if cropW < pdfMinImagePx || cropH < pdfMinImagePx {
			continue
		}

		crop := image.NewRGBA(image.Rect(0, 0, cropW, cropH))
		srcPt := image.Pt(bounds.Min.X+x0, bounds.Min.Y+y0)
		draw.Draw(crop, crop.Bounds(), pageImg, srcPt, draw.Src)

		var pngBuf bytes.Buffer
		if err := png.Encode(&pngBuf, crop); err != nil || pngBuf.Len() == 0 {
			continue
		}
		pngBytes := pngBuf.Bytes()
		out = append(out, pdfPageImage{
			PageNo:         pageNo,
			Data:           pngBytes,
			Left:           cl.Left,
			Bottom:         cl.Bottom,
			Right:          cl.Right,
			Top:            cl.Top,
			Y:              (cl.Bottom + cl.Top) / 2.0,
			WidthPt:        cl.Right - cl.Left,
			HeightPt:       cl.Top - cl.Bottom,
			Hash:           sha256.Sum256(pngBytes),
			IsVectorFigure: true,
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

// collectPDFiumVectorPaths scans all FPDF_PAGEOBJ_PATH objects on a page, returning both
// candidate diagram path boxes and horizontal divider/table border lines (w >= 40pt, h <= 3pt).
func collectPDFiumVectorPaths(
	inst pdfium.Pdfium,
	pageRef references.FPDF_PAGE,
	objCount int,
	pageArea float64,
	existingImages []pdfPageImage,
) (rawBoxes []pdfVectorBox, hLines []pdfRect) {
	for idx := 0; idx < objCount; idx++ {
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
		if err != nil || typeResp.Type != enums.FPDF_PAGEOBJ_PATH {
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
		w := right - left
		h := top - bottom
		if math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) {
			continue
		}
		// Record horizontal divider / table border lines (w >= 40pt, h <= 3pt) before filtering
		// ultra-thin strokes so clampVectorCropBox can stop padding cleanly outside adjacent borders.
		if w >= 40.0 && h <= 3.0 && w*h <= pageArea*0.85 {
			hLines = append(hLines, pdfRect{Left: left, Bottom: bottom, Right: right, Top: top})
		}
		// Skip page-level background frames (>85% page area) and ultra-thin single divider lines.
		if w*h > pageArea*0.85 || w < vectorMinPathPt || h < vectorMinPathPt {
			continue
		}
		if isBoxCoveredByImages(left, bottom, right, top, existingImages, 0.70) {
			continue
		}

		box := pdfVectorBox{
			Left:           left,
			Bottom:         bottom,
			Right:          right,
			Top:            top,
			IsSmallShape:   w <= 28.0 && h <= 28.0,
			IsThinAxisLine: w <= 4.0 || h <= 4.0,
		}
		inspectPDFiumPathStyle(inst, objResp.PageObject, &box)
		rawBoxes = append(rawBoxes, box)
	}
	return rawBoxes, hLines
}

func inspectPDFiumPathStyle(inst pdfium.Pdfium, pathObj references.FPDF_PAGEOBJECT, box *pdfVectorBox) {
	if dm, err := inst.FPDFPath_GetDrawMode(&requests.FPDFPath_GetDrawMode{
		PageObject: pathObj,
	}); err == nil && dm.FillMode != enums.FPDF_FILLMODE_NONE {
		if fc, ferr := inst.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{
			PageObject: pathObj,
		}); ferr == nil {
			c := fc.FillColor
			if c.A > 15 && !(c.R >= 245 && c.G >= 245 && c.B >= 245) {
				box.HasNonWhiteFill = true
			}
		}
	}

	if segCnt, err := inst.FPDFPath_CountSegments(&requests.FPDFPath_CountSegments{
		PageObject: pathObj,
	}); err == nil && segCnt.Count > 0 {
		limit := segCnt.Count
		if limit > 24 {
			limit = 24
		}
		for s := 0; s < limit; s++ {
			seg, serr := inst.FPDFPath_GetPathSegment(&requests.FPDFPath_GetPathSegment{
				PageObject: pathObj,
				Index:      s,
			})
			if serr != nil {
				continue
			}
			st, terr := inst.FPDFPathSegment_GetType(&requests.FPDFPathSegment_GetType{
				PathSegment: seg.PathSegment,
			})
			if terr == nil && st.Type == enums.FPDF_SEGMENT_BEZIERTO {
				box.HasCurve = true
				break
			}
		}
	}
}

// clusterVectorBoxes merges overlapping or nearby (distance <= gapPt) vector path boxes
// into connected clusters using fixed-point bounding-box union.
func clusterVectorBoxes(boxes []pdfVectorBox, gapPt float64) []pdfVectorCluster {
	if len(boxes) == 0 {
		return nil
	}

	clusters := make([]pdfVectorCluster, 0, len(boxes))
	for _, b := range boxes {
		cl := pdfVectorCluster{
			Left:   b.Left,
			Bottom: b.Bottom,
			Right:  b.Right,
			Top:    b.Top,
			Count:  1,
		}
		if b.HasCurve {
			cl.CurveCount = 1
		}
		if b.HasNonWhiteFill {
			cl.FilledShapeCount = 1
		}
		if b.IsSmallShape {
			cl.SmallShapeCount = 1
		}
		if b.IsThinAxisLine {
			cl.ThinAxisCount = 1
		}
		clusters = append(clusters, cl)
	}

	merged := true
	for merged {
		merged = false
		for i := 0; i < len(clusters); i++ {
			for j := i + 1; j < len(clusters); {
				if clustersNearOrOverlap(clusters[i], clusters[j], gapPt) {
					clusters[i] = mergeVectorClusters(clusters[i], clusters[j])
					clusters = append(clusters[:j], clusters[j+1:]...)
					merged = true
				} else {
					j++
				}
			}
		}
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		yi := (clusters[i].Bottom + clusters[i].Top) / 2.0
		yj := (clusters[j].Bottom + clusters[j].Top) / 2.0
		if math.Abs(yi-yj) > 4.0 {
			return yi > yj
		}
		return clusters[i].Left < clusters[j].Left
	})
	return clusters
}

func clustersNearOrOverlap(a, b pdfVectorCluster, gapPt float64) bool {
	return a.Left <= b.Right+gapPt &&
		b.Left <= a.Right+gapPt &&
		a.Bottom <= b.Top+gapPt &&
		b.Bottom <= a.Top+gapPt
}

func mergeVectorClusters(a, b pdfVectorCluster) pdfVectorCluster {
	return pdfVectorCluster{
		Left:             math.Min(a.Left, b.Left),
		Bottom:           math.Min(a.Bottom, b.Bottom),
		Right:            math.Max(a.Right, b.Right),
		Top:              math.Max(a.Top, b.Top),
		Count:            a.Count + b.Count,
		CurveCount:       a.CurveCount + b.CurveCount,
		FilledShapeCount: a.FilledShapeCount + b.FilledShapeCount,
		SmallShapeCount:  a.SmallShapeCount + b.SmallShapeCount,
		ThinAxisCount:    a.ThinAxisCount + b.ThinAxisCount,
	}
}

// filterVectorFigureClusters keeps genuine diagram/chart clusters while excluding
// page-wide borders, areas already covered by raster bitmaps, recognized GFM data tables,
// and plain wireframe grids lacking curves, colored blocks, or small arrows/nodes.
// Clusters with rich chart features (CurveCount >= 2 or FilledShapeCount >= 3, such as
// 3-5 sector pie/donut charts or compact bar charts) use relaxed count (>= 3) and size
// (>= 110x80pt) thresholds, while plain stroked clusters keep the strict >= 6 & 180x90pt gate.
func filterVectorFigureClusters(
	clusters []pdfVectorCluster,
	existingImages []pdfPageImage,
	tableRects []pdfRect,
	pageW, pageH float64,
) []pdfVectorCluster {
	pageArea := pageW * pageH
	var out []pdfVectorCluster
	for _, cl := range clusters {
		isRichChart := cl.CurveCount >= 2 || cl.FilledShapeCount >= 3
		minCount := vectorMinClusterCount
		minW, minH := vectorMinFigureW, vectorMinFigureH
		if isRichChart {
			minCount = vectorMinRichClusterCount
			minW, minH = vectorMinRichFigureW, vectorMinRichFigureH
		}
		if cl.Count < minCount {
			continue
		}
		w := cl.Right - cl.Left
		h := cl.Top - cl.Bottom
		if w < minW || h < minH {
			continue
		}
		if pageArea > 0 && w*h > pageArea*0.85 {
			continue
		}
		if isBoxCoveredByImages(cl.Left, cl.Bottom, cl.Right, cl.Top, existingImages, 0.65) {
			continue
		}
		// Reject plain wireframe grids (almost all thin axis lines with no curves, fills, or small arrows).
		hasDiagramRichness := cl.CurveCount > 0 || cl.FilledShapeCount > 0 || cl.SmallShapeCount > 0
		if !hasDiagramRichness {
			continue
		}
		if cl.ThinAxisCount*100 >= cl.Count*85 && cl.CurveCount == 0 && cl.SmallShapeCount == 0 {
			continue
		}
		// Exclude regions already recognized as structured GFM data tables.
		if isClusterMostlyTable(cl, tableRects) {
			continue
		}
		out = append(out, cl)
	}
	return out
}

// expandVectorClusterWithOuterLabels scans non-heading, non-table pageLines per pdfCell
// before cropping and absorbs short outer chart labels & axis ticks (<= 24 chars) sitting
// immediately around the original cluster bounds:
//   - Left/Right band: horizontal gap <= 40pt and Y within [orig.Bottom-24, orig.Top+24]
//     (e.g. left Y-axis ticks 0~5, left/right pie labels Docs / API / Collab)
//   - Top/Bottom band: vertical gap <= 30pt and X within [orig.Left-24, orig.Right+24]
//     (e.g. bottom multi-column X-axis ticks 100 300 500 800 1000 1200, top/bottom pie labels External / DB)
//
// Expanding cl before cropping ensures the cropped PNG includes all labels & ticks cleanly
// without clipping, and causes filterGlyphsOutsideVectorFigures to suppress them from body prose.
func expandVectorClusterWithOuterLabels(
	cl pdfVectorCluster,
	pageLines []pdfLine,
	tableRects []pdfRect,
	bodyFS float64,
	pageW, pageH float64,
) pdfVectorCluster {
	if len(pageLines) == 0 {
		return cl
	}
	effectiveBodyFS := math.Max(bodyFS, 10.0)
	maxLabelFS := effectiveBodyFS * 1.25
	orig := cl

	absorbCell := func(c pdfCell, cellBot, cellTop float64) {
		left := c.xStart - 2.0
		right := c.xEnd + 2.0
		if pageW > 0 {
			left = math.Max(0, left)
			right = math.Min(pageW, right)
		}
		bot := cellBot
		top := cellTop
		if pageH > 0 {
			bot = math.Max(0, bot)
			top = math.Min(pageH, top)
		}
		if left < cl.Left {
			cl.Left = left
		}
		if right > cl.Right {
			cl.Right = right
		}
		if bot < cl.Bottom {
			cl.Bottom = bot
		}
		if top > cl.Top {
			cl.Top = top
		}
	}

	for _, ln := range pageLines {
		if len(ln.cells) == 0 {
			continue
		}
		if isLargeFontPDFHeading(ln, effectiveBodyFS) {
			continue
		}
		fs := ln.fontSize
		if fs <= 0 {
			fs = effectiveBodyFS
		}
		if fs > maxLabelFS {
			continue
		}
		cellBot := ln.y - fs*0.32
		cellTop := ln.y + fs*0.92

		// Skip lines belonging to a recognized multi-column data table.
		// Single-cell lines (e.g. pie label "External" just below a table) are still eligible
		// so a table wrap heuristic cannot block chart label absorption.
		if len(ln.cells) >= 2 && isLineInsideTableRects(ln, cellBot, cellTop, tableRects) {
			continue
		}

		for _, c := range ln.cells {
			if !isShortChartOuterLabel(c.text) {
				continue
			}
			inLeftRightBand := c.xEnd >= orig.Left-vectorOuterLabelLRGapPt &&
				c.xStart <= orig.Right+vectorOuterLabelLRGapPt &&
				cellTop >= orig.Bottom-vectorOuterLabelLRYPadPt &&
				cellBot <= orig.Top+vectorOuterLabelLRYPadPt

			inTopBottomBand := cellTop >= orig.Bottom-vectorOuterLabelTBGapPt &&
				cellBot <= orig.Top+vectorOuterLabelTBGapPt &&
				c.xEnd >= orig.Left-vectorOuterLabelTBXPadPt &&
				c.xStart <= orig.Right+vectorOuterLabelTBXPadPt

			if inLeftRightBand || inTopBottomBand {
				absorbCell(c, cellBot, cellTop)
			}
		}
	}
	return cl
}

// clampVectorCropBox expands cl by pad on all four sides (clamped to page bounds) and then
// trims cropTop / cropBottom so crop padding never bleeds into adjacent tables, divider borders,
// or unabsorbed body text above/below the figure.
func clampVectorCropBox(
	cl, orig pdfVectorCluster,
	pageLines []pdfLine,
	tableRects []pdfRect,
	hLines []pdfRect,
	pad float64,
	pageW, pageH float64,
) (cropLeft, cropBottom, cropRight, cropTop float64) {
	cropLeft = cl.Left - pad
	cropBottom = cl.Bottom - pad
	cropRight = cl.Right + pad
	cropTop = cl.Top + pad
	if pageW > 0 {
		cropLeft = math.Max(0, cropLeft)
		cropRight = math.Min(pageW, cropRight)
	}
	if pageH > 0 {
		cropBottom = math.Max(0, cropBottom)
		cropTop = math.Min(pageH, cropTop)
	}

	var (
		hasAboveText    bool
		minAboveTextBot = math.MaxFloat64
		hasBelowText    bool
		maxBelowTextTop = -math.MaxFloat64
	)

	for _, ln := range pageLines {
		if len(ln.cells) == 0 {
			continue
		}
		lineLeft := ln.cells[0].xStart
		lineRight := ln.cells[len(ln.cells)-1].xEnd
		if lineRight < cl.Left || lineLeft > cl.Right {
			continue
		}
		fs := ln.fontSize
		if fs <= 0 {
			fs = 10.0
		}
		cy := ln.y + fs*0.30
		lineBot := ln.y - fs*0.30
		lineTop := ln.y + fs*0.95
		inTable := len(ln.cells) >= 2 && isLineInsideTableRects(ln, lineBot, lineTop, tableRects)

		if cy > cl.Top || (inTable && cy > orig.Top) {
			if !hasAboveText || lineBot < minAboveTextBot {
				minAboveTextBot = lineBot
				hasAboveText = true
			}
		}
		if cy < cl.Bottom || (inTable && cy < orig.Bottom) {
			if !hasBelowText || lineTop > maxBelowTextTop {
				maxBelowTextTop = lineTop
				hasBelowText = true
			}
		}
	}

	// Upward clamp: stop cleanly below any horizontal border between orig.Top and minAboveTextBot,
	// or otherwise below the nearest unabsorbed text baseline above.
	if hasAboveText {
		hasAboveBorder := false
		minBorderBottom := math.MaxFloat64
		for _, hl := range hLines {
			if hl.Right < cl.Left || hl.Left > cl.Right {
				continue
			}
			// Ignore strokes belonging to the chart's own top edge at orig.Top.
			if hl.Bottom > orig.Top+1.0 && hl.Bottom <= minAboveTextBot+1.0 {
				if !hasAboveBorder || hl.Bottom < minBorderBottom {
					minBorderBottom = hl.Bottom
					hasAboveBorder = true
				}
			}
		}
		if hasAboveBorder {
			if limit := minBorderBottom - 0.5; limit > orig.Top {
				cropTop = math.Min(cropTop, limit)
			}
		} else if limit := minAboveTextBot - 1.5; limit > orig.Top {
			cropTop = math.Min(cropTop, limit)
		}
	}

	// Downward clamp: symmetric guard against bleeding into below borders or text.
	if hasBelowText {
		hasBelowBorder := false
		maxBorderTop := -math.MaxFloat64
		for _, hl := range hLines {
			if hl.Right < cl.Left || hl.Left > cl.Right {
				continue
			}
			// Ignore strokes belonging to the chart's own bottom edge at orig.Bottom.
			if hl.Top < orig.Bottom-1.0 && hl.Top >= maxBelowTextTop-1.0 {
				if !hasBelowBorder || hl.Top > maxBorderTop {
					maxBorderTop = hl.Top
					hasBelowBorder = true
				}
			}
		}
		if hasBelowBorder {
			if limit := maxBorderTop + 0.5; limit < orig.Bottom {
				cropBottom = math.Max(cropBottom, limit)
			}
		} else if limit := maxBelowTextTop + 1.5; limit < orig.Bottom {
			cropBottom = math.Max(cropBottom, limit)
		}
	}

	return cropLeft, cropBottom, cropRight, cropTop
}

func isShortChartOuterLabel(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if utf8.RuneCountInString(s) > vectorOuterLabelMaxRunes {
		return false
	}
	if strings.HasPrefix(s, "#") {
		return false
	}
	if reChartPageNoOnly.MatchString(s) || reChartCaptionPrefix.MatchString(s) {
		return false
	}
	if reChartHeadingPrefix.MatchString(s) {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(s)
	if strings.ContainsRune("。！？；.!?:：", lastRune) {
		return false
	}
	return true
}

func isLineInsideTableRects(ln pdfLine, cellBot, cellTop float64, tableRects []pdfRect) bool {
	if len(tableRects) == 0 || len(ln.cells) == 0 {
		return false
	}
	left := ln.cells[0].xStart
	right := ln.cells[len(ln.cells)-1].xEnd
	for _, tr := range tableRects {
		if right >= tr.Left && left <= tr.Right && cellTop >= tr.Bottom && cellBot <= tr.Top {
			return true
		}
	}
	return false
}

// detectPDFTableRects runs tryConsumePDFTable over the page's lines to find bounding boxes
// of regular data tables so shaded/bordered tables are excluded from vector figure cropping.
func detectPDFTableRects(lines []pdfLine, bodyFS float64) []pdfRect {
	if len(lines) < 2 {
		return nil
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}
	var rects []pdfRect
	for i := 0; i < len(lines); {
		if _, consumed := tryConsumePDFTable(lines, i, bodyFS); consumed >= 2 {
			minX, maxX := math.MaxFloat64, -math.MaxFloat64
			minY, maxY := math.MaxFloat64, -math.MaxFloat64
			for k := i; k < i+consumed && k < len(lines); k++ {
				ln := lines[k]
				if ln.y < minY {
					minY = ln.y
				}
				if ln.y > maxY {
					maxY = ln.y
				}
				for _, c := range ln.cells {
					if c.xStart < minX {
						minX = c.xStart
					}
					if c.xEnd > maxX {
						maxX = c.xEnd
					}
				}
			}
			if minX < maxX && minY <= maxY {
				rects = append(rects, pdfRect{
					Left:   minX - bodyFS,
					Bottom: minY - bodyFS,
					Right:  maxX + bodyFS,
					Top:    maxY + bodyFS*1.5,
				})
			}
			i += consumed
			continue
		}
		i++
	}
	return rects
}

func isClusterMostlyTable(cl pdfVectorCluster, tableRects []pdfRect) bool {
	if len(tableRects) == 0 {
		return false
	}
	clArea := (cl.Right - cl.Left) * (cl.Top - cl.Bottom)
	if clArea <= 0 {
		return false
	}
	clH := cl.Top - cl.Bottom
	for _, tr := range tableRects {
		ovW := math.Min(cl.Right, tr.Right) - math.Max(cl.Left, tr.Left)
		ovH := math.Min(cl.Top, tr.Top) - math.Max(cl.Bottom, tr.Bottom)
		if ovW <= 0 || ovH <= 0 {
			continue
		}
		if (ovW*ovH)/clArea >= 0.55 || (clH > 0 && ovH/clH >= 0.65 && ovW/(cl.Right-cl.Left) >= 0.50) {
			return true
		}
	}
	return false
}

func isBoxCoveredByImages(left, bottom, right, top float64, images []pdfPageImage, minRatio float64) bool {
	area := (right - left) * (top - bottom)
	if area <= 0 || len(images) == 0 {
		return false
	}
	for _, img := range images {
		ovW := math.Min(right, img.Right) - math.Max(left, img.Left)
		ovH := math.Min(top, img.Top) - math.Max(bottom, img.Bottom)
		if ovW <= 0 || ovH <= 0 {
			continue
		}
		if (ovW*ovH)/area >= minRatio {
			return true
		}
	}
	return false
}

func ensureOpaqueWhiteImage(src image.Image, hasTransparency bool) image.Image {
	if src == nil {
		return nil
	}
	if !hasTransparency {
		return src
	}
	bounds := src.Bounds()
	canvas := image.NewRGBA(bounds)
	draw.Draw(canvas, bounds, image.White, image.Point{}, draw.Src)
	draw.Draw(canvas, bounds, src, bounds.Min, draw.Over)
	return canvas
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// filterGlyphsOutsideVectorFigures removes glyphs whose visual center point falls strictly
// inside any cropped vector figure bounding box [Left, Bottom, Right, Top] so diagram labels
// never leak as fragmented duplicate lines above/below the image, while preserving the captured
// labels in each image's FallbackText for FTS5 search when VLM captioning is unavailable.
func filterGlyphsOutsideVectorFigures(glyphs []pdfGlyph, images []pdfPageImage) []pdfGlyph {
	if len(glyphs) == 0 || len(images) == 0 {
		return glyphs
	}

	var figIndices []int
	for i := range images {
		if images[i].IsVectorFigure {
			figIndices = append(figIndices, i)
		}
	}
	if len(figIndices) == 0 {
		return glyphs
	}

	captured := make(map[int][]pdfGlyph, len(figIndices))
	kept := make([]pdfGlyph, 0, len(glyphs))
	for _, g := range glyphs {
		cx := (g.X + glyphXEnd(g)) / 2.0
		fs := g.FontSize
		if fs <= 0 {
			fs = 10.0
		}
		cy := g.Y + fs*0.30

		matchedFig := -1
		for _, idx := range figIndices {
			img := images[idx]
			if cx >= img.Left && cx <= img.Right && cy >= img.Bottom && cy <= img.Top {
				matchedFig = idx
				break
			}
		}
		if matchedFig >= 0 {
			captured[matchedFig] = append(captured[matchedFig], g)
		} else {
			kept = append(kept, g)
		}
	}

	for _, idx := range figIndices {
		if fg := captured[idx]; len(fg) > 0 {
			images[idx].FallbackText = extractVectorFigureFallbackText(fg)
		}
	}
	return kept
}

func extractVectorFigureFallbackText(glyphs []pdfGlyph) string {
	if len(glyphs) == 0 {
		return ""
	}
	lines := buildPDFLines(orderGlyphsReadingFlow(glyphs))
	if len(lines) == 0 {
		return ""
	}
	var parts []string
	seen := make(map[string]struct{})
	for _, ln := range lines {
		s := strings.Join(strings.Fields(strings.TrimSpace(ln.text)), " ")
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		parts = append(parts, s)
	}
	joined := strings.Join(parts, " / ")
	if utf8.RuneCountInString(joined) > 240 {
		runes := []rune(joined)
		joined = strings.TrimSpace(string(runes[:240])) + "…"
	}
	return joined
}
