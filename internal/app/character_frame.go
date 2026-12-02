package app

import (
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
	// characterNameMaxDifference ist die Grenze der Maskendifferenz des
	// Namensbandes. Gemessen: gleicher Charakter 0,00–0,32 (neu aufgenommen,
	// abgedunkeltes Overlay, 1,5× herunterskaliert), andere Zeile 0,71–0,93.
	characterNameMaxDifference = 0.45
	// characterNameShiftRadius gleicht Restverschiebungen des Textes aus.
	characterNameShiftRadius = 4
	// characterTextLimitFloor ist die Untergrenze der Textschwelle. Der
	// Zeileninnenraum ist dunkles Gestein; Otsu kann in dessen Helligkeitsplateau
	// kippen und dann jedes Pixel als Text zählen. Gemessen an echten
	// Charakterauswahl-Screenshots liegen die Glyphen deutlich über 70.
	characterTextLimitFloor = 70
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

// characterSelectionFrame sucht den goldenen Auswahlrahmen der Offline-
// Charakterauswahl. Die Suche arbeitet ausschließlich auf dem Bild selbst:
// obere und untere Rahmenlinie bilden ein Linienpaar mit passendem Abstand,
// gleicher Breite und zwei lotrechten Kanten, die ober- und unterhalb des
// Rahmens enden. Dadurch bleiben Auflösung, Fensterskalierung und UI-Mods
// ohne Bedeutung — anders als ein festes Zeilenraster, das nur für die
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
	best := image.Rectangle{}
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
			leftEdge := characterFrameEdge(mask, left, right, gap, spans[top].minY, spans[bottom].maxY, true)
			rightEdge := characterFrameEdge(mask, left, right, gap, spans[top].minY, spans[bottom].maxY, false)
			if leftEdge < 0 || rightEdge <= leftEdge {
				continue
			}
			frame := image.Rect(leftEdge, spans[top].minY, rightEdge+1, spans[bottom].maxY+1)
			if frame.Dx()*frame.Dy() > best.Dx()*best.Dy() {
				best = frame
			}
		}
	}
	return best, !best.Empty()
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
// Rand des Linienpaares und gibt ihre x-Position zurück, sonst -1.
func characterFrameEdge(mask characterGoldMask, left, right, gap, topY, bottomY int, searchLeft bool) int {
	inner := (right - left) / 3
	if searchLeft {
		for x := left; x <= left+inner; x++ {
			if characterFrameEdgeColumn(mask, x, gap, topY, bottomY) {
				return x
			}
		}
		return -1
	}
	for x := right; x >= right-inner; x-- {
		if characterFrameEdgeColumn(mask, x, gap, topY, bottomY) {
			return x
		}
	}
	return -1
}

// characterFrameEdgeColumn prüft, ob eine Bildspalte die lotrechte Rahmenkante
// ist: fast durchgehend gold zwischen den beiden Linien und ohne Gold direkt
// oberhalb und unterhalb. Die zweite Bedingung trennt den Auswahlrahmen vom
// bloßen Hover-Effekt (nur obere und untere Linie) sowie von den durchgehenden
// Zierleisten des Charakterpanels.
func characterFrameEdgeColumn(mask characterGoldMask, x, gap, topY, bottomY int) bool {
	covered := 0
	for y := topY + 1; y < bottomY; y++ {
		if mask.at(x, y) {
			covered++
		}
	}
	if covered*10 < gap*characterFrameEdgeTenths {
		return false
	}
	window := gap / 2
	if window < 3 {
		window = 3
	}
	for y := topY - window; y < topY; y++ {
		if mask.at(x, y) {
			return false
		}
	}
	for y := bottomY + 1; y <= bottomY+window; y++ {
		if mask.at(x, y) {
			return false
		}
	}
	return true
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

// characterNameBand liefert das oberste Textband innerhalb des Auswahlrahmens.
// Eine Zeile der Charakterauswahl enthält Name, Klasse und Stufe; nur der Name
// ist die stabile Identität, Stufe und Titel ändern sich im Spielverlauf.
// Deshalb wird das Band strukturell aus dem Bild bestimmt statt über feste
// Pixelkoordinaten.
func characterNameBand(img image.Image, frame image.Rectangle, limit uint32) (image.Rectangle, error) {
	inset := frame.Dy() / 20
	if inset < 3 {
		inset = 3
	}
	inner := image.Rect(frame.Min.X+inset, frame.Min.Y, frame.Max.X-inset, frame.Max.Y)
	if inner.Empty() {
		return image.Rectangle{}, fmt.Errorf("Auswahlrahmen %v hat keinen Innenbereich", frame)
	}
	minimumPixels := inner.Dx() / 30
	if minimumPixels < 4 {
		minimumPixels = 4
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
	start := -1
	for y := 0; y <= inner.Dy(); y++ {
		active := y < inner.Dy() && counts[y] >= minimumPixels
		if active && start < 0 {
			start = y
		}
		if active || start < 0 {
			continue
		}
		if y-start >= minimumHeight {
			// Schwache Randzeilen (gedimmtes Licht, Antialiasing) gehören zum
			// Band; sonst verschiebt sich der Vergleich um ein bis zwei Zeilen
			// und die Maske passt nicht mehr.
			top := start
			for top > 0 && counts[top-1] >= grow {
				top--
			}
			bottom := y
			for bottom < inner.Dy() && counts[bottom] >= grow {
				bottom++
			}
			return image.Rect(inner.Min.X, inner.Min.Y+top, inner.Max.X, inner.Min.Y+bottom), nil
		}
		start = -1
	}
	return image.Rectangle{}, fmt.Errorf("Auswahlrahmen %v enthält kein lesbares Namensband", frame)
}

// characterNameDifference vergleicht das Namensband der markierten Zeile mit
// der gespeicherten Vorlage und liefert die Differenz der Helligkeitsmasken
// (0 = gleich, 1 = keine Übereinstimmung). Beide Bänder werden strukturell
// bestimmt und die Vorlage auf die gemessene Bandgröße skaliert; damit sind
// Auflösung, UI-Skalierung und abweichende Ausschnittränder ohne feste
// Pixelgeometrie tolerierbar.
func characterNameDifference(capture image.Image, frame image.Rectangle, template image.Image) (float64, error) {
	captureLimit := characterTextLimit(capture, frame)
	captureBand, err := characterNameBand(capture, frame, captureLimit)
	if err != nil {
		return 0, err
	}
	templateBounds := template.Bounds()
	templateLimit := characterTextLimit(template, templateBounds)
	templateBand, err := characterNameBand(template, templateBounds, templateLimit)
	if err != nil {
		return 0, err
	}
	scaleX := float64(captureBand.Dx()) / float64(templateBand.Dx())
	scaleY := float64(captureBand.Dy()) / float64(templateBand.Dy())
	best := 1.0
	for shiftY := -characterNameShiftRadius; shiftY <= characterNameShiftRadius; shiftY++ {
		for shiftX := -characterNameShiftRadius; shiftX <= characterNameShiftRadius; shiftX++ {
			var intersection, union uint64
			for y := 0; y < captureBand.Dy(); y++ {
				templateY := templateBand.Min.Y + int(float64(y)/scaleY+0.5)
				if templateY >= templateBand.Max.Y {
					continue
				}
				captureY := captureBand.Min.Y + y + shiftY
				for x := 0; x < captureBand.Dx(); x++ {
					templateX := templateBand.Min.X + int(float64(x)/scaleX+0.5)
					if templateX >= templateBand.Max.X {
						continue
					}
					expected := characterTextAt(template, templateX, templateY, templateLimit)
					actual := characterTextAt(capture, captureBand.Min.X+x+shiftX, captureY, captureLimit)
					if expected && actual {
						intersection++
					}
					if expected || actual {
						union++
					}
				}
			}
			if union == 0 {
				continue
			}
			if difference := 1 - float64(intersection)/float64(union); difference < best {
				best = difference
			}
		}
	}
	return best, nil
}

// matchSelectedCharacterName vergleicht den Namen der golden markierten Zeile
// mit der gespeicherten Vorlage eines Katalog-Charakters. Ein fehlender Rahmen
// ist kein Fehler, sondern eine maximale Differenz: die Zeile ist dann nicht
// markiert oder der Charakterbildschirm ist noch nicht gezeichnet.
func matchSelectedCharacterName(capture image.Image, anchorPath string) (float64, error) {
	frame, ok := characterSelectionFrame(capture)
	if !ok {
		return 1, nil
	}
	template, err := loadCharacterTemplate(anchorPath)
	if err != nil {
		return 0, err
	}
	difference, err := characterNameDifference(capture, frame, template)
	if err != nil {
		return 0, fmt.Errorf("%s: %w; bitte den Charakter-Anker neu aufnehmen", anchorPath, err)
	}
	return difference, nil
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
