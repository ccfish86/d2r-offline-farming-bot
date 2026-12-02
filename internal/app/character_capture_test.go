package app

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
)

func TestWriteCharacterAnchorPNGIsAtomicAndDimensionBound(t *testing.T) {
	anchorSize := screen.Profile720().Menu.CharacterAnchorSize
	path := filepath.Join(t.TempDir(), "ui", "characters", "mrbones-selected.png")
	if err := writeCharacterAnchorPNG(path, image.NewRGBA(image.Rect(0, 0, anchorSize.X, anchorSize.Y)), anchorSize); err != nil {
		t.Fatal(err)
	}
	if !validPNGSize(path, phase16CharacterAnchorSize) {
		t.Fatal("published PNG is invalid")
	}
	if err := writeCharacterAnchorPNG(path, image.NewRGBA(image.Rect(0, 0, anchorSize.X-1, anchorSize.Y)), anchorSize); err == nil {
		t.Fatal("wrong crop size was accepted")
	}
	if !validPNGSize(path, phase16CharacterAnchorSize) {
		t.Fatal("invalid replacement changed the valid PNG")
	}
}

func TestResizeCharacterFrameMatchesAnchorSize(t *testing.T) {
	anchorSize := screen.Profile720().Menu.CharacterAnchorSize
	source := solidCapture(1280, 720, color.RGBA{R: 35, G: 31, B: 31, A: 255})
	crop := resizeCharacterFrame(source, image.Rect(500, 100, 804, 192), anchorSize)
	if crop.Bounds() != image.Rect(0, 0, anchorSize.X, anchorSize.Y) {
		t.Fatalf("crop bounds=%v, want %dx%d", crop.Bounds(), anchorSize.X, anchorSize.Y)
	}
}
