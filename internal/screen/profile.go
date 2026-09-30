// Package screen zentralisiert die fest verdrahteten Client-Koordinaten,
// Ankerechtecke und Geometrien, die previously als 1280×720-Konstanten über
// mehrere Pakete verstreut waren. Es löst zur Laufzeit das tatsächliche
// Client-Fenster auf ein unterstütztes Profil (720p oder 1080p) auf, damit
// Menü-, Town-, Stash- und Waypoint-Klicks sowie UI-Anker zur Auflösung des
// Fensters passen.
//
// Die 720p-Werte sind wörtlich die historischen Konstanten (keine Regression).
// Die 1080p-Werte sind aus 720p mit Faktor 1,5 abgeleitete Ausgangswerte und
// müssen live am 1080p-Client kalibriert werden; D2R skaliert die UI nicht
// streng linear. Projection (tile_width/tile_height) bleibt konfigurierbar
// (pathing.projection) und ist bewusst nicht Teil dieses Profils; der
// RelativeProjector skaliert die isometrische Kachelgröße jedoch linear mit der
// echten Client-Breite (Faktor = Breite / 1280), damit tile_width/tile_height auf
// dem 720p-Referenzwert verbleiben und die Projektierung auflösungsunabhängig wird.
package screen

import (
	"fmt"
	"image"
	"math"
)

// Supported-Fenstergrößen. Resolve akzeptiert ausschließlich diese exakten Größen.
var (
	Size720  = image.Pt(1280, 720)
	Size1080 = image.Pt(1920, 1080)
)

// Menu fasst die Offline-Menü-Klickpunkte und Anker-Rechtecke zusammen.
// Alle Koordinaten sind client-relativ in Pixeln.
type Menu struct {
	PlayButton     image.Point    // Play-Schaltfläche auf dem Charakterbildschirm.
	ExitButton     image.Point    // Save-and-Exit-Punkt im InGame-Menü.
	Difficulty     [3]image.Point // [normal, nightmare, hell].
	PlayAnchorRect image.Rectangle
	DiaglogRect    image.Rectangle // Schwierigkeitsdialog-Anker.
	// Charakter-Auswahl-Anker (210×60 in 720p) und Zeilenraster.
	CharacterAnchorRect  image.Rectangle
	CharacterAnchorSize  image.Point
	CharacterRowStride   int
	CharacterNameRegion  image.Rectangle // Vergleichsregion innerhalb des geernteten Ankers.
	CharacterVisibleRows int
	CharacterBorderWidth int
	CharacterBorderRatio int
}

// Town hält die festen Town-Klickpunkte (Konfiguration gedeckte Raster ausgenommen).
type Town struct {
	CharsiRepairAll image.Point
}

// Waypoint beschreibt das starre Raster des Wegpunkt-Menüs.
type Waypoint struct {
	TabY      int
	ActTabX   [6]int // Index 1..5 nach Akt; Index 0 ungenutzt.
	RowX      int
	RowBase   int
	RowStride int
	RowOffset int
}

// Profile ist ein aufgelöstes Auflösungsprofil.
type Profile struct {
	Size            image.Point
	Scale           float64
	TemplatesSubdir string // "ui" bzw. "ui-1080" unterhalb des Config-Verzeichnisses.
	Menu            Menu
	Town            Town
	Waypoint        Waypoint
}

// profile720 sind die historischen, exakten 1280×720-Konstanten.
var profile720 = Profile{
	Size:            Size720,
	Scale:           1.0,
	TemplatesSubdir: "ui",
	Menu: Menu{
		PlayButton:     image.Pt(640, 648),
		ExitButton:     image.Pt(640, 327),
		Difficulty:     [3]image.Point{{640, 311}, {640, 355}, {640, 403}},
		PlayAnchorRect: image.Rect(538, 624, 741, 671),
		DiaglogRect:    image.Rect(550, 245, 730, 420),

		CharacterAnchorRect:  image.Rect(1035, 48, 1245, 108),
		CharacterAnchorSize:  image.Pt(210, 60),
		CharacterRowStride:   60,
		CharacterNameRegion:  image.Rect(4, 17, 154, 36),
		CharacterVisibleRows: 9,
		CharacterBorderWidth: 4,
		CharacterBorderRatio: 3,
	},
	Town: Town{
		CharsiRepairAll: image.Pt(390, 510),
	},
	Waypoint: Waypoint{
		TabY:      148,
		ActTabX:   [6]int{0, 159, 216, 273, 330, 387},
		RowX:      200,
		RowBase:   158,
		RowStride: 41,
		RowOffset: 20,
	},
}

// profile1080 leitet aus 720p mit Faktor 1,5 ab. Rounding: math.Round (halb aufwärts).
var profile1080 = scaleProfile(profile720, 1.5, Size1080, "ui-1080")

var supported = []Profile{profile720, profile1080}

// Supported liefert die kopierten unterstützten Profile in stabiler Reihenfolge.
func Supported() []Profile {
	out := make([]Profile, len(supported))
	copy(out, supported)
	return out
}

// Profile720 liefert das exakte historische 1280×720-Profil.
func Profile720() Profile { return profile720 }

// Profile1080 liefert das aus 720p mit 1,5× abgeleitete 1920×1080-Profil.
func Profile1080() Profile { return profile1080 }

// Resolve ordnet eine tatsächliche Client-Größe exakt einem unterstützten Profil zu.
// Unbekannte Größen geben einen Fehler zurück, der beide unterstützten Größen auflistet.
func Resolve(width, height int) (Profile, error) {
	size := image.Pt(width, height)
	for _, p := range supported {
		if p.Size == size {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("unsupported resolution %dx%d; supported: %s", width, height, supportedList())
}

// IsSupported meldet, ob die Client-Größe einem unterstützten Profil entspricht.
func IsSupported(width, height int) bool {
	_, err := Resolve(width, height)
	return err == nil
}

func supportedList() string {
	s := ""
	for i, p := range supported {
		if i > 0 {
			s += ", "
		}
		s += fmt.Sprintf("%dx%d", p.Size.X, p.Size.Y)
	}
	return s
}

// SupportedSizeList gibt die unterstützten Client-Größen als menschenlesbare Liste zurück.
func SupportedSizeList() string { return supportedList() }

// MatchesCharacterAnchorSize meldet, ob p der Charakter-Ankergröße eines
// unterstützten Profils entspricht. Katalog- und Capture-Prüfungen akzeptieren
// dadurch sowohl das 720p- (210×60) als auch das 1080p-Ankerformat.
func MatchesCharacterAnchorSize(p image.Point) bool {
	for _, prof := range supported {
		if prof.Menu.CharacterAnchorSize == p {
			return true
		}
	}
	return false
}

// DifficultyPoint gibt den Klickpunkt für eine Schwierigkeit (0=normal,1=nightmare,2=hell).
func (p Profile) DifficultyPoint(index int) (image.Point, bool) {
	if index < 0 || index >= len(p.Menu.Difficulty) {
		return image.Point{}, false
	}
	return p.Menu.Difficulty[index], true
}

// CharacterRowRect gibt den Anker-Rechteck für die sichtbare Auswahlzeile row (0-basiert).
func (p Profile) CharacterRowRect(row int) image.Rectangle {
	offsetY := row * p.Menu.CharacterRowStride
	return p.Menu.CharacterAnchorRect.Add(image.Pt(0, offsetY))
}

// WaypointTabX gibt die Tab-X für einen Akt (1..5).
func (p Profile) WaypointTabX(act int) int {
	if act < 1 || act >= len(p.Waypoint.ActTabX) {
		return p.Waypoint.ActTabX[1]
	}
	return p.Waypoint.ActTabX[act]
}

// WaypointRowY berechnet die Zeilen-Y für einen Akt-Zeilenindex (1-basiert).
func (p Profile) WaypointRowY(row int) int {
	return p.Waypoint.RowBase + (row-1)*p.Waypoint.RowStride + p.Waypoint.RowOffset
}

func scaleProfile(base Profile, s float64, size image.Point, subdir string) Profile {
	sc := func(v int) int { return int(math.Round(float64(v) * s)) }
	pt := func(p image.Point) image.Point { return image.Pt(sc(p.X), sc(p.Y)) }
	rc := func(r image.Rectangle) image.Rectangle {
		return image.Rect(sc(r.Min.X), sc(r.Min.Y), sc(r.Max.X), sc(r.Max.Y))
	}
	var difficulty [3]image.Point
	for i, d := range base.Menu.Difficulty {
		difficulty[i] = pt(d)
	}
	var actTabX [6]int
	for i, x := range base.Waypoint.ActTabX {
		actTabX[i] = sc(x)
	}
	return Profile{
		Size:            size,
		Scale:           s,
		TemplatesSubdir: subdir,
		Menu: Menu{
			PlayButton:     pt(base.Menu.PlayButton),
			ExitButton:     pt(base.Menu.ExitButton),
			Difficulty:     difficulty,
			PlayAnchorRect: rc(base.Menu.PlayAnchorRect),
			DiaglogRect:    rc(base.Menu.DiaglogRect),

			CharacterAnchorRect:  rc(base.Menu.CharacterAnchorRect),
			CharacterAnchorSize:  pt(base.Menu.CharacterAnchorSize),
			CharacterRowStride:   sc(base.Menu.CharacterRowStride),
			CharacterNameRegion:  rc(base.Menu.CharacterNameRegion),
			CharacterVisibleRows: base.Menu.CharacterVisibleRows,
			CharacterBorderWidth: sc(base.Menu.CharacterBorderWidth),
			CharacterBorderRatio: base.Menu.CharacterBorderRatio,
		},
		Town: Town{
			CharsiRepairAll: pt(base.Town.CharsiRepairAll),
		},
		Waypoint: Waypoint{
			TabY:      sc(base.Waypoint.TabY),
			ActTabX:   actTabX,
			RowX:      sc(base.Waypoint.RowX),
			RowBase:   sc(base.Waypoint.RowBase),
			RowStride: sc(base.Waypoint.RowStride),
			RowOffset: sc(base.Waypoint.RowOffset),
		},
	}
}
