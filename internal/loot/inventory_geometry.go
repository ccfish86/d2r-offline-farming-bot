package loot

import (
	"errors"
	"fmt"
	"image"
	"sort"
	"strings"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
)

// errInventoryCellOutsideClient meldet einen Zellmittelpunkt außerhalb des live
// gemessenen Clients. Die Executor senden in diesem Fall keine Eingabe.
var errInventoryCellOutsideClient = errors.New("inventory cell center is outside the client")

// InventoryColumns ist die feste Spaltenzahl des persönlichen D2R-Inventars.
// Big-Inventory-Mods erweitern ausschließlich die Zeilen.
const InventoryColumns = 10

// Terminale Gründe einer Inventarzellen-Aktion, die vor jedem Input greifen.
const (
	// ReasonUnsupportedResolution meldet eine nicht unterstützte Client-Größe.
	ReasonUnsupportedResolution = "unsupported_resolution"
	// ReasonInventoryGeometryUnavailable meldet eine fehlende Kalibrierung für
	// die live gemessene Client-Größe.
	ReasonInventoryGeometryUnavailable = "inventory_geometry_unavailable"
	// ReasonInventoryGeometryOutsideClient meldet eine Kalibrierung, deren
	// Zellmittelpunkt außerhalb des Clients läge. Ohne diese Prüfung würde der
	// Klick vom Input-Layer auf den Fensterrand geklemmt und träfe eine
	// fremde Fläche.
	ReasonInventoryGeometryOutsideClient = "inventory_geometry_outside_client"
)

// InventoryGeometry beschreibt Ursprung und Zellgröße des persönlichen
// Inventars für genau eine Client-Auflösung. Die Werte sind rohe Client-Pixel
// und werden bewusst nie skaliert.
type InventoryGeometry struct {
	Left  int
	Top   int
	CellW int
	CellH int
}

// InventoryGeometrySet bindet Inventargeometrien an exakte Client-Größen.
// Eine Auflösung ohne Eintrag ist nicht kalibriert und wird fail-closed
// abgelehnt, statt eine fremde Kalibrierung zu verwenden.
type InventoryGeometrySet map[image.Point]InventoryGeometry

// ResolvedInventoryGeometry ist eine für das aktuelle Fenster aufgelöste
// Geometrie samt der Fensterdaten, gegen die sie geprüft wurde.
type ResolvedInventoryGeometry struct {
	Geometry InventoryGeometry
	Window   input.WindowInfo
}

// Validate lehnt Geometrien ab, die nie einen sicheren Zellklick ergeben.
func (s InventoryGeometrySet) Validate() error {
	if len(s) == 0 {
		return fmt.Errorf("inventory geometry set must not be empty")
	}
	for size, geometry := range s {
		if !screen.IsSupported(size.X, size.Y) {
			return fmt.Errorf("inventory geometry for %dx%d is not a supported client size", size.X, size.Y)
		}
		if geometry.Left < 0 || geometry.Top < 0 || geometry.CellW <= 0 || geometry.CellH <= 0 {
			return fmt.Errorf("inventory geometry for %dx%d is invalid", size.X, size.Y)
		}
		if geometry.Left+InventoryColumns*geometry.CellW > size.X {
			return fmt.Errorf("inventory geometry for %dx%d exceeds the client width", size.X, size.Y)
		}
	}
	return nil
}

// Resolve liefert die Geometrie für genau diese Client-Größe.
func (s InventoryGeometrySet) Resolve(win input.WindowInfo) (InventoryGeometry, bool) {
	geometry, ok := s[image.Pt(win.ClientWidth, win.ClientHeight)]
	return geometry, ok
}

// ResolveForWindow prüft Auflösung und Kalibrierung in einem Schritt und
// meldet den terminalen Grund, bevor ein Executor Eingaben sendet.
func (s InventoryGeometrySet) ResolveForWindow(win input.WindowInfo, bound bool) (ResolvedInventoryGeometry, string) {
	if !bound || !screen.IsSupported(win.ClientWidth, win.ClientHeight) {
		return ResolvedInventoryGeometry{}, ReasonUnsupportedResolution
	}
	geometry, ok := s.Resolve(win)
	if !ok {
		return ResolvedInventoryGeometry{}, ReasonInventoryGeometryUnavailable
	}
	return ResolvedInventoryGeometry{Geometry: geometry, Window: win}, ""
}

// Keys liefert die konfigurierten Auflösungen sortiert für Diagnoselogs.
func (s InventoryGeometrySet) Keys() []string {
	keys := make([]string, 0, len(s))
	for size := range s {
		keys = append(keys, fmt.Sprintf("%dx%d", size.X, size.Y))
	}
	sort.Strings(keys)
	return keys
}

// CellCenter liefert den Client-Pixel-Mittelpunkt einer Inventarzelle.
func (g InventoryGeometry) CellCenter(gridX, gridY int) (int, int) {
	return g.Left + gridX*g.CellW + g.CellW/2, g.Top + gridY*g.CellH + g.CellH/2
}

// Fits meldet, ob das vollständige cols×rows-Raster im Client liegt.
func (g InventoryGeometry) Fits(win input.WindowInfo, cols, rows int) bool {
	if cols <= 0 || rows <= 0 {
		return false
	}
	return g.Left >= 0 && g.Top >= 0 && g.CellW > 0 && g.CellH > 0 &&
		g.Left+cols*g.CellW <= win.ClientWidth && g.Top+rows*g.CellH <= win.ClientHeight
}

// CellInside meldet, ob der Mittelpunkt einer Zelle im Client liegt.
func (g InventoryGeometry) CellInside(win input.WindowInfo, gridX, gridY int) bool {
	x, y := g.CellCenter(gridX, gridY)
	return x >= 0 && y >= 0 && x < win.ClientWidth && y < win.ClientHeight
}

// geometryKeysText fasst die konfigurierten Auflösungen für Logzeilen zusammen.
func geometryKeysText(keys []string) string {
	if len(keys) == 0 {
		return "none"
	}
	return strings.Join(keys, ",")
}
