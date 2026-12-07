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

// TestCharacterSelectionFrameToleratesTabBarAbove deckt die oberste Listenzeile
// ab: ihr Goldrahmen grenzt direkt an die goldene Registerleiste, und die
// Nachbarzeilen tragen gedimmte Goldkanten auf denselben Spalten.
func TestCharacterSelectionFrameToleratesTabBarAbove(t *testing.T) {
	frame := image.Rect(750, 150, 1206, 288)
	capture := characterRowCapture(1920, 1080, frame, characterGlyphsA, nil, true)
	gold := color.RGBA{R: 190, G: 135, B: 60, A: 255}
	dimGold := color.RGBA{R: 132, G: 112, B: 66, A: 255}
	fillRect(capture, image.Rect(frame.Min.X, frame.Min.Y-6, frame.Max.X, frame.Min.Y-3), gold)
	fillRect(capture, image.Rect(frame.Min.X, frame.Max.Y+4, frame.Min.X+2, frame.Max.Y+80), dimGold)
	fillRect(capture, image.Rect(frame.Max.X-2, frame.Max.Y+4, frame.Max.X, frame.Max.Y+80), dimGold)
	detected, ok := characterSelectionFrame(capture)
	if !ok || detected != frame {
		t.Fatalf("Rahmen=%v erkannt=%t, want %v", detected, ok, frame)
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

// TestCharacterSelectionFramePrefersClosedBorderOverSceneGlow deckt eine echte
// Fehlaufnahme ab: links der Liste bildet ein Szenenlicht ein kleineres
// Linienpaar, dessen Kantenspalten nur teilweise golden sind. Der engere Kasten
// darf den Auswahlrahmen nicht verdrängen; entscheidend ist die
// Kantenabdeckung.
func TestCharacterSelectionFramePrefersClosedBorderOverSceneGlow(t *testing.T) {
	frame := image.Rect(1555, 70, 1861, 158)
	capture := characterRowCapture(1920, 1080, frame, characterGlyphsA, nil, true)
	gold := color.RGBA{R: 190, G: 135, B: 60, A: 255}
	glow := image.Rect(400, 300, 700, 392)
	fillRect(capture, image.Rect(glow.Min.X, glow.Min.Y, glow.Max.X, glow.Min.Y+2), gold)
	fillRect(capture, image.Rect(glow.Min.X, glow.Max.Y-2, glow.Max.X, glow.Max.Y), gold)
	// Szenenlichter decken nur einen Teil der Zeilenhöhe ab (gemessen 68–77 %).
	edgeEnd := glow.Min.Y + (glow.Max.Y-glow.Min.Y)*7/10
	fillRect(capture, image.Rect(glow.Min.X, glow.Min.Y, glow.Min.X+2, edgeEnd), gold)
	fillRect(capture, image.Rect(glow.Max.X-2, glow.Min.Y, glow.Max.X, edgeEnd), gold)

	detected, ok := characterSelectionFrame(capture)
	if !ok || detected != frame {
		t.Fatalf("Rahmen=%v erkannt=%t, want %v", detected, ok, frame)
	}
}

// TestCharacterSelectionFrameAcceptsDimLeftBorder deckt die echte Liste ab: die
// linke Kante ist eine halbtransparente, durchlaufende Linie über dem bewegten
// Szenenhintergrund und bleibt messbar unter der Goldschwelle; getragen wird die
// Zeile von der rechten Kante allein.
func TestCharacterSelectionFrameAcceptsDimLeftBorder(t *testing.T) {
	frame := image.Rect(1555, 70, 1861, 158)
	capture := characterRowCapture(1920, 1080, frame, characterGlyphsA, nil, true)
	dim := color.RGBA{R: 110, G: 88, B: 55, A: 255}
	fillRect(capture, image.Rect(frame.Min.X, 0, frame.Min.X+2, frame.Min.Y), dim)
	fillRect(capture, image.Rect(frame.Min.X, frame.Max.Y, frame.Min.X+2, 1080), dim)

	detected, ok := characterSelectionFrame(capture)
	if !ok || detected != frame {
		t.Fatalf("Rahmen=%v erkannt=%t, want %v", detected, ok, frame)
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

// TestSelectedCharacterRowWithoutNameCountsAsMiss deckt einen Fehltreffer der
// Rahmensuche ab: ein geschlossener Goldrahmen ohne Namensglyphen (Szene,
// Übergang) darf die Charakterauswahl nicht abbrechen, sondern muss als
// Nicht-Treffer durchgehen.
func TestSelectedCharacterRowWithoutNameCountsAsMiss(t *testing.T) {
	directory := t.TempDir()
	anchorPath := filepath.Join(directory, "mrbones-selected.png")
	nativeFrame := image.Rect(500, 100, 804, 192)
	anchor := resizeCharacterFrame(characterRowCapture(1280, 720, nativeFrame, characterGlyphsA, nil, true), nativeFrame, image.Pt(210, 60))
	writePNG(t, anchorPath, anchor)

	frame := image.Rect(1555, 70, 1861, 158)
	capture := characterRowCapture(1920, 1080, frame, nil, nil, true)
	difference, detected, err := matchSelectedCharacterRow(capture, anchorPath)
	if err != nil {
		t.Fatalf("err=%v, want keinen Fehler", err)
	}
	if difference != 1 || detected != frame {
		t.Fatalf("difference=%f Rahmen=%v, want 1 und %v", difference, detected, frame)
	}
}

// characterShortName zeichnet einen kurzen Namen als dünne senkrechte Striche:
// je Bildzeile bleiben nur wenige helle Pixel, wie bei einem echten
// zweibuchstabigen Namen (gemessen 6–8 Pixel bei 306 px Zeilenbreite).
func characterShortName(img *image.RGBA, frame image.Rectangle) {
	text := color.RGBA{R: 225, G: 225, B: 215, A: 255}
	top := frame.Min.Y + frame.Dy()*3/10
	bottom := top + frame.Dy()/8
	for stroke := 0; stroke < 6; stroke++ {
		x := frame.Min.X + frame.Dx()*(20+stroke*2)/100
		fillRect(img, image.Rect(x, top, x+1, bottom), text)
	}
}

// TestSelectedCharacterNameToleratesShortNames deckt den echten Fall eines
// zweibuchstabigen Namens ab: seine Glyphen liefern je Zeile nur 6–8 helle
// Pixel, die frühere Textschwelle lag bei 9 und das Namensband zerfiel in
// Fragmente, die als "kein lesbares Namensband" endeten.
func TestSelectedCharacterNameToleratesShortNames(t *testing.T) {
	anchorPath := filepath.Join(t.TempDir(), "short-selected.png")
	anchorFrame := image.Rect(500, 100, 804, 192)
	anchor := resizeCharacterFrame(characterRowCapture(1280, 720, anchorFrame, nil, nil, true), anchorFrame, image.Pt(315, 90))
	characterShortName(anchor, anchor.Bounds())
	writePNG(t, anchorPath, anchor)

	frame := image.Rect(1555, 70, 1861, 158)
	capture := characterRowCapture(1920, 1080, frame, nil, nil, true)
	characterShortName(capture, frame)
	difference, err := matchSelectedCharacterName(capture, anchorPath)
	if err != nil {
		t.Fatalf("err=%v, want einen gefundenen Namen", err)
	}
	if difference > characterNameMaxDifference {
		t.Fatalf("difference=%f, want <= %f", difference, characterNameMaxDifference)
	}
}
