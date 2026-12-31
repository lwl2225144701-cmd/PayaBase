package parser

import (
	"math"
	"strings"
)

// tryConsumePDFTable checks whether lines[start:] begins a multi-row tabular block
// (>=2 consecutive aligned rows with >=2 horizontally separated columns, including 2-row
// KPI metric-and-label cards) and formats it as a standard GFM Markdown table.
// Once the header and at least one complete data row establish per-column X anchors,
// it also merges single-column wrapped continuations and vertically centered multi-line
// cells back into their proper table rows.
func tryConsumePDFTable(lines []pdfLine, start int, bodyFS float64) (string, int) {
	if start+1 >= len(lines) {
		return "", 0
	}
	first := lines[start]
	if !isPDFTableCandidateLine(first, bodyFS) {
		return "", 0
	}

	colCount := len(first.cells)
	if colCount < 2 || colCount > 10 {
		return "", 0
	}
	if bodyFS <= 0 {
		bodyFS = 10.0
	}

	maxRowGap := math.Max(42.0, bodyFS*4.5)
	headerMaxRowGap := math.Max(maxRowGap, first.fontSize*2.6)
	alignTol := math.Max(48.0, bodyFS*4.8)
	tightWrapGap := math.Max(12.0, bodyFS*1.8)

	// Require the first data row (start+1) to share colCount within headerMaxRowGap, then anchor
	// per-column X bounds from data rows (start+1 onward) so a centered header (e.g. "项目 | 详情")
	// or large-font KPI metric row (e.g. "7 | 99.5% | 23ms | P1") never skews column anchors.
	second := lines[start+1]
	gap01 := first.y - second.y
	if gap01 < -4 || gap01 > headerMaxRowGap || len(second.cells) != colCount || !isPDFTableCandidateLine(second, bodyFS) {
		return "", 0
	}

	colXStart := make([]float64, colCount)
	colXEnd := make([]float64, colCount)
	firstRow := make([]string, colCount)
	secondRow := make([]string, colCount)
	for c := 0; c < colCount; c++ {
		colXStart[c] = second.cells[c].xStart
		colXEnd[c] = second.cells[c].xEnd
		firstRow[c] = strings.TrimSpace(first.cells[c].text)
		secondRow[c] = strings.TrimSpace(second.cells[c].text)
	}
	if !isHeaderRowCompatibleWithData(first.cells, colXStart, colXEnd, alignTol) {
		return "", 0
	}

	updateAnchors := func(cells []pdfCell, cols []int) {
		for k, cell := range cells {
			c := cols[k]
			if cell.xStart < colXStart[c] {
				colXStart[c] = cell.xStart
			}
			if cell.xEnd > colXEnd[c] {
				colXEnd[c] = cell.xEnd
			}
		}
	}

	// A 2-row KPI card pairs a large-font metric row (first) with a smaller label row (second).
	// Keep it cleanly scoped so a short footnote below Col 0 is not absorbed as a continuation.
	isKPICard := first.fontSize >= bodyFS*1.22 && second.fontSize > 0 && second.fontSize < first.fontSize*0.85

	tableRows := [][]string{firstRow, secondRow}
	fullRows := 2
	end := start + 2

	for end < len(lines) {
		cur := lines[end]
		prev := lines[end-1]
		rowGap := prev.y - cur.y
		if rowGap < -4 || rowGap > maxRowGap {
			break
		}

		// Complete colCount-column row.
		if len(cur.cells) == colCount {
			if !isPDFTableCandidateLine(cur, bodyFS) {
				break
			}
			aligned := true
			for c := 1; c < colCount; c++ {
				if math.Abs(cur.cells[c].xStart-colXStart[c]) > alignTol &&
					math.Abs(cur.cells[c].xEnd-colXEnd[c]) > alignTol {
					aligned = false
					break
				}
			}
			if !aligned {
				break
			}
			row := make([]string, colCount)
			for c := 0; c < colCount; c++ {
				row[c] = strings.TrimSpace(cur.cells[c].text)
				if cur.cells[c].xStart < colXStart[c] {
					colXStart[c] = cur.cells[c].xStart
				}
				if cur.cells[c].xEnd > colXEnd[c] {
					colXEnd[c] = cur.cells[c].xEnd
				}
			}
			tableRows = append(tableRows, row)
			fullRows++
			end++
			continue
		}

		// Partial-column rows (1 .. colCount-1 cells) are only merged for regular tables once
		// header + at least one full data row have established horizontal column anchors.
		if isKPICard || fullRows < 2 || len(cur.cells) == 0 || len(cur.cells) > colCount {
			break
		}
		if !isPDFTablePartialLineEligible(cur, bodyFS) {
			break
		}
		curCols, ok := mapCellsToTableColumns(cur.cells, colXStart, colXEnd, bodyFS, alignTol)
		if !ok {
			break
		}

		// Situation B: Vertically centered multi-line wrapped row (2~4 tightly spaced partial lines
		// collectively covering multiple distinct columns, e.g. right-col line 1, centered left-col
		// label, right-col continuation). Checked before Situation A so a new wrapped row right
		// below a compact table row is never swallowed into the previous row.
		if mergedRow, groupLen := tryMergeCenteredTableRow(lines, end, colCount, curCols, colXStart, colXEnd, bodyFS, alignTol, tightWrapGap, updateAnchors); groupLen >= 2 {
			tableRows = append(tableRows, mergedRow)
			end += groupLen
			continue
		}

		// Situation A: Single-column (or subset-column) wrapped continuation tightly below
		// the immediately preceding table row whose corresponding column already has text.
		if rowGap <= tightWrapGap && len(tableRows) > 0 {
			if len(cur.cells) == 1 && curCols[0] == 0 && startsLikePDFBlock(cur.text) {
				break
			}
			lastRow := tableRows[len(tableRows)-1]
			allHavePrev := true
			for _, c := range curCols {
				if strings.TrimSpace(lastRow[c]) == "" {
					allHavePrev = false
					break
				}
			}
			if allHavePrev {
				for k, cell := range cur.cells {
					c := curCols[k]
					lastRow[c] = joinPDFTableCellText(lastRow[c], cell.text)
				}
				updateAnchors(cur.cells, curCols)
				end++
				continue
			}
		}

		break
	}

	consumed := end - start
	if fullRows < 2 || len(tableRows) < 2 {
		return "", 0
	}
	// Re-verify the header row against the final accumulated data-row column bounds.
	if !isHeaderRowCompatibleWithData(first.cells, colXStart, colXEnd, alignTol) {
		return "", 0
	}

	return formatMarkdownTable(tableRows, colCount), consumed
}

func tryMergeCenteredTableRow(
	lines []pdfLine,
	start int,
	colCount int,
	firstCols []int,
	colXStart, colXEnd []float64,
	bodyFS, alignTol, tightWrapGap float64,
	updateAnchors func(cells []pdfCell, cols []int),
) ([]string, int) {
	type partialEntry struct {
		cells []pdfCell
		cols  []int
	}

	group := []partialEntry{{cells: lines[start].cells, cols: firstCols}}
	covered := make([]bool, colCount)
	for _, c := range firstCols {
		covered[c] = true
	}

	for look := start + 1; look < len(lines) && len(group) < 4; look++ {
		next := lines[look]
		if len(next.cells) == 0 || len(next.cells) >= colCount {
			break
		}
		if !isPDFTablePartialLineEligible(next, bodyFS) {
			break
		}
		stepGap := lines[look-1].y - next.y
		if stepGap < -4 || stepGap > tightWrapGap {
			break
		}
		nextCols, nok := mapCellsToTableColumns(next.cells, colXStart, colXEnd, bodyFS, alignTol)
		if !nok {
			break
		}
		group = append(group, partialEntry{cells: next.cells, cols: nextCols})
		for _, c := range nextCols {
			covered[c] = true
		}
	}

	coveredCols := 0
	for _, hit := range covered {
		if hit {
			coveredCols++
		}
	}
	if len(group) < 2 || coveredCols < 2 {
		return nil, 0
	}

	merged := make([]string, colCount)
	for _, entry := range group {
		for k, cell := range entry.cells {
			c := entry.cols[k]
			merged[c] = joinPDFTableCellText(merged[c], cell.text)
		}
		updateAnchors(entry.cells, entry.cols)
	}
	return merged, len(group)
}

func formatMarkdownTable(rows [][]string, colCount int) string {
	var b strings.Builder
	writeRow := func(vals []string) {
		b.WriteString("| ")
		for c := 0; c < colCount; c++ {
			if c > 0 {
				b.WriteString(" | ")
			}
			val := strings.ReplaceAll(strings.TrimSpace(vals[c]), "|", `\|`)
			b.WriteString(val)
		}
		b.WriteString(" |")
	}

	writeRow(rows[0])
	b.WriteByte('\n')
	b.WriteString("|")
	for c := 0; c < colCount; c++ {
		b.WriteString(" --- |")
	}
	for r := 1; r < len(rows); r++ {
		b.WriteByte('\n')
		writeRow(rows[r])
	}
	return b.String()
}

func isPDFTableCandidateLine(ln pdfLine, bodyFS float64) bool {
	if len(ln.cells) < 2 || isLargeFontPDFHeading(ln, bodyFS) {
		return false
	}
	// Skip TOC dot-leader rows like "1. Introduction ........... 3".
	if strings.Contains(ln.text, "......") || strings.Contains(ln.text, "……") {
		return false
	}
	return true
}

// isHeaderRowCompatibleWithData verifies that a candidate header row (which may use a
// different horizontal alignment or larger KPI font size than the data rows) falls cleanly
// into the non-overlapping column intervals established by data rows.
func isHeaderRowCompatibleWithData(header []pdfCell, dataMinX, dataMaxX []float64, alignTol float64) bool {
	colCount := len(header)
	if colCount < 2 || colCount != len(dataMinX) || colCount != len(dataMaxX) {
		return false
	}
	for c := 0; c < colCount; c++ {
		h := header[c]
		if c == 0 && h.xStart < dataMinX[0]-alignTol {
			return false
		}
		if c > 0 {
			if h.xStart <= dataMaxX[c-1] && h.xStart <= dataMinX[c]-alignTol {
				return false
			}
			if h.xEnd < dataMinX[c]-alignTol {
				return false
			}
		}
		if c+1 < colCount && h.xEnd >= dataMinX[c+1] {
			return false
		}
	}
	return true
}

func isPDFTablePartialLineEligible(ln pdfLine, bodyFS float64) bool {
	if len(ln.cells) == 0 || isLargeFontPDFHeading(ln, bodyFS) {
		return false
	}
	if bodyFS > 0 && ln.fontSize >= bodyFS*1.16 {
		return false
	}
	if isShortPDFHeadingLine(ln.text) {
		return false
	}
	if strings.Contains(ln.text, "......") || strings.Contains(ln.text, "……") {
		return false
	}
	return true
}

// mapCellsToTableColumns maps every cell of a partial line into a distinct strictly-increasing
// column index using the table's established [colXStart, colXEnd] anchors. Any full-width cell
// that crosses into the next column's horizontal boundary is rejected so normal body prose
// below a table never gets absorbed.
func mapCellsToTableColumns(cells []pdfCell, colXStart, colXEnd []float64, bodyFS, alignTol float64) ([]int, bool) {
	colCount := len(colXStart)
	if len(cells) == 0 || len(cells) >= colCount {
		return nil, false
	}

	xTol := math.Max(14.0, bodyFS*1.6)
	leftMargin0 := math.Max(18.0, bodyFS*2.0)

	cols := make([]int, len(cells))
	prevCol := -1
	for k, cell := range cells {
		bestCol := -1
		bestDist := math.MaxFloat64

		for c := prevCol + 1; c < colCount; c++ {
			var leftBound float64
			if c == 0 {
				leftBound = colXStart[0] - leftMargin0
			} else if colXStart[c] > colXEnd[c-1]+2.0 {
				leftBound = math.Max(colXEnd[c-1]+2.0, colXStart[c]-xTol)
			} else {
				leftBound = (colXEnd[c-1] + colXStart[c]) / 2.0
			}
			if cell.xStart < leftBound {
				continue
			}

			if c < colCount-1 {
				// Must stay strictly inside column c and never cross into column c+1.
				if cell.xEnd >= colXStart[c+1]-2.0 {
					continue
				}
			} else {
				// Last column may extend arbitrarily right, but its start must sit within the
				// column's anchor tolerance (left-aligned, centered, or right-aligned inside col).
				if math.Abs(cell.xStart-colXStart[c]) > alignTol && cell.xStart > colXEnd[c]+xTol {
					continue
				}
			}

			dist := math.Abs(cell.xStart - colXStart[c])
			if dist < bestDist {
				bestDist = dist
				bestCol = c
			}
		}

		if bestCol < 0 {
			return nil, false
		}
		cols[k] = bestCol
		prevCol = bestCol
	}
	return cols, true
}

func joinPDFTableCellText(prev, next string) string {
	return joinPDFTextFragments(prev, next)
}
