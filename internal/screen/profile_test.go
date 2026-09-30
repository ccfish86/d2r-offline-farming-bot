package screen

import (
	"image"
	"testing"
)

func TestResolve720ReturnsExactHistoricalValues(t *testing.T) {
	p, err := Resolve(1280, 720)
	if err != nil {
		t.Fatal(err)
	}
	if p.Scale != 1.0 || p.TemplatesSubdir != "ui" {
		t.Fatalf("scale=%v subdir=%q", p.Scale, p.TemplatesSubdir)
	}
	if got, want := p.Menu.PlayButton, image.Pt(640, 648); got != want {
		t.Fatalf("play=%v want %v", got, want)
	}
	if got, want := p.Menu.ExitButton, image.Pt(640, 327); got != want {
		t.Fatalf("exit=%v want %v", got, want)
	}
	wantDiff := [3]image.Point{{640, 311}, {640, 355}, {640, 403}}
	if p.Menu.Difficulty != wantDiff {
		t.Fatalf("difficulty=%v want %v", p.Menu.Difficulty, wantDiff)
	}
	if got, want := p.Menu.PlayAnchorRect, image.Rect(538, 624, 741, 671); got != want {
		t.Fatalf("playAnchor=%v want %v", got, want)
	}
	if got, want := p.Menu.CharacterAnchorRect, image.Rect(1035, 48, 1245, 108); got != want {
		t.Fatalf("charAnchor=%v want %v", got, want)
	}
	if got, want := p.Menu.CharacterAnchorSize, image.Pt(210, 60); got != want {
		t.Fatalf("charSize=%v want %v", got, want)
	}
	if got, want := p.Menu.CharacterRowStride, 60; p.Menu.CharacterRowStride != want {
		t.Fatalf("stride=%d want %d (got-check %d)", got, want, p.Menu.CharacterRowStride)
	}
	if got, want := p.Town.CharsiRepairAll, image.Pt(390, 510); got != want {
		t.Fatalf("charsi=%v want %v", got, want)
	}
	if got, want := p.Waypoint.ActTabX, ([6]int{0, 159, 216, 273, 330, 387}); got != want {
		t.Fatalf("actTabX=%v want %v", got, want)
	}
	if got, want := p.WaypointTabX(3), 273; got != want {
		t.Fatalf("tabX(3)=%d want %d", got, want)
	}
	// RowY(row) must reproduce the historical 158 + (row-1)*41 + 20.
	for row := 1; row <= 9; row++ {
		want := 158 + (row-1)*41 + 20
		if got := p.WaypointRowY(row); got != want {
			t.Fatalf("rowY(%d)=%d want %d", row, got, want)
		}
	}
}

func TestResolve1080IsDerivedByScale(t *testing.T) {
	p, err := Resolve(1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if p.Scale != 1.5 || p.TemplatesSubdir != "ui-1080" {
		t.Fatalf("scale=%v subdir=%q", p.Scale, p.TemplatesSubdir)
	}
	if got, want := p.Menu.PlayButton, image.Pt(960, 972); got != want {
		t.Fatalf("play=%v want %v", got, want)
	}
	if got, want := p.Menu.Difficulty[0], image.Pt(960, 467); got != want {
		t.Fatalf("diff normal=%v want %v", got, want)
	}
	if got, want := p.Menu.PlayAnchorRect, image.Rect(807, 936, 1112, 1007); got != want {
		t.Fatalf("playAnchor=%v want %v", got, want)
	}
	if got, want := p.Menu.CharacterAnchorRect, image.Rect(1553, 72, 1868, 162); got != want {
		t.Fatalf("charAnchor=%v want %v", got, want)
	}
	if got, want := p.Menu.CharacterAnchorSize, image.Pt(315, 90); got != want {
		t.Fatalf("charSize=%v want %v", got, want)
	}
	if got, want := p.Town.CharsiRepairAll, image.Pt(585, 765); got != want {
		t.Fatalf("charsi=%v want %v", got, want)
	}
}

func TestCharacterRowRectFollowsStride(t *testing.T) {
	p720, _ := Resolve(1280, 720)
	if got, want := p720.CharacterRowRect(0), p720.Menu.CharacterAnchorRect; got != want {
		t.Fatalf("row0=%v want %v", got, want)
	}
	if got, want := p720.CharacterRowRect(1), image.Rect(1035, 108, 1245, 168); got != want {
		t.Fatalf("row1=%v want %v", got, want)
	}
}

func TestResolveRejectsUnsupported(t *testing.T) {
	if _, err := Resolve(1600, 900); err == nil {
		t.Fatal("1600x900 accepted")
	}
	if IsSupported(1600, 900) {
		t.Fatal("IsSupported(1600x900)=true")
	}
	if !IsSupported(1280, 720) || !IsSupported(1920, 1080) {
		t.Fatal("expected 720p and 1080p supported")
	}
}
