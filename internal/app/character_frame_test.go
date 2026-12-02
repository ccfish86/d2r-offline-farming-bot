package app

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
)

// characterGlyph beschreibt ein Textrechteck in relativen Koordinaten innerhalb
// des Auswahlrahmens. Dadurch lässt sich derselbe Name in jeder Clientgröße
// zeichnen und die Auflösungsunabhängigkeit direkt prüfen.
type characterGlyph struct{ x0, y0, x1, y1 float64 }

var (
	characterGlyphsA = []characterGlyph{{0.10, 0.22, 0.26, 0.44}, {0.32, 0.22, 0.36, 0.44}, {0.42, 0.28, 0.58, 0.38}}
	characterGlyphsB = []characterGlyph{{0.16, 0.22, 0.24, 0.44}, {0.40, 0.22, 0.52, 0.44}}
)

// characterRowCapture zeichnet eine Auswahlzeile: goldener Rahmen (bei closed
// auch mit Seitenkanten), Namensglyphen und optional eine Stufenzeile.
func characterRowCapture(width, height int, frame image.Rectangle, glyphs []characterGlyph, level *characterGlyph, closed bool) *image.RGBA {
	background := color.RGBA{R: 35, G: 31, B: 31, A: 255}
	text := color.RGBA{R: 225, G: 225, B: 215, A: 255}
	gold := color.RGBA{R: 190, G: 135, B: 60, A: 255}
	img := solidCapture(width, height, background)
	fillRect(img, image.Rect(frame.Min.X, frame.Min.Y, frame.Max.X, frame.Min.Y+2), gold)
	fillRect(img, image.Rect(frame.Min.X, frame.Max.Y-2, frame.Max.X, frame.Max.Y), gold)
	if closed {
		fillRect(img, image.Rect(frame.Min.X, frame.Min.Y, frame.Min.X+2, frame.Max.Y), gold)
		fillRect(img, image.Rect(frame.Max.X-2, frame.Min.Y, frame.Max.X, frame.Max.Y), gold)
	}
	for _, glyph := range glyphs {
		fillRect(img, characterGlyphRect(frame, glyph), text)
	}
	if level != nil {
		fillRect(img, characterGlyphRect(frame, *level), text)
	}
	return img
}

func characterGlyphRect(frame image.Rectangle, glyph characterGlyph) image.Rectangle {
	return image.Rect(
		frame.Min.X+int(glyph.x0*float64(frame.Dx())),
		frame.Min.Y+int(glyph.y0*float64(frame.Dy())),
		frame.Min.X+int(glyph.x1*float64(frame.Dx())),
		frame.Min.Y+int(glyph.y1*float64(frame.Dy())),
	)
}

func TestCharacterSelectionFrameFindsClosedBorderAtAnyClientSize(t *testing.T) {
	cases := []struct {
		width, height int
		frame         image.Rectangle
	}{
		{1280, 720, image.Rect(500, 100, 804, 192)},
		{1920, 1080, image.Rect(750, 150, 1206, 288)},
		{1600, 900, image.Rect(300, 300, 700, 414)},
	}
	for _, testCase := range cases {
		capture := characterRowCapture(testCase.width, testCase.height, testCase.frame, characterGlyphsA, nil, true)
		detected, ok := characterSelectionFrame(capture)
		if !ok || detected != testCase.frame {
			t.Fatalf("%dx%d: Rahmen=%v erkannt=%t, want %v", testCase.width, testCase.height, detected, ok, testCase.frame)
		}
	}
}

func TestCharacterSelectionFrameIgnoresHoverHighlight(t *testing.T) {
	capture := characterRowCapture(1280, 720, image.Rect(500, 100, 804, 192), characterGlyphsA, nil, false)
	if detected, ok := characterSelectionFrame(capture); ok {
		t.Fatalf("Hover-Markierung ohne Seitenkanten wurde als Auswahl erkannt: %v", detected)
	}
	// Ohne Rahmen ist die Zeile nicht auswählbar: maximale Differenz, kein Fehler
	// und damit auch keine Vorlage nötig.
	difference, err := matchSelectedCharacterName(capture, filepath.Join(t.TempDir(), "missing.png"))
	if err != nil || difference != 1 {
		t.Fatalf("difference=%f err=%v, want 1 und keinen Fehler", difference, err)
	}
}

func TestSelectedCharacterNameMatchIsResolutionIndependent(t *testing.T) {
	directory := t.TempDir()
	anchorPath := filepath.Join(directory, "mrbones-selected.png")

	// Die Vorlage entsteht wie bei der Aufnahme aus demselben Clientfenster.
	nativeFrame := image.Rect(500, 100, 804, 192)
	anchorSize := image.Pt(210, 60)
	anchor := resizeCharacterFrame(characterRowCapture(1280, 720, nativeFrame, characterGlyphsA, nil, true), nativeFrame, anchorSize)
	writePNG(t, anchorPath, anchor)

	level := characterGlyph{0.10, 0.62, 0.30, 0.70}
	cases := []struct {
		name    string
		capture *image.RGBA
		want    float64 // obere Grenze, gegen die geprüft wird
	}{
		{"gleicher Client", characterRowCapture(1280, 720, nativeFrame, characterGlyphsA, nil, true), characterNameMaxDifference},
		{"andere Stufe", characterRowCapture(1280, 720, nativeFrame, characterGlyphsA, &level, true), characterNameMaxDifference},
		{"skalierter Client", characterRowCapture(1920, 1080, image.Rect(750, 150, 1206, 288), characterGlyphsA, nil, true), characterNameMaxDifference},
		{"UI-Mod", characterRowCapture(1600, 900, image.Rect(300, 300, 700, 414), characterGlyphsA, nil, true), characterNameMaxDifference},
		{"anderer Name", characterRowCapture(1280, 720, nativeFrame, characterGlyphsB, nil, true), -characterNameMaxDifference},
	}
	for _, testCase := range cases {
		difference, err := matchSelectedCharacterName(testCase.capture, anchorPath)
		if err != nil {
			t.Fatalf("%s: %v", testCase.name, err)
		}
		if testCase.want > 0 && difference > testCase.want {
			t.Fatalf("%s: difference=%f, want <= %f", testCase.name, difference, testCase.want)
		}
		if testCase.want < 0 && difference <= -testCase.want {
			t.Fatalf("%s: difference=%f, want > %f", testCase.name, difference, -testCase.want)
		}
	}
}
