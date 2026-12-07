package app

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

const (
	// characterFrameRunGapTolerance überbrückt kleine Lücken innerhalb einer
	// goldenen Rahmenlinie (Glanz, Antialiasing), ohne zwei getrennte Linien
	// zu verschmelzen.
	characterFrameRunGapTolerance = 8
	// characterFrameGapMinPermille und characterFrameGapMaxPercent grenzen die
	// Zeilenhöhe relativ zur Client-Höhe ein. Gemessen am 1080p-Client:
	// 90/1080 = 83 ‰, am 720p-Client 60/720 = 83 ‰. Die Grenzen decken
	// UI-Modifikationen mit deutlich abweichender Zeilenhöhe mit ab.
	characterFrameGapMinPermille = 55
	characterFrameGapMaxPercent  = 14
	// characterFrameAspectMin und characterFrameAspectMax sind die beobachtete
	// Breite/Höhe-Spanne des Auswahlrahmens (1080p: 304/86 = 3,5;
	// 720p: 203/58 = 3,5).
	characterFrameAspectMin = 2.2
	characterFrameAspectMax = 4.6
	// characterFrameEdgeTenths ist der Mindestanteil goldener Pixel einer
	// Rahmenkante über die volle Zeilenhöhe (6/10 = 60 %).
	characterFrameEdgeTenths = 6
	// characterFrameCoverageTolerancePercent ist der Abstand, bis zu dem zwei
	// Kandidaten als gleichwertig gelten; dann entscheidet die Lage und erst
	// zuletzt die Größe. Gemessen an echten Aufnahmen: der Auswahlrahmen deckt
	// 93–99 % seiner Kantenspalten ab, Szenenlichter mit passendem Linienpaar
	// 68–77 %.
	characterFrameCoverageTolerancePercent = 5
	// characterFrameEdgeWindow ist die Zeilenzahl ober- und unterhalb des
	// Rahmens, in der keine fortgesetzte goldene Längslinie liegen darf. Die
	// Liste zeichnet jede Zeile mit einer eigenen, gedimmten Goldkante; nur ein
	// kurzes Fenster unterscheidet die Kante des Auswahlrahmens von einer
	// durchgehenden Zierleiste, ohne die normalen Nachbarzeilen als Verlängerung
	// zu werten.
	characterFrameEdgeWindow = 4
	// characterNameMaxDifference ist die Grenze der Tintendifferenz des
	// Namensausschnitts. Gemessen an echten Charakterauswahl-Screenshots:
	// gleicher Charakter 0,00–0,15, anderer Charakter 0,42–1,00. Die Grenze liegt
	// bewusst deutlich unter dem falschen Wert: ein falsch bestätigter Charakter
	// lädt den falschen Spielstand, eine Ablehnung kostet nur den nächsten
	// Zeilenschritt.
	characterNameMaxDifference = 0.30
	// characterNameShiftRadius gleicht Restverschiebungen des Textes aus.
	characterNameShiftRadius = 2
	// characterInkScaleMin/Max/Step durchsuchen die Skalierung der Vorlage
	// relativ zum Höhenverhältnis der beiden Namensausschnitte. Das enge Band
	// toleriert abweichende Zeilenraster (eine Antialiasing-Zeile mehr oder
	// weniger), ohne einen kürzeren Namen in den Ausschnitt eines längeren zu
	// schrumpfen.
	characterInkScaleMin  = 0.96
	characterInkScaleMax  = 1.04
	characterInkScaleStep = 0.02
	// characterInkCoveragePercent verlangt, dass ein Skalierungs-/Verschiebe-
	// Kandidat Vorlage und Aufnahme weitgehend abdeckt. Ohne diese beidseitige
	// Schranke wäre eine Teilüberdeckung (längerer oder kürzerer Name) beliebig
	// ähnlich und würde als Treffer gelten.
	characterInkCoveragePercent = 90
	// characterTextLimitFloor ist die Untergrenze der Textschwelle. Der
	// Zeileninnenraum ist dunkles Gestein; Otsu kann in dessen Helligkeitsplateau
	// kippen und dann jedes Pixel als Text zählen. Gemessen an echten
	// Charakterauswahl-Screenshots liegen die Glyphen deutlich über 70.
	characterTextLimitFloor = 70
	// characterRowLineDivisor trennt Textzeilen von durchgehenden Rahmenlinien:
	// Eine Textzeile belegt höchstens die Hälfte der Zeilenbreite mit hellen
	// Pixeln, eine goldene Rahmenlinie nahezu die gesamte Breite.
	characterRowLineDivisor = 2
	// characterTextPixelDivisor und characterTextPixelFloor legen fest, ab wie
	// vielen hellen Pixeln eine Bildzeile als Textzeile zählt. Ein zweibuch-
	// stabiger Name liefert bei 306 px Zeilenbreite nur 6–8 helle Pixel je Zeile
	// (gemessen), eine leere Zeile genau 1; mit dem früheren Divisor 30 lag die
	// Schwelle bei 9 und kurze Namen zerfielen in 1–2-Zeilen-Fetzen.
	characterTextPixelDivisor = 50
	characterTextPixelFloor   = 4
	// characterNameGrowthRows begrenzt das Ausdehnen eines Namensbandes um
	// schwache Randzeilen (Antialiasing, gedimmtes Licht), damit benachbarte
	// Textzeilen und Rahmenlinien nicht in dasselbe Band wandern.
	characterNameGrowthRows = 3
)

// characterGoldMask hält die goldene Farbmaske eines Screenshots in
// Originalkoordinaten. Gold ist die einzige Farbe des Auswahlrahmens; die
// Maske macht die Rahmensuche unabhängig von Auflösung und UI-Skalierung.
type characterGoldMask struct {
	bounds image.Rectangle
	bits   []bool
}

// isCharacterGold meldet, ob ein 8-Bit-Pixel zur goldenen Rahmenfarbe zählt.
func isCharacterGold(r, g, b uint8) bool {
	return r >= 120 && g >= 80 && uint16(r)*10 > uint16(b)*13 && uint16(g)*10 > uint16(b)*11
}

// newCharacterGoldMask baut die Farbmaske eines Screenshots.
func newCharacterGoldMask(capture image.Image) characterGoldMask {
	bounds := capture.Bounds()
	mask := characterGoldMask{bounds: bounds, bits: make([]bool, bounds.Dx()*bounds.Dy())}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := capture.At(x, y).RGBA()
			if isCharacterGold(uint8(r>>8), uint8(g>>8), uint8(b>>8)) {
				mask.bits[(y-bounds.Min.Y)*bounds.Dx()+(x-bounds.Min.X)] = true
			}
		}
	}
	return mask
}

// at meldet, ob die Maske an dieser Bildposition gold ist.
func (m characterGoldMask) at(x, y int) bool {
	if !(image.Point{x, y}).In(m.bounds) {
		return false
	}
	return m.bits[(y-m.bounds.Min.Y)*m.bounds.Dx()+(x-m.bounds.Min.X)]
}

// characterGoldSpan beschreibt eine zusammenhängende Gruppe goldener
// Zeilenbereiche: die obere bzw. untere Rahmenlinie des Auswahlrahmens.
type characterGoldSpan struct {
	minY, maxY int
	minX, maxX int
}

// characterFrameCandidate ist ein gefundener Rahmen samt Qualitätsmaß.
//
// coverage zählt, in wie vielen Prozent der Zeilen zwischen den beiden
// Längslinien auch die Kantenspalte golden ist. Das trennt den Auswahlrahmen
// (durchgehende Seitenkante) von einem Linienpaar, das ein Szenenlicht zufällig
// bildet. rightHalf markiert die Lage in der rechten Bildhälfte; dort steht die
// Charakterliste, Szenenlichter stehen davor.
type characterFrameCandidate struct {
	frame     image.Rectangle
	coverage  int
	rightHalf bool
}

// characterFrameBeats ordnet zwei Rahmenkandidaten: zuerst die schwächere
// Kantenspalte, dann die rechte Bildhälfte, zuletzt der engere Rahmen. Der
// engere Rahmen entscheidet nur bei gleichwertigen Kanten, weil eine goldene
// Registerleiste direkt über der markierten Zeile mit deren Unterkante ein
// zweites, größeres Linienpaar bildet.
func characterFrameBeats(candidate, current characterFrameCandidate) bool {
	if current.frame.Empty() {
		return true
	}
	if candidate.coverage > current.coverage+characterFrameCoverageTolerancePercent {
		return true
	}
	if candidate.coverage < current.coverage-characterFrameCoverageTolerancePercent {
		return false
	}
	if candidate.rightHalf != current.rightHalf {
		return candidate.rightHalf
	}
	return candidate.frame.Dx()*candidate.frame.Dy() < current.frame.Dx()*current.frame.Dy()
}

// characterSelectionFrame sucht den goldenen Auswahlrahmen der Offline-
// Charakterauswahl. Die Suche arbeitet ausschließlich auf dem Bild selbst:
// obere und untere Rahmenlinie bilden ein Linienpaar mit passendem Abstand,
// gleicher Breite und mindestens einer belegten Kantenspalte, die ober- und
// unterhalb des Rahmens endet. Dadurch bleiben Auflösung, Fensterskalierung und
// UI-Mods ohne Bedeutung — anders als ein festes Zeilenraster, das nur für die
// kalibrierte Clientgröße stimmt.
func characterSelectionFrame(capture image.Image) (image.Rectangle, bool) {
	mask := newCharacterGoldMask(capture)
	bounds := capture.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width == 0 || height == 0 {
		return image.Rectangle{}, false
	}
	spans := characterGoldSpans(mask, width/10)
	minGap, maxGap := height*characterFrameGapMinPermille/1000, height*characterFrameGapMaxPercent/100
	toleranceX := width / 50
	best := characterFrameCandidate{}
	for top := 0; top < len(spans); top++ {
		for bottom := top + 1; bottom < len(spans); bottom++ {
			gap := spans[bottom].minY - spans[top].maxY - 1
			if gap < minGap || gap > maxGap {
				continue
			}
			if absInt(spans[top].minX-spans[bottom].minX) > toleranceX || absInt(spans[top].maxX-spans[bottom].maxX) > toleranceX {
				continue
			}
			left, right := spans[top].minX, spans[top].maxX
			if spans[bottom].minX > left {
				left = spans[bottom].minX
			}
			if spans[bottom].maxX < right {
				right = spans[bottom].maxX
			}
			frameWidth := right - left + 1
			aspect := float64(frameWidth) / float64(gap)
			if frameWidth < width/10 || aspect < characterFrameAspectMin || aspect > characterFrameAspectMax {
				continue
			}
			leftEdge, leftCovered := characterFrameEdge(mask, left, right, gap, spans[top].minY, spans[bottom].maxY, true)
			rightEdge, rightCovered := characterFrameEdge(mask, left, right, gap, spans[top].minY, spans[bottom].maxY, false)
			// Eine belegte Kantenspalte genügt. Die linke Kante der Charakterliste
			// ist eine durchlaufende, halbtransparente Linie über dem bewegten
			// Szenenhintergrund: ihre Helligkeit pendelt um die Goldschwelle
			// (gemessen 44–100 % Abdeckung), die rechte liegt stabil bei 93 %.
			// Ohne die rechte Kante als Beleg bliebe keine geschlossene Zeile übrig;
			// fehlt die linke, liefern die Längslinien den linken Rand.
			if leftEdge < 0 && rightEdge < 0 {
				continue
			}
			frame := image.Rect(left, spans[top].minY, right+1, spans[bottom].maxY+1)
			coverage := 0
			if leftEdge >= 0 && leftEdge < frame.Max.X {
				frame.Min.X, coverage = leftEdge, leftCovered
			}
			if rightEdge >= 0 && rightEdge > frame.Min.X {
				frame.Max.X = rightEdge + 1
				if coverage == 0 || rightCovered < coverage {
					coverage = rightCovered
				}
			}
			if frame.Dx() <= 0 {
				continue
			}
			candidate := characterFrameCandidate{frame: frame, rightHalf: left >= width/2}
			if rows := spans[bottom].maxY - spans[top].minY - 1; rows > 0 {
				candidate.coverage = coverage * 100 / rows
			}
			if characterFrameBeats(candidate, best) {
				best = candidate
			}
		}
	}
	return best.frame, !best.frame.Empty()
}

// characterGoldSpans sammelt zusammenhängende goldene Zeilen mit mindestens
// minLength Pixeln als mögliche horizontale Rahmenlinien. Pro Zeile zählt die
// längste goldene Strecke, damit Szenenlichter (Feuer, Funken) keine
// Scheinlinie über die ganze Bildbreite erzeugen.
func characterGoldSpans(mask characterGoldMask, minLength int) []characterGoldSpan {
	bounds := mask.bounds
	var spans []characterGoldSpan
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		runStart, runEnd := characterLongestGoldRun(mask, y, characterFrameRunGapTolerance)
		if runStart < 0 || runEnd-runStart+1 < minLength {
			continue
		}
		if count := len(spans); count > 0 && spans[count-1].maxY == y-1 {
			spans[count-1].maxY = y
			if runStart < spans[count-1].minX {
				spans[count-1].minX = runStart
			}
			if runEnd > spans[count-1].maxX {
				spans[count-1].maxX = runEnd
			}
			continue
		}
		spans = append(spans, characterGoldSpan{minY: y, maxY: y, minX: runStart, maxX: runEnd})
	}
	return spans
}

// characterLongestGoldRun liefert Anfang und Ende der längsten goldenen Strecke
// einer Bildzeile; Lücken bis tolerance Pixel gelten als zusammenhängend.
func characterLongestGoldRun(mask characterGoldMask, y, tolerance int) (int, int) {
	bounds := mask.bounds
	bestStart, bestEnd, bestLength := -1, -1, 0
	start, gap, last := -1, 0, -1
	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		if mask.at(x, y) {
			if start < 0 {
				start = x
			}
			last = x
			gap = 0
			continue
		}
		if start < 0 {
			continue
		}
		gap++
		if gap > tolerance {
			if last-start+1 > bestLength {
				bestStart, bestEnd, bestLength = start, last, last-start+1
			}
			start, gap = -1, 0
		}
	}
	if start >= 0 && last-start+1 > bestLength {
		bestStart, bestEnd = start, last
	}
	return bestStart, bestEnd
}

// characterFrameEdge sucht die lotrechte Rahmenkante am linken bzw. rechten
// Rand des Linienpaares. Sie liefert die x-Position und die Anzahl goldener
// Zeilen dieser Spalte; ohne Kante -1 und 0. Der Anteil dient der Bewertung
// mehrerer Kandidaten, nicht mehr als alleinige Aufnahmebedingung.
func characterFrameEdge(mask characterGoldMask, left, right, gap, topY, bottomY int, searchLeft bool) (int, int) {
	inner := (right - left) / 3
	if searchLeft {
		for x := left; x <= left+inner; x++ {
			if covered, ok := characterFrameEdgeColumn(mask, x, gap, topY, bottomY); ok {
				return x, covered
			}
		}
		return -1, 0
	}
	for x := right; x >= right-inner; x-- {
		if covered, ok := characterFrameEdgeColumn(mask, x, gap, topY, bottomY); ok {
			return x, covered
		}
	}
	return -1, 0
}

// characterFrameEdgeColumn prüft, ob eine Bildspalte die lotrechte Rahmenkante
// ist: mindestens `characterFrameEdgeTenths` der Zeilen gold zwischen den
// beiden Linien und oberhalb bzw. unterhalb keine fortgesetzte goldene
// Längslinie. Die zweite Bedingung trennt den Auswahlrahmen von durchgehenden
// Zierleisten des Charakterpanels; einzelne goldene Zeilen darüber sind
// zulässig, weil die markierte Zeile direkt unter der goldenen Registerleiste
// liegen kann (oberste Listenzeile). Der zurückgegebene Zähler ist die
// gemessene Kantenabdeckung der Spalte.
func characterFrameEdgeColumn(mask characterGoldMask, x, gap, topY, bottomY int) (int, bool) {
	covered := 0
	for y := topY + 1; y < bottomY; y++ {
		if mask.at(x, y) {
			covered++
		}
	}
	if covered*10 < gap*characterFrameEdgeTenths {
		return covered, false
	}
	window := characterFrameEdgeWindow
	above, below := 0, 0
	for y := topY - window; y < topY; y++ {
		if mask.at(x, y) {
			above++
		}
	}
	for y := bottomY + 1; y <= bottomY+window; y++ {
		if mask.at(x, y) {
			below++
		}
	}
	if above*10 >= window*characterFrameEdgeTenths || below*10 >= window*characterFrameEdgeTenths {
		return covered, false
	}
	return covered, true
}

// characterTextLimit leitet die Helligkeitsschwelle für Text aus dem Bild ab
// (Otsu). Die Charakterauswahl ist eine beleuchtete 3D-Szene: Tageslicht,
// Nachtlicht und Overlays verschieben die Glyphenhelligkeit um rund 40 %,
// ohne die Textstruktur zu verändern. Eine feste Schwelle würde gedimmte
// Zeilen abschneiden und den Vergleich verschieben. Die Untergrenze
// `characterTextLimitFloor` verhindert, dass Otsu in das Helligkeitsplateau des
// dunklen Gesteins kippt und dann jedes Pixel als Text zählt.
func characterTextLimit(img image.Image, frame image.Rectangle) uint32 {
	histogram := make([]int, 256)
	total := 0
	for y := frame.Min.Y; y < frame.Max.Y; y++ {
		for x := frame.Min.X; x < frame.Max.X; x++ {
			histogram[maxChannel(img, x, y)]++
			total++
		}
	}
	if total == 0 {
		return 0
	}
	var sum float64
	for value := 0; value < 256; value++ {
		sum += float64(value) * float64(histogram[value])
	}
	var weightBackground, sumBackground float64
	best, bestVariance := 0, -1.0
	for value := 0; value < 256; value++ {
		weightBackground += float64(histogram[value])
		if weightBackground == 0 {
			continue
		}
		weightForeground := float64(total) - weightBackground
		if weightForeground == 0 {
			break
		}
		sumBackground += float64(value) * float64(histogram[value])
		meanBackground := sumBackground / weightBackground
		meanForeground := (sum - sumBackground) / weightForeground
		variance := weightBackground * weightForeground * (meanBackground - meanForeground) * (meanBackground - meanForeground)
		if variance > bestVariance {
			bestVariance, best = variance, value
		}
	}
	if best < characterTextLimitFloor {
		return characterTextLimitFloor
	}
	return uint32(best)
}

// maxChannel liefert den größten Farbkanal eines Pixels in 8 Bit.
func maxChannel(img image.Image, x, y int) uint8 {
	r, g, b, _ := img.At(x, y).RGBA()
	largest := r
	if g > largest {
		largest = g
	}
	if b > largest {
		largest = b
	}
	return uint8(largest >> 8)
}

// characterTextAt meldet, ob ein Pixel heller als die Textschwelle ist.
func characterTextAt(img image.Image, x, y int, limit uint32) bool {
	return uint32(maxChannel(img, x, y)) >= limit
}

// characterNameBand liefert das Namensband innerhalb des Auswahlrahmens. Eine
// Zeile der Charakterauswahl enthält Titel (gold), Name (weiß) und Stufe+Klasse
// (gold); nur der Name ist die stabile Identität. Deshalb wird nicht die
// oberste Textzeile genommen — Titelzeile und Rahmenlinie lägen sonst im Band —,
// sondern unter allen Textzeilen diejenige mit dem höchsten Anteil nicht-goldener
// Pixel. Stufe, Titel und abweichende Zeilenhöhen bleiben damit ohne Einfluss auf
// den Vergleich.
func characterNameBand(img image.Image, frame image.Rectangle, limit uint32) (image.Rectangle, error) {
	inset := frame.Dy() / 20
	if inset < 3 {
		inset = 3
	}
	inner := image.Rect(frame.Min.X+inset, frame.Min.Y, frame.Max.X-inset, frame.Max.Y)
	if inner.Empty() {
		return image.Rectangle{}, fmt.Errorf("Auswahlrahmen %v hat keinen Innenbereich", frame)
	}
	minimumPixels := inner.Dx() / characterTextPixelDivisor
	if minimumPixels < characterTextPixelFloor {
		minimumPixels = characterTextPixelFloor
	}
	counts := make([]int, inner.Dy())
	for y := 0; y < inner.Dy(); y++ {
		for x := 0; x < inner.Dx(); x++ {
			if characterTextAt(img, inner.Min.X+x, inner.Min.Y+y, limit) {
				counts[y]++
			}
		}
	}
	minimumHeight := inner.Dy() / 8
	grow := minimumPixels / 3
	if grow < 2 {
		grow = 2
	}
	textRow := func(y int) bool {
		return y >= 0 && y < inner.Dy() && characterTextRow(counts[y], minimumPixels, inner.Dx())
	}
	best := image.Rectangle{}
	bestNeutral, bestGold := 0, 0
	start := -1
	for y := 0; y <= inner.Dy(); y++ {
		active := textRow(y)
		if active && start < 0 {
			start = y
		}
		if active || start < 0 {
			continue
		}
		if y-start >= minimumHeight {
			// Schwache Randzeilen (gedimmtes Licht, Antialiasing) gehören zum
			// Band; sonst verschiebt sich der Vergleich um ein bis zwei Zeilen
			// und die Maske passt nicht mehr. Die Ausdehnung bleibt begrenzt und
			// überspringt Rahmenlinien.
			top := start
			for step := 0; step < characterNameGrowthRows && top > 0 && counts[top-1] >= grow && textRow(top-1); step++ {
				top--
			}
			bottom := y
			for step := 0; step < characterNameGrowthRows && bottom < inner.Dy() && counts[bottom] >= grow && textRow(bottom); step++ {
				bottom++
			}
			band := image.Rect(inner.Min.X, inner.Min.Y+top, inner.Max.X, inner.Min.Y+bottom)
			neutral, gold := characterBandColors(img, band, limit)
			if neutral > 0 && (best.Empty() || neutral*(bestNeutral+bestGold) > bestNeutral*(neutral+gold)) {
				best, bestNeutral, bestGold = band, neutral, gold
			}
		}
		start = -1
	}
	if best.Empty() {
		return image.Rectangle{}, fmt.Errorf("Auswahlrahmen %v enthält kein lesbares Namensband", frame)
	}
	return best, nil
}

// characterTextRow meldet, ob eine Bildzeile Text enthält: genug helle Pixel
// für Glyphen, aber deutlich weniger als eine durchgehende Rahmenlinie. Ohne
// diese Obergrenze würde die goldene Rahmenlinie als Textzeile gelten und das
// Namensband nach oben auf die Rahmenkante ausdehnen.
func characterTextRow(count, minimumPixels, width int) bool {
	if count < minimumPixels {
		return false
	}
	return count <= width/characterRowLineDivisor
}

// characterBandColors zählt im Band die hellen Pixel nach Farbe: goldene
// Schrift (Titel, Stufe und Klasse) gegen neutrale Schrift (der Name).
func characterBandColors(img image.Image, band image.Rectangle, limit uint32) (int, int) {
	neutral, gold := 0, 0
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			if !characterTextAt(img, x, y, limit) {
				continue
			}
			r, g, b, _ := img.At(x, y).RGBA()
			if isCharacterGold(uint8(r>>8), uint8(g>>8), uint8(b>>8)) {
				gold++
				continue
			}
			neutral++
		}
	}
	return neutral, gold
}

// errCharacterFrameUnreadable markiert einen Rahmen, dessen Zeile keinen
// lesbaren Namen zeigt. Solch ein Rahmen ist ein Fehltreffer der Suche oder eine
// noch nicht gezeichnete Zeile; er zählt als Nicht-Treffer und nicht als Fehler,
// damit ein einzelner Fehlgriff die Charakterauswahl nicht abbricht.
var errCharacterFrameUnreadable = errors.New("Auswahlrahmen ohne lesbares Namensband")

// characterNameDifference vergleicht das Namensband der markierten Zeile mit
// der gespeicherten Vorlage (0 = gleicher Name, 1 = keine Übereinstimmung).
// Verglichen wird nur die weiße Namensschrift: [characterNameTextBox] schließt
// goldene Rahmenkanten, Titel und Stufe aus, weil deren Helligkeit je nach
// Szenenlicht stark schwankt. Die Vorlage wird über das Höhenverhältnis auf die
// Aufnahme skaliert, sodass Auflösung und UI-Skalierung ohne feste
// Pixelgeometrie tolerierbar bleiben.
func characterNameDifference(capture image.Image, frame image.Rectangle, template image.Image) (float64, error) {
	captureLimit := characterTextLimit(capture, frame)
	captureBand, err := characterNameBand(capture, frame, captureLimit)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errCharacterFrameUnreadable, err)
	}
	templateBounds := template.Bounds()
	templateLimit := characterTextLimit(template, templateBounds)
	templateBand, err := characterNameBand(template, templateBounds, templateLimit)
	if err != nil {
		return 0, err
	}
	templateBox := characterNameTextBox(template, templateBand, templateLimit)
	if templateBox.Empty() {
		return 0, fmt.Errorf("Vorlage %v enthält keine lesbaren Namensglyphen", templateBounds)
	}
	captureBox := characterNameTextBox(capture, captureBand, captureLimit)
	if captureBox.Empty() {
		// Der Rahmen ist markiert, aber ohne Namensglyphen: eine im Aufbau
		// begriffene oder überdeckte Zeile zählt als Nicht-Treffer, nicht als
		// Fehler.
		return 1, nil
	}
	return characterInkDifference(capture, captureBox, captureLimit, template, templateBox, templateLimit), nil
}

// characterNameTextBox liefert das engste Rechteck der hellen, nicht-goldenen
// Pixel eines Bandes, also der weißen Namensschrift. Goldene Pixel (Rahmen,
// Titel, Stufe) bleiben außen vor.
func characterNameTextBox(img image.Image, band image.Rectangle, limit uint32) image.Rectangle {
	minX, minY := band.Max.X, band.Max.Y
	maxX, maxY := band.Min.X, band.Min.Y
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			if !characterTextAt(img, x, y, limit) {
				continue
			}
			r, g, b, _ := img.At(x, y).RGBA()
			if isCharacterGold(uint8(r>>8), uint8(g>>8), uint8(b>>8)) {
				continue
			}
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < minX || maxY < minY {
		return image.Rectangle{}
	}
	return image.Rect(minX, minY, maxX+1, maxY+1)
}

// characterInk überführt die Helligkeit eines Pixels in einen Tintenwert
// 0..1 über der Textschwelle. Antialiasing und gedimmtes Szenenlicht bleiben
// damit graduell erhalten, statt wie bei einer Binärmaske zu kippen.
func characterInk(img image.Image, x, y int, limit uint32) float64 {
	if limit >= 255 {
		return 0
	}
	value := (float64(maxChannel(img, x, y)) - float64(limit)) / float64(255-limit)
	if value <= 0 {
		return 0
	}
	if value >= 1 {
		return 1
	}
	return value
}

// characterInkDifference vergleicht zwei Namensausschnitte pixelweise über
// ihren Tintenwert und liefert die kleinste mittlere absolute Differenz über
// alle Skalierungs- und Verschiebekandidaten. Basis der Skalierung ist das
// Höhenverhältnis der Ausschnitte (beide zeigen dieselbe Schrift, nur in
// anderer Clientgröße); [characterInkScaleMin] bis [characterInkScaleMax] decken
// abweichende Zeilenraster ab. Kandidaten, die Vorlage oder Aufnahme nicht zu
// mindestens [characterInkCoveragePercent] abdecken, werden verworfen — sonst
// gälte ein Teilausschnitt des Namens bereits als Übereinstimmung.
func characterInkDifference(capture image.Image, captureBox image.Rectangle, captureLimit uint32, template image.Image, templateBox image.Rectangle, templateLimit uint32) float64 {
	if captureBox.Empty() || templateBox.Empty() {
		return 1
	}
	baseScale := float64(captureBox.Dy()) / float64(templateBox.Dy())
	if baseScale <= 0 {
		return 1
	}
	coverage := float64(characterInkCoveragePercent) / 100
	best := 1.0
	for factor := characterInkScaleMin; factor <= characterInkScaleMax+characterInkScaleStep/2; factor += characterInkScaleStep {
		scale := baseScale * factor
		for shiftY := -characterNameShiftRadius; shiftY <= characterNameShiftRadius; shiftY++ {
			for shiftX := -characterNameShiftRadius; shiftX <= characterNameShiftRadius; shiftX++ {
				var sum float64
				var compared int
				templateMinX, templateMaxX := templateBox.Max.X, templateBox.Min.X
				templateMinY, templateMaxY := templateBox.Max.Y, templateBox.Min.Y
				for y := 0; y < captureBox.Dy(); y++ {
					templateY := templateBox.Min.Y + int(float64(y)/scale+0.5) + shiftY
					if templateY < templateBox.Min.Y || templateY >= templateBox.Max.Y {
						continue
					}
					for x := 0; x < captureBox.Dx(); x++ {
						templateX := templateBox.Min.X + int(float64(x)/scale+0.5) + shiftX
						if templateX < templateBox.Min.X || templateX >= templateBox.Max.X {
							continue
						}
						if templateX < templateMinX {
							templateMinX = templateX
						}
						if templateX > templateMaxX {
							templateMaxX = templateX
						}
						if templateY < templateMinY {
							templateMinY = templateY
						}
						if templateY > templateMaxY {
							templateMaxY = templateY
						}
						a := characterInk(capture, captureBox.Min.X+x, captureBox.Min.Y+y, captureLimit)
						b := characterInk(template, templateX, templateY, templateLimit)
						sum += absFloat(a - b)
						compared++
					}
				}
				// Beide Richtungen müssen abgedeckt sein: die Aufnahme, damit kein
				// Rest des Namens ungeprüft bleibt, und die Vorlage, damit kein
				// Teilausschnitt als ganzer Name durchgeht.
				if float64(compared) < coverage*float64(captureBox.Dx()*captureBox.Dy()) {
					continue
				}
				coveredX := float64(templateMaxX-templateMinX+1) / float64(templateBox.Dx())
				coveredY := float64(templateMaxY-templateMinY+1) / float64(templateBox.Dy())
				if coveredX < coverage || coveredY < coverage {
					continue
				}
				if difference := sum / float64(compared); difference < best {
					best = difference
				}
			}
		}
	}
	return best
}

// absFloat liefert den Absolutbetrag einer Gleitkommazahl.
func absFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

// matchSelectedCharacterName vergleicht den Namen der golden markierten Zeile
// mit der gespeicherten Vorlage eines Katalog-Charakters. Ein fehlender Rahmen
// ist kein Fehler, sondern eine maximale Differenz: die Zeile ist dann nicht
// markiert oder der Charakterbildschirm ist noch nicht gezeichnet.
func matchSelectedCharacterName(capture image.Image, anchorPath string) (float64, error) {
	difference, _, err := matchSelectedCharacterRow(capture, anchorPath)
	return difference, err
}

// matchSelectedCharacterRow liefert zusätzlich den gefundenen Auswahlrahmen
// (image.Rectangle{} wenn keiner erkannt wurde). Der Rahmen wird für die
// Diagnose gebraucht: ohne ihn ist nicht unterscheidbar, ob der Bildschirm
// keine markierte Zeile zeigt oder ob nur der Namensvergleich scheitert.
func matchSelectedCharacterRow(capture image.Image, anchorPath string) (float64, image.Rectangle, error) {
	frame, ok := characterSelectionFrame(capture)
	if !ok {
		return 1, image.Rectangle{}, nil
	}
	template, err := loadCharacterTemplate(anchorPath)
	if err != nil {
		return 0, frame, err
	}
	difference, err := characterNameDifference(capture, frame, template)
	if errors.Is(err, errCharacterFrameUnreadable) {
		// Ein Rahmen ohne lesbaren Namen ist ein Fehltreffer der Rahmensuche
		// (Szene, Übergang) und damit schlicht nicht der gesuchte Charakter.
		return 1, frame, nil
	}
	if err != nil {
		return 0, frame, fmt.Errorf("%s: %w; bitte den Charakter-Anker neu aufnehmen", anchorPath, err)
	}
	return difference, frame, nil
}

// loadCharacterTemplate liest die gespeicherte Vorlage einer Auswahlzeile.
func loadCharacterTemplate(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Charakter-Vorlage %s öffnen: %w", path, err)
	}
	defer file.Close()
	template, err := png.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("Charakter-Vorlage %s dekodieren: %w", path, err)
	}
	return template, nil
}

// resizeCharacterFrame schneidet den gefundenen Auswahlrahmen aus und skaliert
// ihn auf die Ankergröße des Auflösungsprofils. Die Vorlage bleibt damit
// unabhängig von der Clientgröße ablegbar und prüfbar; der Namensvergleich
// skaliert ohnehin auf die gemessene Bandgröße.
func resizeCharacterFrame(capture image.Image, frame image.Rectangle, size image.Point) *image.RGBA {
	if size.X <= 0 || size.Y <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	target := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
	scaleX := float64(frame.Dx()) / float64(size.X)
	scaleY := float64(frame.Dy()) / float64(size.Y)
	for y := 0; y < size.Y; y++ {
		sourceY := (float64(y)+0.5)*scaleY - 0.5 + float64(frame.Min.Y)
		top := int(sourceY)
		weightY := sourceY - float64(top)
		bottom := top + 1
		if bottom >= frame.Max.Y {
			bottom = frame.Max.Y - 1
		}
		if top < frame.Min.Y {
			top, weightY = frame.Min.Y, 0
		}
		for x := 0; x < size.X; x++ {
			sourceX := (float64(x)+0.5)*scaleX - 0.5 + float64(frame.Min.X)
			left := int(sourceX)
			weightX := sourceX - float64(left)
			right := left + 1
			if right >= frame.Max.X {
				right = frame.Max.X - 1
			}
			if left < frame.Min.X {
				left, weightX = frame.Min.X, 0
			}
			topLeft := color.RGBAModel.Convert(capture.At(left, top)).(color.RGBA)
			topRight := color.RGBAModel.Convert(capture.At(right, top)).(color.RGBA)
			bottomLeft := color.RGBAModel.Convert(capture.At(left, bottom)).(color.RGBA)
			bottomRight := color.RGBAModel.Convert(capture.At(right, bottom)).(color.RGBA)
			mix := func(a, b, c, d uint8) uint8 {
				topValue := float64(a)*(1-weightX) + float64(b)*weightX
				bottomValue := float64(c)*(1-weightX) + float64(d)*weightX
				return uint8(topValue*(1-weightY) + bottomValue*weightY + 0.5)
			}
			target.SetRGBA(x, y, color.RGBA{
				R: mix(topLeft.R, topRight.R, bottomLeft.R, bottomRight.R),
				G: mix(topLeft.G, topRight.G, bottomLeft.G, bottomRight.G),
				B: mix(topLeft.B, topRight.B, bottomLeft.B, bottomRight.B),
				A: mix(topLeft.A, topRight.A, bottomLeft.A, bottomRight.A),
			})
		}
	}
	return target
}

// absInt liefert den Absolutbetrag einer ganzen Zahl.
func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
