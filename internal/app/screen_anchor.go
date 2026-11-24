package app

import (
	"fmt"
	"image"
	"image/png"
	"os"
)

const screenAnchorMaxMeanDifference = 0.16

type screenAnchor struct {
	name                  string
	path                  string
	rect                  image.Rectangle
	comparisonRegion      image.Rectangle
	maxMeanDifference     float64
	brightThreshold       uint8
	brightShiftRadius     int
	requireSelectedBorder bool
}

func matchScreenAnchor(actual image.Image, anchor screenAnchor) (float64, error) {
	region := anchor.comparisonRegion
	if region.Empty() {
		region = image.Rect(0, 0, anchor.rect.Dx(), anchor.rect.Dy())
	}
	if anchor.brightThreshold > 0 {
		return matchBrightScreenAnchorRegion(actual, anchor, region)
	}
	return matchScreenAnchorRegion(actual, anchor, region)
}

func (a screenAnchor) maximumMeanDifference() float64 {
	if a.maxMeanDifference > 0 {
		return a.maxMeanDifference
	}
	return screenAnchorMaxMeanDifference
}

// matchScreenAnchorRegion vergleicht den erwarteten Ankerausschnitt mit dem tatsächlichen
// Bild als mittlere Differenz der 16-Bit-Kanäle. Vor dem Vergleich wird die mittlere
// Helligkeit des Ausschnitts auf die des Ankers normiert: Die Offline-Charakterauswahl ist
// eine beleuchtete 3D-Szene, deren Lichtstimmung vom gewählten Charakter (Standort bzw.
// Akt) abhängt. Tag- und Nachtvarianten verschieben die Helligkeit der gesamten Oberfläche
// inklusive der Menüplatten um bis zu rund 40 %, ohne die Struktur (Rahmen, Plakette,
// Glyphen) zu verändern. Ungeprüfte Helligkeitsdifferenzen drücken reine Szenenwechsel
// deterministisch über die Toleranz (beobachtet: play=0.1801 bei Grenze 0.16), obwohl der
// Charakterbildschirm eindeutig sichtbar ist. Die Normierung skaliert alle drei Kanäle mit
// demselben Faktor und erhält damit Farbabweichungen als Signal; die
// Zwei-Anker-Entscheidung (Play gegen Schwierigkeitsdialog) bleibt unverändert.
func matchScreenAnchorRegion(actual image.Image, anchor screenAnchor, region image.Rectangle) (float64, error) {
	expected, err := loadScreenAnchor(actual, anchor, region)
	if err != nil {
		return 0, err
	}

	expectedMean, actualMean := anchorRegionMean(expected, actual, anchor.rect, region)
	ratio := 1.0
	if expectedMean >= 1 && actualMean >= 1 {
		ratio = expectedMean / actualMean
	}

	var difference uint64
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			er, eg, eb, _ := expected.At(expected.Bounds().Min.X+x, expected.Bounds().Min.Y+y).RGBA()
			ar, ag, ab, _ := actual.At(anchor.rect.Min.X+x, anchor.rect.Min.Y+y).RGBA()
			difference += channelDifference(er, scaleChannel(ar, ratio)) +
				channelDifference(eg, scaleChannel(ag, ratio)) +
				channelDifference(eb, scaleChannel(ab, ratio))
		}
	}
	channels := uint64(region.Dx() * region.Dy() * 3)
	return float64(difference) / float64(channels*0xffff), nil
}

// anchorRegionMean liefert die mittleren Kanalwerte (0 bis 0xffff) der Vergleichsregion
// im erwarteten und im tatsächlichen Bild als Basis der Helligkeitsnormierung.
func anchorRegionMean(expected image.Image, actual image.Image, actualRect image.Rectangle, region image.Rectangle) (float64, float64) {
	var expectedSum, actualSum float64
	pixels := float64(region.Dx() * region.Dy())
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			er, eg, eb, _ := expected.At(expected.Bounds().Min.X+x, expected.Bounds().Min.Y+y).RGBA()
			ar, ag, ab, _ := actual.At(actualRect.Min.X+x, actualRect.Min.Y+y).RGBA()
			expectedSum += float64(er + eg + eb)
			actualSum += float64(ar + ag + ab)
		}
	}
	return expectedSum / pixels / 3, actualSum / pixels / 3
}

// scaleChannel skaliert einen 16-Bit-Kanalwert linear und klemmt am Wertebereich.
func scaleChannel(value uint32, ratio float64) uint32 {
	if ratio == 1 {
		return value
	}
	scaled := float64(value) * ratio
	if scaled >= float64(0xffff) {
		return 0xffff
	}
	if scaled <= 0 {
		return 0
	}
	return uint32(scaled)
}

func matchBrightScreenAnchorRegion(actual image.Image, anchor screenAnchor, region image.Rectangle) (float64, error) {
	expected, err := loadScreenAnchor(actual, anchor, region)
	if err != nil {
		return 0, err
	}
	threshold := uint32(anchor.brightThreshold) * 0x101
	bestDifference := 1.0
	found := false
	for shiftY := -anchor.brightShiftRadius; shiftY <= anchor.brightShiftRadius; shiftY++ {
		for shiftX := -anchor.brightShiftRadius; shiftX <= anchor.brightShiftRadius; shiftX++ {
			var intersection, union uint64
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					er, eg, eb, _ := expected.At(expected.Bounds().Min.X+x, expected.Bounds().Min.Y+y).RGBA()
					ar, ag, ab, _ := actual.At(anchor.rect.Min.X+x+shiftX, anchor.rect.Min.Y+y+shiftY).RGBA()
					expectedBright := er >= threshold || eg >= threshold || eb >= threshold
					actualBright := ar >= threshold || ag >= threshold || ab >= threshold
					if expectedBright && actualBright {
						intersection++
					}
					if expectedBright || actualBright {
						union++
					}
				}
			}
			if union == 0 {
				continue
			}
			found = true
			difference := 1 - float64(intersection)/float64(union)
			if difference < bestDifference {
				bestDifference = difference
			}
		}
	}
	if !found {
		return 0, fmt.Errorf("%s screen anchor comparison region contains no bright identity pixels", anchor.name)
	}
	return bestDifference, nil
}

func loadScreenAnchor(actual image.Image, anchor screenAnchor, region image.Rectangle) (image.Image, error) {
	file, err := os.Open(anchor.path)
	if err != nil {
		return nil, fmt.Errorf("open %s screen anchor: %w", anchor.name, err)
	}
	defer file.Close()
	expected, err := png.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("decode %s screen anchor: %w", anchor.name, err)
	}
	if anchor.rect.Empty() || !anchor.rect.In(actual.Bounds()) {
		return nil, fmt.Errorf("%s screen anchor rectangle %v outside capture %v", anchor.name, anchor.rect, actual.Bounds())
	}
	if expected.Bounds().Dx() != anchor.rect.Dx() || expected.Bounds().Dy() != anchor.rect.Dy() {
		return nil, fmt.Errorf("%s screen anchor size %v does not match rectangle %v", anchor.name, expected.Bounds().Size(), anchor.rect.Size())
	}
	localBounds := image.Rect(0, 0, anchor.rect.Dx(), anchor.rect.Dy())
	if region.Empty() || !region.In(localBounds) {
		return nil, fmt.Errorf("%s screen anchor comparison region %v outside anchor %v", anchor.name, region, localBounds)
	}
	return expected, nil
}

func channelDifference(a, b uint32) uint64 {
	if a >= b {
		return uint64(a - b)
	}
	return uint64(b - a)
}
