package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAreaNamePairsKeepsDistinctNamesPerLocale(t *testing.T) {
	pairs, err := readAreaNamePairs(filepath.Join("testdata", "game_i18n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairs["1"]; got.DE != "Testgebiet" || got.EN != "Fixture Area" || got.ZH != "测试区域" {
		t.Fatalf("area 1 = %#v", got)
	}
}

func TestReadAreaNamePairsRejectsMissingRequiredLocale(t *testing.T) {
	levels, err := os.ReadFile(filepath.Join("testdata", "game_i18n", "levels.txt"))
	if err != nil {
		t.Fatal(err)
	}
	catalogs := map[string]string{
		"missing deDE": `[{"Key":"FixtureArea","enUS":"Fixture Area","deDE":"","zhCN":"测试区域"}]`,
		"missing zhCN": `[{"Key":"FixtureArea","enUS":"Fixture Area","deDE":"Testgebiet","zhCN":""}]`,
	}
	for name, catalog := range catalogs {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if writeErr := os.WriteFile(filepath.Join(dir, "levels.txt"), levels, 0o644); writeErr != nil {
				t.Fatal(writeErr)
			}
			if writeErr := os.WriteFile(filepath.Join(dir, "levels.json"), []byte(catalog), 0o644); writeErr != nil {
				t.Fatal(writeErr)
			}
			_, err := readAreaNamePairs(dir)
			if err == nil || !strings.Contains(err.Error(), "missing levels.json key") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestSelectLocalePicksValuePerLocale(t *testing.T) {
	pairs := map[string]localizedPair{"1": {EN: "Fixture Area", DE: "Testgebiet", ZH: "测试区域"}}
	if got := selectLocale(pairs, "de")["1"]; got != "Testgebiet" {
		t.Fatalf("selectLocale(de) = %q", got)
	}
	if got := selectLocale(pairs, "en")["1"]; got != "Fixture Area" {
		t.Fatalf("selectLocale(en) = %q", got)
	}
	if got := selectLocale(pairs, "zh")["1"]; got != "测试区域" {
		t.Fatalf("selectLocale(zh) = %q", got)
	}
}

func TestCleanD2RNameRemovesGenderMarker(t *testing.T) {
	if got := cleanD2RName("[fs]Io-Rune"); got != "Io-Rune" {
		t.Fatalf("cleanD2RName() = %q", got)
	}
}
