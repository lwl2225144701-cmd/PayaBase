package parser

import (
	"strings"
	"testing"
)

func TestExpandVectorClusterSmallBodyFSAbsorbs10ptTicksAndSkips17ptHeading(t *testing.T) {
	// Simulate a code/table-heavy PDF page where bodyFS = 7.8pt, containing:
	// - A line chart plot area at X=120..440, Y=300..440
	// - Left Y-axis ticks (0..5) at 10pt (which would fail 7.8*1.18=9.2pt and 7.8*1.22=9.5pt if raw bodyFS were used!)
	// - Bottom multi-column X-axis ticks (100, 300, 500, 800, 1000, 1200) at 10pt
	// - A 17pt section heading "附录 B：配置片段示例" sitting 22pt below the plot box (must NOT be absorbed!)
	orig := pdfVectorCluster{
		Left:             120,
		Bottom:           300,
		Right:            440,
		Top:              440,
		Count:            10,
		FilledShapeCount: 8,
	}

	pageLines := []pdfLine{
		// Left Y-axis ticks (10pt) at X=102..108
		{y: 436, fontSize: 10.0, text: "5", cells: []pdfCell{{text: "5", xStart: 102, xEnd: 108}}},
		{y: 408, fontSize: 10.0, text: "4", cells: []pdfCell{{text: "4", xStart: 102, xEnd: 108}}},
		{y: 380, fontSize: 10.0, text: "3", cells: []pdfCell{{text: "3", xStart: 102, xEnd: 108}}},
		{y: 352, fontSize: 10.0, text: "2", cells: []pdfCell{{text: "2", xStart: 102, xEnd: 108}}},
		{y: 324, fontSize: 10.0, text: "1", cells: []pdfCell{{text: "1", xStart: 102, xEnd: 108}}},
		{y: 298, fontSize: 10.0, text: "0", cells: []pdfCell{{text: "0", xStart: 102, xEnd: 108}}},
		// Bottom multi-column X-axis ticks (10pt) at Y=282
		{
			y:        282,
			fontSize: 10.0,
			text:     "100 300 500 800 1000 1200",
			cells: []pdfCell{
				{text: "100", xStart: 124, xEnd: 142},
				{text: "300", xStart: 182, xEnd: 200},
				{text: "500", xStart: 242, xEnd: 260},
				{text: "800", xStart: 302, xEnd: 320},
				{text: "1000", xStart: 360, xEnd: 384},
				{text: "1200", xStart: 420, xEnd: 444},
			},
		},
		// 17pt section heading sitting at Y=258 (cellTop=273.6 is 26.4pt below orig.Bottom=300,
		// inside the 30pt top/bottom band, yet below the X-axis ticks at Y=282) -> must NOT be absorbed.
		{
			y:        258,
			fontSize: 17.0,
			text:     "附录 B：配置片段示例",
			cells:    []pdfCell{{text: "附录 B：配置片段示例", xStart: 72, xEnd: 260}},
		},
	}

	expanded := expandVectorClusterWithOuterLabels(orig, pageLines, nil, 7.8, 595.3, 841.9)

	// Y-axis ticks (xStart=102 -> Left <= 100) and X-axis ticks (xEnd=444 -> Right >= 446,
	// y=282, fs=10 -> cellBot = 282 - 3.2 = 278.8 -> Bottom <= 278.8) must all be inside expanded bounds.
	if expanded.Left > 100.5 {
		t.Errorf("expected expanded.Left <= 100.5 to cover 10pt Y-axis ticks on bodyFS=7.8 page, got %.2f", expanded.Left)
	}
	if expanded.Right < 445.5 {
		t.Errorf("expected expanded.Right >= 445.5 to cover 10pt X-axis '1200' tick, got %.2f", expanded.Right)
	}
	if expanded.Bottom > 279.0 || expanded.Bottom < 275.0 {
		t.Errorf("expected expanded.Bottom around 278.8 (absorbed 10pt X-axis ticks without absorbing 17pt heading at Y=278), got %.2f", expanded.Bottom)
	}
	// Verify 17pt heading at xStart=72 was NOT absorbed (Left stayed at ~100, not pulled to 70).
	if expanded.Left < 90.0 {
		t.Errorf("expected 17pt heading at x=72 NOT to be absorbed, got expanded.Left=%.2f", expanded.Left)
	}

	// Verify filterGlyphsOutsideVectorFigures filters all Y-axis (0..5) and X-axis (100..1200) glyphs
	// into FallbackText while preserving the 17pt section heading outside the figure.
	var glyphs []pdfGlyph
	for _, ln := range pageLines {
		for _, c := range ln.cells {
			glyphs = append(glyphs, pdfGlyph{
				S:        c.text,
				X:        c.xStart,
				Y:        ln.y,
				W:        c.xEnd - c.xStart,
				FontSize: ln.fontSize,
			})
		}
	}
	imgs := []pdfPageImage{{
		PageNo:         16,
		Filename:       "pdf_p16_fig01.png",
		Left:           expanded.Left,
		Bottom:         expanded.Bottom,
		Right:          expanded.Right,
		Top:            expanded.Top,
		Y:              (expanded.Bottom + expanded.Top) / 2.0,
		IsVectorFigure: true,
	}}

	kept := filterGlyphsOutsideVectorFigures(glyphs, imgs)
	if len(kept) != 1 || kept[0].S != "附录 B：配置片段示例" {
		t.Fatalf("expected only 17pt section heading preserved outside vector figure, got kept=%+v", kept)
	}
	for _, wantTick := range []string{"0", "1", "2", "3", "4", "5", "100", "300", "500", "800", "1000", "1200"} {
		if !strings.Contains(imgs[0].FallbackText, wantTick) {
			t.Errorf("expected FallbackText to include absorbed tick %q, got %q", wantTick, imgs[0].FallbackText)
		}
	}
}

func TestClampVectorCropBoxStopsBelowAdjacentTableBorderAndText(t *testing.T) {
	// Reproduce real Page 3 pie chart geometry:
	// - Pie chart original vector cluster: [186.5, 200.7, 382.3, 403.5]
	// - Absorbed outer top label "External" at y=416.4, fs=10.0 -> cellTop = 416.4 + 9.2 = 425.6
	// - Table bottom border line directly above External at Y=424.4 (Left=57, Right=513, Bottom=424.4, Top=424.8)
	// - Table last row text at y=433.6, fs=8.0 -> lineBot = 433.6 - 2.4 = 431.2
	// - Without clamping, cropTop = 425.6 + 6.0 = 431.6 (bleeding into BOTH the table border at 424.4 AND table row at 431.2!)
	// - With clampVectorCropBox, cropTop must stop strictly below the table bottom border (<= 423.9) and never cut into table border/text.
	orig := pdfVectorCluster{
		Left:             186.5,
		Bottom:           200.7,
		Right:            382.3,
		Top:              403.5,
		Count:            5,
		CurveCount:       5,
		FilledShapeCount: 5,
	}

	pageLines := []pdfLine{
		{
			y:        455.4,
			fontSize: 8.0,
			text:     "运营 有效回答率 72% 88% 94%",
			cells: []pdfCell{
				{text: "运营", xStart: 62, xEnd: 78},
				{text: "有效回答率", xStart: 141, xEnd: 181},
				{text: "72%", xStart: 269, xEnd: 283},
				{text: "88%", xStart: 348, xEnd: 362},
				{text: "94%", xStart: 433, xEnd: 447},
			},
		},
		{
			y:        433.6,
			fontSize: 8.0,
			text:     "安全 权限误召回 未统计 0 0",
			cells: []pdfCell{
				{text: "安全", xStart: 62, xEnd: 78},
				{text: "权限误召回", xStart: 141, xEnd: 181},
				{text: "未统计", xStart: 269, xEnd: 293},
				{text: "0", xStart: 348, xEnd: 354},
				{text: "0", xStart: 433, xEnd: 439},
			},
		},
		{
			y:        416.4,
			fontSize: 10.0,
			text:     "External",
			cells:    []pdfCell{{text: "External", xStart: 230.0, xEnd: 263.5}},
		},
		// Trailing paragraph line below pie chart (no horizontal border between chart and prose)
		{
			y:        185.0,
			fontSize: 10.0,
			text:     "本图展示了五大核心数据源的接入比例分布情况。",
			cells:    []pdfCell{{text: "本图展示了五大核心数据源的接入比例分布情况。", xStart: 72, xEnd: 320}},
		},
	}

	tableRects := []pdfRect{{Left: 54, Bottom: 424.0, Right: 515, Top: 468.0}}
	hLines := []pdfRect{
		{Left: 57.0, Bottom: 424.4, Right: 513.4, Top: 424.8}, // Table bottom border line
	}

	expanded := expandVectorClusterWithOuterLabels(orig, pageLines, tableRects, 8.0, 595.3, 841.9)
	if expanded.Top < 425.0 {
		t.Fatalf("expected 'External' absorbed into expanded.Top (~425.6), got %.2f", expanded.Top)
	}

	_, cropBottom, _, cropTop := clampVectorCropBox(
		expanded, orig, pageLines, tableRects, hLines, vectorCropPadPt, 595.3, 841.9,
	)

	// Upward clamp must stop strictly below table bottom border (424.4 - 0.5 = 423.9) and well below table row bottom (431.2).
	if cropTop > 424.0 {
		t.Errorf("expected cropTop clamped strictly below table bottom border Y=424.4 (<= 423.9), got %.2f", cropTop)
	}
	if cropTop <= orig.Top {
		t.Errorf("expected cropTop to remain above orig.Top (%.2f), got %.2f", orig.Top, cropTop)
	}

	// Downward clamp (no border below) must stop above trailing prose top (185 + 9.5 + 1.5 = 196.0),
	// preventing pad=6 from reaching down to 200.7-6=194.7 into the prose line.
	if cropBottom < 195.9 {
		t.Errorf("expected cropBottom clamped above below prose top (196.0), got %.2f", cropBottom)
	}
	if cropBottom >= orig.Bottom {
		t.Errorf("expected cropBottom to remain below orig.Bottom (%.2f), got %.2f", orig.Bottom, cropBottom)
	}

	// Confirm pdfPageImage bounds stay on expanded cl so External's glyphs are still filtered cleanly.
	extGlyphs := []pdfGlyph{{S: "External", X: 230.0, Y: 416.4, W: 33.5, FontSize: 10.0}}
	imgs := []pdfPageImage{{
		Left:           expanded.Left,
		Bottom:         expanded.Bottom,
		Right:          expanded.Right,
		Top:            expanded.Top,
		IsVectorFigure: true,
	}}
	if rem := filterGlyphsOutsideVectorFigures(extGlyphs, imgs); len(rem) != 0 {
		t.Errorf("expected 'External' filtered by expanded cl bounds, got remaining=%+v", rem)
	}
}
