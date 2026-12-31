package parser

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type pdfCell struct {
	text   string
	xStart float64
	xEnd   float64
}

type pdfLine struct {
	text      string
	cells     []pdfCell
	xStart    float64
	y         float64
	fontSize  float64
	paraBreak bool
	isMono    bool
}

type pdfBlock struct {
	md   string
	topY float64
	botY float64
}

type glyphRegion struct {
	glyphs    []pdfGlyph
	sortLines bool
	images    []pdfPageImage
}

type glyphVisualRow struct {
	y       float64
	ySum    float64
	yWeight float64
	fsSum   float64
	tol     float64
	glyphs  []pdfGlyph
}

// reconstructPDFPageText rebuilds readable lines, Markdown tables, code blocks, headings,
// and paragraphs from PDF glyphs using (X, Y, W, FontSize).
func reconstructPDFPageText(glyphs []pdfGlyph) string {
	return reconstructPDFPageTextWithImages(glyphs, nil, "")
}

// reconstructPDFPageTextWithImages rebuilds page text and interleaves extracted embedded
// raster images and cropped vector figures at their corresponding vertical (Y) positions.
// Glyphs falling strictly inside a cropped vector figure box are withheld from body prose
// (preventing fragmented duplicate text above/below the image) and saved into FallbackText.
func reconstructPDFPageTextWithImages(glyphs []pdfGlyph, images []pdfPageImage, assetURLPrefix string) string {
	filtered := make([]pdfGlyph, 0, len(glyphs))
	for _, g := range glyphs {
		raw := pdfLigatureReplacer.Replace(g.S)
		if raw == "" || raw == "\n" || raw == "\r" || raw == "\x00" {
			continue
		}
		g.S = raw
		filtered = append(filtered, g)
	}
	if len(filtered) > 0 && len(images) > 0 {
		filtered = filterGlyphsOutsideVectorFigures(filtered, images)
	}
	if len(filtered) == 0 {
		if len(images) == 0 {
			return ""
		}
		return interleavePDFPageImages(nil, images, assetURLPrefix)
	}

	pageBodyFS := computeBodyFontSize(filtered)

	if regions, ok := splitTwoColumnRegionsWithImages(filtered, images); ok {
		var parts []string
		for _, reg := range regions {
			if len(reg.glyphs) == 0 && len(reg.images) == 0 {
				continue
			}
			ordered := orderGlyphsReadingFlow(reg.glyphs)
			blocks := reconstructLinearBlocksWithBodyFS(ordered, pageBodyFS)
			if txt := interleavePDFPageImages(blocks, reg.images, assetURLPrefix); txt != "" {
				parts = append(parts, txt)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}

	ordered := orderGlyphsReadingFlow(filtered)
	blocks := reconstructLinearBlocksWithBodyFS(ordered, pageBodyFS)
	return interleavePDFPageImages(blocks, images, assetURLPrefix)
}

// clusterGlyphsIntoVisualRows groups glyphs into visual horizontal lines (Y descending, X ascending)
// using nearest-neighbor row matching against running weighted baseline means (with a refinement pass)
// so elevated punctuation or tight line spacing never misassigns glyphs to an adjacent line.
func clusterGlyphsIntoVisualRows(glyphs []pdfGlyph) []glyphVisualRow {
	if len(glyphs) == 0 {
		return nil
	}

	glyphFS := func(g pdfGlyph) float64 {
		if g.FontSize > 0 {
			return g.FontSize
		}
		return 10.0
	}
	glyphTol := func(fs float64) float64 {
		return math.Max(2.5, fs*0.42)
	}
	glyphWeight := func(g pdfGlyph) float64 {
		w := countNonSpaceRunes(g.S)
		if w <= 0 {
			return 1.0
		}
		return float64(w)
	}

	appendToRow := func(row *glyphVisualRow, g pdfGlyph, fs, w float64) {
		row.glyphs = append(row.glyphs, g)
		row.ySum += g.Y * w
		row.fsSum += fs * w
		row.yWeight += w
		row.y = row.ySum / row.yWeight
		row.tol = glyphTol(row.fsSum / row.yWeight)
	}

	// Pass 1: assign each glyph to the nearest matching visual row (not first-match)
	// and keep each row's baseline Y updated via running weighted mean.
	var rows []glyphVisualRow
	for _, g := range glyphs {
		fs := glyphFS(g)
		tol := glyphTol(fs)
		w := glyphWeight(g)

		bestIdx := -1
		bestDist := math.MaxFloat64
		for i := range rows {
			dist := math.Abs(rows[i].y - g.Y)
			if dist <= math.Max(rows[i].tol, tol) && dist < bestDist {
				bestDist = dist
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			appendToRow(&rows[bestIdx], g, fs, w)
		} else {
			rows = append(rows, glyphVisualRow{
				y:       g.Y,
				ySum:    g.Y * w,
				yWeight: w,
				fsSum:   fs * w,
				tol:     tol,
				glyphs:  []pdfGlyph{g},
			})
		}
	}

	// Pass 2: re-assign against stabilized row baselines so a slightly elevated glyph appearing
	// before the rest of its own line in stream order still snaps to its true nearest row.
	if len(rows) > 1 {
		centers := make([]float64, len(rows))
		tols := make([]float64, len(rows))
		for i, r := range rows {
			centers[i] = r.y
			tols[i] = r.tol
		}

		reassigned := make([]glyphVisualRow, len(rows))
		for _, g := range glyphs {
			fs := glyphFS(g)
			tol := glyphTol(fs)
			w := glyphWeight(g)

			bestIdx := -1
			bestDist := math.MaxFloat64
			for i := range centers {
				dist := math.Abs(centers[i] - g.Y)
				if dist <= math.Max(tols[i], tol) && dist < bestDist {
					bestDist = dist
					bestIdx = i
				}
			}
			if bestIdx < 0 {
				bestIdx = 0
				bestDist = math.Abs(centers[0] - g.Y)
				for i := 1; i < len(centers); i++ {
					if d := math.Abs(centers[i] - g.Y); d < bestDist {
						bestDist = d
						bestIdx = i
					}
				}
			}
			appendToRow(&reassigned[bestIdx], g, fs, w)
		}

		kept := reassigned[:0]
		for _, r := range reassigned {
			if len(r.glyphs) > 0 {
				kept = append(kept, r)
			}
		}
		rows = kept
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].y > rows[j].y
	})
	for i := range rows {
		sort.SliceStable(rows[i].glyphs, func(a, b int) bool {
			return rows[i].glyphs[a].X < rows[i].glyphs[b].X
		})
	}
	return rows
}

// splitTwoColumnRegions detects a true multi-paragraph 2-column page layout using line-level
// gutter crossing checks (never character-ratio checks) and column density thresholds so
// per-character single-column pages and compact/wide multi-column tables are never falsely split.
func splitTwoColumnRegions(glyphs []pdfGlyph) ([]glyphRegion, bool) {
	return splitTwoColumnRegionsWithImages(glyphs, nil)
}

func splitTwoColumnRegionsWithImages(glyphs []pdfGlyph, images []pdfPageImage) ([]glyphRegion, bool) {
	if len(glyphs) < 40 {
		return nil, false
	}

	minX, maxX := math.MaxFloat64, -math.MaxFloat64
	for _, g := range glyphs {
		if strings.TrimSpace(g.S) == "" {
			continue
		}
		xEnd := glyphXEnd(g)
		if g.X < minX {
			minX = g.X
		}
		if xEnd > maxX {
			maxX = xEnd
		}
	}
	span := maxX - minX
	if span < 280 {
		return nil, false
	}

	rows := clusterGlyphsIntoVisualRows(glyphs)
	if len(rows) < 8 {
		return nil, false
	}

	bodyFS := computeBodyFontSize(glyphs)
	const gutterHalf = 6.0 // Require at least a 12pt clean blank vertical gutter.
	minColGap := math.Max(14.0, bodyFS*1.4)
	colGapThresh := math.Max(14.0, bodyFS*1.6)

	// Precompute horizontal cell count per visual row to distinguish true 2-column prose
	// (<= 2 regions per line) from wide multi-column tables (>= 3 cells per line).
	rowCellCounts := make([]int, len(rows))
	for i, row := range rows {
		rowCellCounts[i] = countRowHorizontalCells(row.glyphs, colGapThresh)
	}

	bestGX := 0.0
	bestCrossRows := math.MaxInt
	bestBodyTop := 0.0
	bestBodyBot := 0.0
	found := false

	startGX := minX + span*0.42
	endGX := minX + span*0.58

	for gx := startGX; gx <= endGX; gx += 4.0 {
		type rowEval struct {
			y          float64
			crosses    bool
			leftChars  int
			rightChars int
			cells      int
		}

		evals := make([]rowEval, 0, len(rows))
		maxLeftY, minLeftY := -math.MaxFloat64, math.MaxFloat64
		maxRightY, minRightY := -math.MaxFloat64, math.MaxFloat64
		cleanLeftRows, cleanRightRows := 0, 0

		for rowIdx, row := range rows {
			ev := rowEval{y: row.y, cells: rowCellCounts[rowIdx]}
			hasLeft, hasRight := false, false
			leftMaxXEnd := -math.MaxFloat64
			rightMinX := math.MaxFloat64

			for _, g := range row.glyphs {
				w := countNonSpaceRunes(g.S)
				if w == 0 {
					continue
				}
				xEnd := glyphXEnd(g)
				if xEnd <= gx-gutterHalf {
					hasLeft = true
					ev.leftChars += w
					if xEnd > leftMaxXEnd {
						leftMaxXEnd = xEnd
					}
				} else if g.X >= gx+gutterHalf {
					hasRight = true
					ev.rightChars += w
					if g.X < rightMinX {
						rightMinX = g.X
					}
				} else {
					ev.crosses = true
				}
			}

			if !hasLeft && !hasRight && !ev.crosses {
				continue
			}

			// Continuous single-column text bridging across the center line.
			if !ev.crosses && hasLeft && hasRight && (rightMinX-leftMaxXEnd) < minColGap {
				ev.crosses = true
			}

			if !ev.crosses {
				if hasLeft {
					cleanLeftRows++
					if row.y > maxLeftY {
						maxLeftY = row.y
					}
					if row.y < minLeftY {
						minLeftY = row.y
					}
				}
				if hasRight {
					cleanRightRows++
					if row.y > maxRightY {
						maxRightY = row.y
					}
					if row.y < minRightY {
						minRightY = row.y
					}
				}
			}

			evals = append(evals, ev)
		}

		if cleanLeftRows < 8 || cleanRightRows < 8 {
			continue
		}

		bodyTop := math.Min(maxLeftY, maxRightY)
		bodyBot := math.Max(minLeftY, minRightY)
		if bodyTop <= bodyBot+30 {
			continue
		}

		bandRows := 0
		crossRows := 0
		multiCellRows := 0
		bandLeftRows, bandLeftChars := 0, 0
		bandRightRows, bandRightChars := 0, 0

		for _, ev := range evals {
			if ev.y > bodyTop+4 || ev.y < bodyBot-4 {
				continue
			}
			bandRows++
			if ev.cells >= 3 {
				multiCellRows++
			}
			if ev.crosses {
				crossRows++
				continue
			}
			if ev.leftChars > 0 {
				bandLeftRows++
				bandLeftChars += ev.leftChars
			}
			if ev.rightChars > 0 {
				bandRightRows++
				bandRightChars += ev.rightChars
			}
		}

		if bandRows == 0 || crossRows > 1 || crossRows*100 > bandRows*5 {
			continue
		}
		// Multi-column wide tables (e.g. 3~5+ columns) subdivide internally on left/right sides;
		// reject the 2-column split candidate when >=35% of band rows (and >=4 rows) have >=3 cells.
		if multiCellRows >= 4 && multiCellRows*100 >= bandRows*35 {
			continue
		}
		if bandLeftRows < 8 || bandRightRows < 8 {
			continue
		}
		if float64(bandLeftChars)/float64(bandLeftRows) < 10.0 ||
			float64(bandRightChars)/float64(bandRightRows) < 10.0 {
			continue
		}

		if !found || crossRows < bestCrossRows {
			found = true
			bestCrossRows = crossRows
			bestGX = gx
			bestBodyTop = bodyTop
			bestBodyBot = bodyBot
		}
	}

	if !found {
		return nil, false
	}

	var header, leftCol, rightCol, footer []pdfGlyph
	for _, g := range glyphs {
		switch {
		case g.Y > bestBodyTop+4:
			header = append(header, g)
		case g.Y < bestBodyBot-4:
			footer = append(footer, g)
		case g.X < bestGX:
			leftCol = append(leftCol, g)
		default:
			rightCol = append(rightCol, g)
		}
	}

	var headerImgs, leftImgs, rightImgs, footerImgs []pdfPageImage
	for _, img := range images {
		centerX := (img.Left + img.Right) / 2.0
		switch {
		case img.Y > bestBodyTop+4:
			headerImgs = append(headerImgs, img)
		case img.Y < bestBodyBot-4:
			footerImgs = append(footerImgs, img)
		case centerX < bestGX:
			leftImgs = append(leftImgs, img)
		default:
			rightImgs = append(rightImgs, img)
		}
	}

	return []glyphRegion{
		{glyphs: header, sortLines: true, images: headerImgs},
		{glyphs: leftCol, sortLines: true, images: leftImgs},
		{glyphs: rightCol, sortLines: true, images: rightImgs},
		{glyphs: footer, sortLines: true, images: footerImgs},
	}, true
}

// countRowHorizontalCells counts how many horizontally separated cell clusters exist in a
// visual row using colGapThresh (same threshold used by buildPDFLines).
func countRowHorizontalCells(glyphs []pdfGlyph, colGapThresh float64) int {
	cells := 0
	hasPrev := false
	prevXEnd := 0.0
	for _, g := range glyphs {
		if countNonSpaceRunes(g.S) == 0 {
			continue
		}
		xEnd := glyphXEnd(g)
		if !hasPrev {
			cells = 1
			prevXEnd = xEnd
			hasPrev = true
			continue
		}
		if g.X-prevXEnd >= colGapThresh {
			cells++
		}
		if xEnd > prevXEnd {
			prevXEnd = xEnd
		}
	}
	return cells
}

// orderGlyphsReadingFlow clusters glyphs into visual horizontal rows, sorts rows
// top-to-bottom (Y descending), and sorts glyphs left-to-right (X ascending) within each row.
func orderGlyphsReadingFlow(glyphs []pdfGlyph) []pdfGlyph {
	if len(glyphs) <= 1 {
		return glyphs
	}
	rows := clusterGlyphsIntoVisualRows(glyphs)
	out := make([]pdfGlyph, 0, len(glyphs))
	for _, cl := range rows {
		out = append(out, cl.glyphs...)
	}
	return out
}

func glyphXEnd(g pdfGlyph) float64 {
	if g.W > 0 {
		return g.X + g.W
	}
	fs := g.FontSize
	if fs <= 0 {
		fs = 10.0
	}
	return g.X + fs*0.45*float64(utf8.RuneCountInString(g.S))
}

func reconstructLinearGlyphs(glyphs []pdfGlyph) string {
	ordered := orderGlyphsReadingFlow(glyphs)
	return reconstructLinearGlyphsWithBodyFS(ordered, computeBodyFontSize(ordered))
}

func reconstructLinearGlyphsWithBodyFS(glyphs []pdfGlyph, bodyFS float64) string {
	blocks := reconstructLinearBlocksWithBodyFS(glyphs, bodyFS)
	return joinPDFBlocks(blocks)
}

func reconstructLinearBlocksWithBodyFS(glyphs []pdfGlyph, bodyFS float64) []pdfBlock {
	lines := buildPDFLines(glyphs)
	if len(lines) == 0 {
		return nil
	}
	if bodyFS <= 0 {
		bodyFS = computeBodyFontSizeFromLines(lines)
	}
	annotateParagraphBreaks(lines, bodyFS)
	return assemblePDFBlockItems(lines, bodyFS)
}

// buildPDFLines aggregates reading-order glyphs into visual lines and horizontally separated
// cells (for table detection), tracking line-start X and monospace ratio for code blocks.
func buildPDFLines(glyphs []pdfGlyph) []pdfLine {
	var lines []pdfLine
	var curCell strings.Builder
	var curCells []pdfCell

	hasLast := false
	lastXEnd := 0.0
	lastFS := 10.0
	lastRune := rune(0)
	curY := 0.0
	curYSum := 0.0
	curYWeight := 0.0
	curFS := 10.0
	curCellXStart := 0.0
	curCellXEnd := 0.0
	fsSum := 0.0
	fsWeight := 0
	monoRunes := 0
	totalRunes := 0

	flushCell := func() {
		s := strings.TrimSpace(curCell.String())
		curCell.Reset()
		if s != "" {
			curCells = append(curCells, pdfCell{
				text:   s,
				xStart: curCellXStart,
				xEnd:   curCellXEnd,
			})
		}
	}

	flushLine := func() {
		flushCell()
		lineFS := curFS
		if fsWeight > 0 {
			lineFS = fsSum / float64(fsWeight)
		}
		isMono := monoRunes > 0 && totalRunes > 0 && monoRunes*100 >= totalRunes*60
		fsSum = 0
		fsWeight = 0
		monoRunes = 0
		totalRunes = 0
		if len(curCells) > 0 {
			parts := make([]string, len(curCells))
			for i, c := range curCells {
				parts[i] = c.text
			}
			lines = append(lines, pdfLine{
				text:     strings.Join(parts, " "),
				cells:    curCells,
				xStart:   curCells[0].xStart,
				y:        curY,
				fontSize: lineFS,
				isMono:   isMono,
			})
			curCells = nil
		}
	}

	for _, g := range glyphs {
		raw := g.S
		fs := g.FontSize
		if fs <= 0 {
			fs = lastFS
			if fs <= 0 {
				fs = 10.0
			}
		}
		xEnd := glyphXEnd(g)
		firstRune, _ := utf8.DecodeRuneInString(raw)
		wRunes := countNonSpaceRunes(raw)
		yWeight := float64(wRunes)
		if yWeight <= 0 {
			yWeight = 1.0
		}

		if hasLast {
			refFS := math.Max(fs, lastFS)
			absDY := math.Abs(curY - g.Y)
			gap := g.X - lastXEnd

			newLine := absDY > math.Max(2.0, refFS*0.48) || gap < -math.Max(12.0, refFS*1.6)
			if newLine {
				flushLine()
				curY = g.Y
				curYSum = g.Y * yWeight
				curYWeight = yWeight
				curFS = fs
				curCellXStart = g.X
				curCellXEnd = xEnd
			} else {
				curYSum += g.Y * yWeight
				curYWeight += yWeight
				curY = curYSum / curYWeight

				// Large horizontal separation splits the visual line into table column cells.
				colGapThresh := math.Max(14.0, refFS*1.6)
				if gap >= colGapThresh && curCell.Len() > 0 {
					flushCell()
					curCellXStart = g.X
					curCellXEnd = xEnd
				} else {
					if shouldInsertIntraCellSpace(g, lastRune, firstRune, gap, refFS) {
						curCell.WriteByte(' ')
					}
					if xEnd > curCellXEnd {
						curCellXEnd = xEnd
					}
				}
			}
		} else {
			curY = g.Y
			curYSum = g.Y * yWeight
			curYWeight = yWeight
			curFS = fs
			curCellXStart = g.X
			curCellXEnd = xEnd
		}

		curCell.WriteString(raw)
		if wRunes > 0 {
			fsSum += fs * float64(wRunes)
			fsWeight += wRunes
			totalRunes += wRunes
			if g.IsMono {
				monoRunes += wRunes
			}
		}
		hasLast = true
		lastFS = fs
		lastXEnd = xEnd
		lastRune, _ = utf8.DecodeLastRuneInString(raw)
	}
	flushLine()
	return lines
}

func shouldInsertIntraCellSpace(g pdfGlyph, lastRune, firstRune rune, gap, refFS float64) bool {
	if unicode.IsSpace(lastRune) || unicode.IsSpace(firstRune) {
		return false
	}
	if g.TightBox {
		// PDFium GetCharBox returns tight ink bounds (narrow digits / full-width CJK punctuation
		// have wide internal sidebearings), while SpaceBefore reflects font-metric word spacing.
		if g.SpaceBefore {
			return !(isCJKOrPunct(lastRune) && isCJKNoLeadSpacePunct(firstRune))
		}
		spaceThresh := math.Max(2.2, refFS*0.36)
		if g.IsMono {
			// Monospace narrow glyphs (':', ',', '.', '"', ';') sit centered in a 0.6*fs cell,
			// creating large ink-box sidebearings; rely on SpaceBefore or a near-full cell gap.
			spaceThresh = math.Max(4.8, refFS*0.58)
		} else if isCJKPunct(lastRune) || isCJKPunct(firstRune) {
			spaceThresh = math.Max(4.5, refFS*1.02)
		} else if isCJKOrPunct(lastRune) && isCJKOrPunct(firstRune) {
			spaceThresh = math.Max(4.0, refFS*0.65)
		} else if unicode.IsDigit(lastRune) || unicode.IsDigit(firstRune) || strings.ContainsRune("1ilI.,-()[]/", lastRune) {
			spaceThresh = math.Max(2.8, refFS*0.46)
		}
		return gap > spaceThresh
	}
	spaceThresh := math.Max(1.1, refFS*0.16)
	if isCJKOrPunct(lastRune) && isCJKOrPunct(firstRune) {
		spaceThresh = math.Max(3.5, refFS*0.55)
	}
	return gap > spaceThresh
}

// annotateParagraphBreaks estimates the page's typical body line spacing from the median
// vertical gap between adjacent non-heading lines, then marks paraBreak adaptively so
// 1.6x~1.8x loose-leading Chinese prose is never shattered into single-line fragments.
func annotateParagraphBreaks(lines []pdfLine, bodyFS float64) {
	if len(lines) < 2 {
		return
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	var gaps []float64
	maxSampleGap := bodyFS * 3.2
	for i := 1; i < len(lines); i++ {
		if isLargeFontPDFHeading(lines[i-1], bodyFS) || isLargeFontPDFHeading(lines[i], bodyFS) {
			continue
		}
		dy := lines[i-1].y - lines[i].y
		if dy > 0 && dy < maxSampleGap {
			gaps = append(gaps, dy)
		}
	}

	typicalLineGap := bodyFS * 1.5
	if len(gaps) >= 2 {
		sort.Float64s(gaps)
		mid := len(gaps) / 2
		if len(gaps)%2 == 1 {
			typicalLineGap = gaps[mid]
		} else {
			typicalLineGap = (gaps[mid-1] + gaps[mid]) / 2.0
		}
	}

	for i := 1; i < len(lines); i++ {
		prev := lines[i-1]
		cur := lines[i]
		dy := prev.y - cur.y
		refFS := math.Max(prev.fontSize, cur.fontSize)
		if refFS <= 0 {
			refFS = bodyFS
		}

		// Jumping back up to the top of another column always starts a new paragraph.
		if dy < -math.Max(24.0, refFS*3.0) {
			lines[i].paraBreak = true
			continue
		}

		thresh := math.Max(typicalLineGap*1.28, refFS*1.85)
		sameFontSize := prev.fontSize > 0 && cur.fontSize > 0 &&
			cur.fontSize < prev.fontSize*1.16 && prev.fontSize < cur.fontSize*1.16
		if !endsWithSentencePunct(prev.text) && sameFontSize &&
			!startsLikePDFBlock(cur.text) && !isLargeFontPDFHeading(cur, bodyFS) && !isShortPDFHeadingLine(cur.text) {
			if midSentenceThresh := typicalLineGap * 1.45; midSentenceThresh > thresh {
				thresh = midSentenceThresh
			}
		}

		if dy > thresh {
			lines[i].paraBreak = true
		}
	}
}

// assemblePDFBlocks walks lines sequentially and formats all blocks into Markdown.
func assemblePDFBlocks(lines []pdfLine, bodyFS float64) string {
	return joinPDFBlocks(assemblePDFBlockItems(lines, bodyFS))
}

// assemblePDFBlockItems walks lines sequentially and dispatches each block to flat peer
// consumers (table -> code block -> heading -> paragraph), recording each block's [botY, topY]
// vertical span so embedded page images can be interleaved cleanly by Y coordinate.
func assemblePDFBlockItems(lines []pdfLine, bodyFS float64) []pdfBlock {
	spanY := func(start, count int) (topY, botY float64) {
		topY = lines[start].y
		botY = lines[start].y
		for k := start + 1; k < start+count && k < len(lines); k++ {
			if lines[k].y > topY {
				topY = lines[k].y
			}
			if lines[k].y < botY {
				botY = lines[k].y
			}
		}
		return topY, botY
	}

	var blocks []pdfBlock
	for i := 0; i < len(lines); {
		if tblMD, consumed := tryConsumePDFTable(lines, i, bodyFS); consumed >= 2 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: tblMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if codeMD, consumed := tryConsumePDFCodeBlock(lines, i, bodyFS); consumed >= 2 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: codeMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if cardMD, consumed := tryConsumePDFLeftLabelBlock(lines, i, bodyFS); consumed >= 3 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: cardMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		if headingMD, consumed := tryConsumePDFHeading(lines, i, bodyFS); consumed > 0 {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: headingMD, topY: topY, botY: botY})
			i += consumed
			continue
		}
		paraMD, consumed := consumePDFParagraph(lines, i, bodyFS)
		if consumed <= 0 {
			consumed = 1
		}
		if paraMD != "" {
			topY, botY := spanY(i, consumed)
			blocks = append(blocks, pdfBlock{md: paraMD, topY: topY, botY: botY})
		}
		i += consumed
	}
	return blocks
}

func joinPDFBlocks(blocks []pdfBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if s := strings.TrimSpace(b.md); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// interleavePDFPageImages merges extracted PDF images into assembled text blocks in
// top-to-bottom PDF Y order (Y descending) and renders each image as standard Markdown.
func interleavePDFPageImages(blocks []pdfBlock, images []pdfPageImage, assetURLPrefix string) string {
	if len(images) == 0 {
		return joinPDFBlocks(blocks)
	}

	sortedImgs := append([]pdfPageImage(nil), images...)
	sort.SliceStable(sortedImgs, func(i, j int) bool {
		if math.Abs(sortedImgs[i].Y-sortedImgs[j].Y) > 4.0 {
			return sortedImgs[i].Y > sortedImgs[j].Y
		}
		return sortedImgs[i].Left < sortedImgs[j].Left
	})

	var merged []pdfBlock
	imgIdx := 0
	for _, blk := range blocks {
		blkMidY := (blk.topY + blk.botY) / 2.0
		for imgIdx < len(sortedImgs) {
			img := sortedImgs[imgIdx]
			// Place image before this text block if the image sits clearly above the block's
			// top or its vertical center is higher than the block's vertical center.
			if img.Bottom > blk.topY || img.Y > blkMidY {
				merged = append(merged, pdfBlock{
					md:   formatPDFImageMarkdown(img, assetURLPrefix),
					topY: img.Top,
					botY: img.Bottom,
				})
				imgIdx++
			} else {
				break
			}
		}
		merged = append(merged, blk)
	}
	for ; imgIdx < len(sortedImgs); imgIdx++ {
		img := sortedImgs[imgIdx]
		merged = append(merged, pdfBlock{
			md:   formatPDFImageMarkdown(img, assetURLPrefix),
			topY: img.Top,
			botY: img.Bottom,
		})
	}
	return joinPDFBlocks(merged)
}

func formatPDFImageMarkdown(img pdfPageImage, assetURLPrefix string) string {
	url := img.Filename
	if prefix := strings.TrimRight(strings.TrimSpace(assetURLPrefix), "/"); prefix != "" {
		url = prefix + "/" + img.Filename
	} else {
		url = "assets/" + img.Filename
	}
	alt := "PDF 插图"
	if img.PageNo > 0 {
		alt = fmt.Sprintf("第 %d 页插图", img.PageNo)
	}
	return fmt.Sprintf("![%s](%s)", alt, url)
}

// tryConsumePDFCodeBlock recognizes multi-line monospace code blocks (>= 2 isMono lines,
// excluding obvious multi-column tables) or bracket-delimited JSON/config blocks ("{".."}" /
// "[".."]"), preserving original line breaks and recovering indentation from xStart offsets.
func tryConsumePDFCodeBlock(lines []pdfLine, start int, bodyFS float64) (string, int) {
	if start+1 >= len(lines) {
		return "", 0
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	first := lines[start]
	if isLargeFontPDFHeading(first, bodyFS) || isObviousPDFTableRow(first) {
		return "", 0
	}

	maxCodeGap := math.Max(32.0, bodyFS*3.4)
	firstTrim := strings.TrimSpace(first.text)

	// Path 1: Bracket-delimited JSON / config block starting with standalone "{" or "[".
	if (firstTrim == "{" || firstTrim == "[") && len(first.cells) <= 1 {
		if consumed := matchBracketCodeBlock(lines, start, bodyFS, maxCodeGap); consumed >= 2 {
			return formatPDFCodeFence(lines[start:start+consumed], bodyFS), consumed
		}
	}

	// Path 2: Contiguous monospace code block (>= 2 isMono lines).
	if !first.isMono {
		return "", 0
	}

	end := start + 1
	monoCount := 1
	lastMonoIdx := start
	for end < len(lines) {
		next := lines[end]
		dy := lines[end-1].y - next.y
		if dy < -4 || dy > maxCodeGap {
			break
		}
		if isLargeFontPDFHeading(next, bodyFS) || isObviousPDFTableRow(next) {
			break
		}
		if next.isMono {
			monoCount++
			lastMonoIdx = end
			end++
			continue
		}
		// Allow a non-mono inline comment (e.g. CJK "// 注释") or closing brace inside an
		// active monospace block without fragmenting the fence.
		if isMonoCodeBridgeLine(next.text) {
			end++
			continue
		}
		break
	}

	// Trim any trailing non-mono bridge lines unless they close a brace/bracket.
	for end-1 > lastMonoIdx {
		t := strings.TrimSpace(lines[end-1].text)
		if t == "}" || t == "]" || t == "}," || t == "]," || t == "};" {
			break
		}
		end--
	}

	consumed := end - start
	if consumed < 2 || monoCount < 2 {
		return "", 0
	}
	return formatPDFCodeFence(lines[start:start+consumed], bodyFS), consumed
}

func isObviousPDFTableRow(ln pdfLine) bool {
	return len(ln.cells) >= 3
}

func isMonoCodeBridgeLine(raw string) bool {
	t := strings.TrimSpace(raw)
	if t == "" {
		return false
	}
	for _, p := range []string{"//", "/*", "* ", "# ", "-- "} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return t == "}" || t == "]" || t == "}," || t == "]," || t == "};"
}

func matchBracketCodeBlock(lines []pdfLine, start int, bodyFS, maxCodeGap float64) int {
	depth := bracketDeltaOutsideStrings(lines[start].text)
	if depth <= 0 {
		return 0
	}
	hasStructureHint := lines[start].isMono
	maxEnd := start + 120
	if maxEnd > len(lines) {
		maxEnd = len(lines)
	}

	for idx := start + 1; idx < maxEnd; idx++ {
		ln := lines[idx]
		dy := lines[idx-1].y - ln.y
		if dy < -4 || dy > maxCodeGap {
			return 0
		}
		if isLargeFontPDFHeading(ln, bodyFS) {
			return 0
		}
		if ln.isMono || strings.Contains(ln.text, ":") || strings.Contains(ln.text, `"`) {
			hasStructureHint = true
		}
		depth += bracketDeltaOutsideStrings(ln.text)
		if depth <= 0 {
			trimmed := strings.TrimSpace(ln.text)
			if strings.HasSuffix(trimmed, "}") || strings.HasSuffix(trimmed, "]") ||
				strings.HasSuffix(trimmed, "},") || strings.HasSuffix(trimmed, "],") ||
				strings.HasSuffix(trimmed, "};") {
				if hasStructureHint {
					return idx - start + 1
				}
			}
			return 0
		}
	}
	return 0
}

func bracketDeltaOutsideStrings(s string) int {
	delta := 0
	inStr := false
	escaped := false
	for _, r := range s {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && inStr {
			escaped = true
			continue
		}
		if r == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch r {
		case '{', '[':
			delta++
		case '}', ']':
			delta--
		}
	}
	return delta
}

func formatPDFCodeFence(blockLines []pdfLine, bodyFS float64) string {
	minX := math.MaxFloat64
	fsSum := 0.0
	fsCount := 0
	for _, ln := range blockLines {
		if ln.xStart < minX {
			minX = ln.xStart
		}
		if ln.fontSize > 0 {
			fsSum += ln.fontSize
			fsCount++
		}
	}
	if minX == math.MaxFloat64 {
		minX = 0
	}
	monoFS := bodyFS
	if fsCount > 0 {
		monoFS = fsSum / float64(fsCount)
	}
	if monoFS <= 0 {
		monoFS = 9.5
	}
	monoCharW := math.Max(4.2, monoFS*0.60)

	rendered := make([]string, 0, len(blockLines))
	for i, ln := range blockLines {
		if i > 0 {
			if dy := blockLines[i-1].y - ln.y; dy > monoFS*2.15 {
				rendered = append(rendered, "")
			}
		}
		indent := int(math.Round((ln.xStart - minX) / monoCharW))
		if indent < 0 {
			indent = 0
		}
		if indent > 32 {
			indent = 32
		}
		text := reconstructPDFCodeLineText(ln, monoCharW)
		rendered = append(rendered, strings.Repeat(" ", indent)+text)
	}

	body := strings.Join(rendered, "\n")
	lang := ""
	trimmed := strings.TrimSpace(body)
	if json.Valid([]byte(trimmed)) || looksLikePDFJSONBlock(trimmed) {
		lang = "json"
	}
	return "```" + lang + "\n" + body + "\n```"
}

func reconstructPDFCodeLineText(ln pdfLine, monoCharW float64) string {
	if len(ln.cells) <= 1 {
		return strings.TrimSpace(ln.text)
	}
	var b strings.Builder
	for i, c := range ln.cells {
		if i > 0 {
			gap := c.xStart - ln.cells[i-1].xEnd
			spaces := int(math.Round(gap / monoCharW))
			if spaces < 1 {
				spaces = 1
			}
			if spaces > 8 {
				spaces = 8
			}
			b.WriteString(strings.Repeat(" ", spaces))
		}
		b.WriteString(strings.TrimSpace(c.text))
	}
	return b.String()
}

func looksLikePDFJSONBlock(trimmed string) bool {
	if len(trimmed) < 4 {
		return false
	}
	startsBracket := strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
	endsBracket := strings.HasSuffix(trimmed, "}") || strings.HasSuffix(trimmed, "]") ||
		strings.HasSuffix(trimmed, "},") || strings.HasSuffix(trimmed, "],")
	return startsBracket && endsBracket && strings.Contains(trimmed, `":`)
}

// tryConsumePDFLeftLabelBlock detects "vertically centered narrow left label/index + multi-line
// right description" cards (3~4 tightly spaced single-cell lines where 1 short line sits in a
// left narrow column vertically bracketed by >= 2 right-aligned lines) and formats them cleanly
// as `- **<label> · <title>**：<desc>` (or `- **<label>**：<desc>` when the right first line
// already ends with sentence punctuation). Works identically for consecutive cards and lonely
// cross-page cards.
func tryConsumePDFLeftLabelBlock(lines []pdfLine, start int, bodyFS float64) (string, int) {
	if start+2 >= len(lines) {
		return "", 0
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	maxAdjGap := math.Max(18.0, bodyFS*2.2)
	rightAlignTol := math.Max(12.0, bodyFS*1.2)
	colSepMin := math.Max(14.0, bodyFS*1.5)

	type parsedCard struct {
		leftIdx    int
		leftCell   pdfCell
		rightLines []pdfLine
		rightMinX  float64
	}

	evalWindow := func(winLen int) (parsedCard, bool) {
		if start+winLen > len(lines) {
			return parsedCard{}, false
		}
		win := lines[start : start+winLen]
		for k, ln := range win {
			if len(ln.cells) != 1 || isLargeFontPDFHeading(ln, bodyFS) {
				return parsedCard{}, false
			}
			if k > 0 {
				dy := win[k-1].y - ln.y
				if dy < -2 || dy > maxAdjGap {
					return parsedCard{}, false
				}
			}
		}

		// Identify the single leftmost narrow label cell; every other line must align in the right column.
		leftIdx := 0
		for k := 1; k < len(win); k++ {
			if win[k].cells[0].xStart < win[leftIdx].cells[0].xStart {
				leftIdx = k
			}
		}
		// Left label must be vertically bracketed between right's first and last lines.
		if leftIdx == 0 || leftIdx == len(win)-1 {
			return parsedCard{}, false
		}

		leftLine := win[leftIdx]
		leftCell := leftLine.cells[0]
		leftText := strings.TrimSpace(leftCell.text)
		if leftText == "" || utf8.RuneCountInString(leftText) > 16 {
			return parsedCard{}, false
		}

		rightMinX := math.MaxFloat64
		rightMaxX := -math.MaxFloat64
		rightMaxY := -math.MaxFloat64
		rightMinY := math.MaxFloat64
		rightLines := make([]pdfLine, 0, len(win)-1)
		for k, ln := range win {
			if k == leftIdx {
				continue
			}
			c := ln.cells[0]
			if c.xStart < rightMinX {
				rightMinX = c.xStart
			}
			if c.xStart > rightMaxX {
				rightMaxX = c.xStart
			}
			if ln.y > rightMaxY {
				rightMaxY = ln.y
			}
			if ln.y < rightMinY {
				rightMinY = ln.y
			}
			rightLines = append(rightLines, ln)
		}

		if len(rightLines) < 2 {
			return parsedCard{}, false
		}
		if rightMaxX-rightMinX > rightAlignTol {
			return parsedCard{}, false
		}
		if leftCell.xEnd+colSepMin > rightMinX {
			return parsedCard{}, false
		}
		if leftLine.y > rightMaxY+1.0 || leftLine.y < rightMinY-1.0 {
			return parsedCard{}, false
		}

		return parsedCard{
			leftIdx:    leftIdx,
			leftCell:   leftCell,
			rightLines: rightLines,
			rightMinX:  rightMinX,
		}, true
	}

	// Evaluate 3-line window first so consecutive 3-line cards (e.g. 01, 02, 03) never greedily
	// swallow the top right line of the next card; promote to 4 lines when needed (either when
	// the left label sits on line index 2 before right's 3rd line, or when line index 2 is an
	// unfinished mid-sentence line whose right-aligned continuation is not starting a new card).
	card, ok3 := evalWindow(3)
	consumed := 3
	if !ok3 {
		card4, ok4 := evalWindow(4)
		if !ok4 {
			return "", 0
		}
		card = card4
		consumed = 4
	} else if card4, ok4 := evalWindow(4); ok4 {
		// Extend 3 -> 4 only when line 2 did not finish a sentence AND line 3 is not the start
		// of the next left-label card.
		prevRight := lines[start+2]
		nextStartsNewCard := start+4 < len(lines) &&
			len(lines[start+4].cells) == 1 &&
			lines[start+3].y-lines[start+4].y <= maxAdjGap &&
			lines[start+4].cells[0].xEnd+colSepMin <= card.rightMinX &&
			utf8.RuneCountInString(strings.TrimSpace(lines[start+4].text)) <= 16
		if !endsWithSentencePunct(prevRight.text) && !nextStartsNewCard {
			card = card4
			consumed = 4
		}
	}

	label := strings.TrimSpace(card.leftCell.text)
	firstRight := strings.TrimSpace(card.rightLines[0].text)
	if endsWithSentencePunct(firstRight) {
		body := firstRight
		for _, rl := range card.rightLines[1:] {
			body = joinPDFTextFragments(body, rl.text)
		}
		return fmt.Sprintf("- **%s**：%s", label, body), consumed
	}

	desc := ""
	for _, rl := range card.rightLines[1:] {
		desc = joinPDFTextFragments(desc, rl.text)
	}
	return fmt.Sprintf("- **%s · %s**：%s", label, firstRight, desc), consumed
}

// tryConsumePDFHeading promotes a single-column large-font heading line to "### 标题" and
// merges immediately following wrapped continuation lines of the same font size (within 10%)
// and tight vertical spacing so multi-line cover titles never split into two headings.
func tryConsumePDFHeading(lines []pdfLine, start int, bodyFS float64) (string, int) {
	first := lines[start]
	if !isLargeFontPDFHeading(first, bodyFS) {
		return "", 0
	}

	merged := strings.TrimSpace(first.text)
	consumed := 1
	baseFS := first.fontSize
	prevY := first.y

	for idx := start + 1; idx < len(lines); idx++ {
		next := lines[idx]
		if len(next.cells) >= 2 {
			break
		}
		if next.fontSize <= 0 || math.Abs(next.fontSize-baseFS) > baseFS*0.10 {
			break
		}
		dy := prevY - next.y
		maxWrapGap := math.Max(baseFS, next.fontSize) * 1.8
		if dy < -2 || dy > maxWrapGap {
			break
		}
		nextTrimmed := strings.TrimSpace(next.text)
		if nextTrimmed == "" || isStandalonePDFPageNumber(nextTrimmed, true) {
			break
		}
		// Never merge a brand-new chapter/numbered heading, list item, or TOC leader entry into the previous title.
		if startsLikePDFBlock(nextTrimmed) || pdfShortHeadingRe.MatchString(nextTrimmed) || isPDFTOCLine(nextTrimmed) || strings.HasPrefix(nextTrimmed, "#") {
			break
		}
		lower := strings.ToLower(nextTrimmed)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			break
		}
		if utf8.RuneCountInString(merged)+utf8.RuneCountInString(nextTrimmed) > 90 {
			break
		}
		// Stop if next actually begins a multi-row table.
		if _, tblConsumed := tryConsumePDFTable(lines, idx, bodyFS); tblConsumed >= 2 {
			break
		}

		merged = joinPDFTextFragments(merged, nextTrimmed)
		prevY = next.y
		consumed++
	}

	if !strings.HasPrefix(merged, "#") {
		merged = "### " + merged
	}
	return merged, consumed
}

// consumePDFParagraph collects contiguous body lines into a single Markdown paragraph until
// hitting a table, large-font heading, annotated paragraph break, font-size shift, list item,
// or standalone short heading.
func consumePDFParagraph(lines []pdfLine, start int, bodyFS float64) (string, int) {
	first := lines[start]
	para := strings.TrimSpace(first.text)
	consumed := 1
	prevFS := first.fontSize
	prevText := first.text

	for idx := start + 1; idx < len(lines); idx++ {
		ln := lines[idx]
		if _, tblConsumed := tryConsumePDFTable(lines, idx, bodyFS); tblConsumed >= 2 {
			break
		}
		if _, codeConsumed := tryConsumePDFCodeBlock(lines, idx, bodyFS); codeConsumed >= 2 {
			break
		}
		if _, cardConsumed := tryConsumePDFLeftLabelBlock(lines, idx, bodyFS); cardConsumed >= 3 {
			break
		}
		if isLargeFontPDFHeading(ln, bodyFS) {
			break
		}
		fontShifted := prevFS > 0 && ln.fontSize > 0 &&
			(ln.fontSize >= prevFS*1.16 || prevFS >= ln.fontSize*1.16)
		if ln.paraBreak || fontShifted || startsLikePDFBlock(ln.text) ||
			isShortPDFHeadingLine(prevText) || isShortPDFHeadingLine(ln.text) ||
			isPDFTOCLine(prevText) || isPDFTOCLine(ln.text) {
			break
		}

		para = joinPDFTextFragments(para, ln.text)
		prevFS = ln.fontSize
		prevText = ln.text
		consumed++
	}
	return strings.TrimSpace(para), consumed
}

// computeBodyFontSize estimates the main body font size using a character-weighted median.
func computeBodyFontSize(glyphs []pdfGlyph) float64 {
	type fsEntry struct {
		fs     float64
		weight int
	}
	entries := make([]fsEntry, 0, len(glyphs))
	totalWeight := 0
	for _, g := range glyphs {
		if g.FontSize <= 0 {
			continue
		}
		w := countNonSpaceRunes(g.S)
		if w <= 0 {
			continue
		}
		entries = append(entries, fsEntry{fs: g.FontSize, weight: w})
		totalWeight += w
	}
	if totalWeight == 0 {
		return 10.0
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].fs < entries[j].fs
	})
	mid := totalWeight / 2
	acc := 0
	for _, e := range entries {
		acc += e.weight
		if acc >= mid {
			return e.fs
		}
	}
	return entries[len(entries)-1].fs
}

func computeBodyFontSizeFromLines(lines []pdfLine) float64 {
	type fsEntry struct {
		fs     float64
		weight int
	}
	entries := make([]fsEntry, 0, len(lines))
	totalWeight := 0
	for _, ln := range lines {
		if ln.fontSize <= 0 {
			continue
		}
		w := countNonSpaceRunes(ln.text)
		if w <= 0 {
			continue
		}
		entries = append(entries, fsEntry{fs: ln.fontSize, weight: w})
		totalWeight += w
	}
	if totalWeight == 0 {
		return 10.0
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].fs < entries[j].fs
	})
	mid := totalWeight / 2
	acc := 0
	for _, e := range entries {
		acc += e.weight
		if acc >= mid {
			return e.fs
		}
	}
	return entries[len(entries)-1].fs
}

// isLargeFontPDFHeading identifies standalone single-column large-font headings while rejecting
// multi-column rows (such as KPI metric banners "7 99.5% 23ms P1"), page numbers, and URLs.
func isLargeFontPDFHeading(ln pdfLine, bodyFS float64) bool {
	if len(ln.cells) >= 2 {
		return false
	}
	if bodyFS <= 0 || ln.fontSize < bodyFS*1.22 {
		return false
	}
	s := strings.TrimSpace(ln.text)
	if s == "" {
		return false
	}
	runeLen := utf8.RuneCountInString(s)
	if runeLen < 2 || runeLen > 45 {
		return false
	}
	if isStandalonePDFPageNumber(s, true) {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(s)
	if strings.ContainsRune("。！？；，.!?;,…、", lastRune) {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.In(r, unicode.Han) {
			hasLetter = true
			break
		}
	}
	return hasLetter
}
