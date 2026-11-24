package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestMatchScreenAnchor(t *testing.T) {
	template := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			template.Set(x, y, color.RGBA{R: 40, G: 80, B: 120, A: 255})
		}
	}
	path := filepath.Join(t.TempDir(), "anchor.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if encodeErr := png.Encode(file, template); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	actual := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 1; y < 3; y++ {
		for x := 1; x < 3; x++ {
			actual.Set(x, y, color.RGBA{R: 40, G: 80, B: 120, A: 255})
		}
	}
	difference, err := matchScreenAnchor(actual, screenAnchor{name: "test", path: path, rect: image.Rect(1, 1, 3, 3)})
	if err != nil {
		t.Fatal(err)
	}
	if difference != 0 {
		t.Fatalf("difference = %f, want 0", difference)
	}
}

func TestMatchScreenAnchorRejectsBounds(t *testing.T) {
	_, err := matchScreenAnchor(image.NewRGBA(image.Rect(0, 0, 2, 2)), screenAnchor{name: "test", path: "missing.png", rect: image.Rect(1, 1, 3, 3)})
	if err == nil {
		t.Fatal("expected error")
	}
}

// TestMatchScreenAnchorRegionToleratesDimmedScene deckt die Normierung auf die mittlere
// Helligkeit ab: Die Charakterauswahl liefert je nach Standort des gewählten Charakters
// eine hellere oder dunklere Variante derselben Oberfläche. Eine Nachtvariante mit rund
// 63 % Helligkeit muss innerhalb der Toleranz bleiben.
func TestMatchScreenAnchorRegionToleratesDimmedScene(t *testing.T) {
	pattern := []color.RGBA{
		{R: 210, G: 200, B: 180, A: 255}, {R: 30, G: 30, B: 40, A: 255},
		{R: 30, G: 30, B: 40, A: 255}, {R: 210, G: 200, B: 180, A: 255},
		{R: 30, G: 30, B: 40, A: 255}, {R: 210, G: 200, B: 180, A: 255},
		{R: 210, G: 200, B: 180, A: 255}, {R: 30, G: 30, B: 40, A: 255},
	}
	template := image.NewRGBA(image.Rect(0, 0, 4, 2))
	actual := image.NewRGBA(image.Rect(0, 0, 6, 4))
	for i, value := range pattern {
		template.Set(i%4, i/4, value)
		actual.Set(1+i%4, 1+i/4, color.RGBA{
			R: uint8(float64(value.R) * 0.63),
			G: uint8(float64(value.G) * 0.63),
			B: uint8(float64(value.B) * 0.63),
			A: 255,
		})
	}
	path := filepath.Join(t.TempDir(), "anchor.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if encodeErr := png.Encode(file, template); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	difference, err := matchScreenAnchor(actual, screenAnchor{name: "test", path: path, rect: image.Rect(1, 1, 5, 3)})
	if err != nil {
		t.Fatal(err)
	}
	if difference > screenAnchorMaxMeanDifference {
		t.Fatalf("difference = %f, want <= %f for dimmed but matching scene", difference, screenAnchorMaxMeanDifference)
	}
}

// TestMatchScreenAnchorRegionRejectsMismatchedStructure stellt sicher, dass die
// Helligkeitsnormierung eine sachlich andere Oberfläche nicht durchwinkt: identische
// mittlere Helligkeit bei invertierter Struktur bleibt oberhalb der Toleranz.
func TestMatchScreenAnchorRegionRejectsMismatchedStructure(t *testing.T) {
	bright := color.RGBA{R: 200, G: 200, B: 200, A: 255}
	dark := color.RGBA{R: 40, G: 40, B: 40, A: 255}
	template := image.NewRGBA(image.Rect(0, 0, 2, 2))
	template.Set(0, 0, bright)
	template.Set(1, 0, dark)
	template.Set(0, 1, dark)
	template.Set(1, 1, bright)
	inverted := image.NewRGBA(image.Rect(0, 0, 2, 2))
	inverted.Set(0, 0, dark)
	inverted.Set(1, 0, bright)
	inverted.Set(0, 1, bright)
	inverted.Set(1, 1, dark)
	path := filepath.Join(t.TempDir(), "anchor.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if encodeErr := png.Encode(file, template); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	difference, err := matchScreenAnchor(inverted, screenAnchor{name: "test", path: path, rect: image.Rect(0, 0, 2, 2)})
	if err != nil {
		t.Fatal(err)
	}
	if difference <= screenAnchorMaxMeanDifference {
		t.Fatalf("difference = %f, want > %f for mismatched structure", difference, screenAnchorMaxMeanDifference)
	}
}
