import { describe, expect, it } from "vitest";
import {
  buildCombinedRuleExpression,
  buildIdentifiedSellExpression,
  equipmentTypeLabel,
  equipmentTypeOptions,
  missingEquipmentTypeCodes,
  socketOperators,
  valuableStatCondition,
  valuableStatsForTypes,
} from "./pickitRuleBuilder";
import { i18n } from "../../i18n";

const option = (id: string) => {
  const result = equipmentTypeOptions.find((entry) => entry.id === id);
  if (!result) throw new Error(`Testoption fehlt: ${id}`);
  return result;
};

describe("buildCombinedRuleExpression", () => {
  it.each(["normal", "magic", "rare", "unique"])("kombiniert Qualität %s mit ungesockelten Rohlingen", (quality) => {
    expect(buildCombinedRuleExpression({
      types: [option("polearms")],
      quality,
      tier: "",
      socketsOperator: "==",
      sockets: "0",
      ethereal: false,
    }).expression).toBe(`[type] == "pole" && [quality] == "${quality}" && [sockets] == 0`);
  });

  it("baut einen einzelnen Typ ohne Klammer", () => {
    expect(buildCombinedRuleExpression({
      types: [option("polearms")],
      quality: "",
      tier: "",
      socketsOperator: ">=",
      sockets: "1",
      ethereal: false,
    })).toEqual({ expression: `[type] == "pole" && [sockets] >= 1`, errors: {} });
  });

  it("baut mehrere Typen in fester Reihenfolge", () => {
    expect(buildCombinedRuleExpression({
      types: [option("shields"), option("paladinShields")],
      quality: "",
      tier: "elite",
      socketsOperator: "==",
      sockets: "4",
      ethereal: true,
    }).expression).toBe(`([type] == "shie" || [type] == "ashd") && [tier] == "elite" && [sockets] == 4 && [flag] == ethereal`);
  });

  it("expandiert Assassinenklauen sichtbar", () => {
    expect(buildCombinedRuleExpression({
      types: [option("assassinClaws")],
      quality: "",
      tier: "exceptional",
      socketsOperator: "<=",
      sockets: "6",
      ethereal: false,
    }).expression).toBe(`([type] == "h2h" || [type] == "h2h2") && [tier] == "exceptional" && [sockets] <= 6`);
  });

  it.each(socketOperators)("unterstützt den Operator %s", (socketsOperator) => {
    expect(buildCombinedRuleExpression({
      types: [option("helms")],
      quality: "",
      tier: "normal",
      socketsOperator,
      sockets: "2",
      ethereal: false,
    }).errors).toEqual({});
  });

  it("lässt Sockel weg, wenn Anzahl egal ist", () => {
    expect(buildCombinedRuleExpression({
      types: [option("polearms")],
      quality: "",
      tier: "elite",
      socketsOperator: "",
      sockets: "",
      ethereal: true,
    })).toEqual({
      expression: `[type] == "pole" && [tier] == "elite" && [flag] == ethereal`,
      errors: {},
    });
  });

  it("erzeugt eine Regel ohne Sockel", () => {
    expect(buildCombinedRuleExpression({
      types: [option("polearms")],
      quality: "",
      tier: "elite",
      socketsOperator: "==",
      sockets: "0",
      ethereal: true,
    }).expression).toBe(`[type] == "pole" && [tier] == "elite" && [sockets] == 0 && [flag] == ethereal`);
  });

  it.each(["", "7", "1.5", "keine"])("lehnt die Sockelzahl %j ab", (sockets) => {
    expect(buildCombinedRuleExpression({
      types: [option("helms")],
      quality: "",
      tier: "",
      socketsOperator: "==",
      sockets,
      ethereal: false,
    }).errors.sockets).toBe("Sockelzahl muss eine ganze Zahl von 0 bis 6 sein.");
  });

  it("verwirft Stufen- und Sockelfilter bei reiner Zauber-Auswahl", () => {
    expect(buildCombinedRuleExpression({
      types: [option("grandCharms")],
      quality: "",
      tier: "elite",
      socketsOperator: "==",
      sockets: "4",
      ethereal: true,
    })).toEqual({ expression: `[type] == "lcha"`, errors: {} });
  });

  it("behält einen Qualitätsfilter für Zauber", () => {
    expect(buildCombinedRuleExpression({
      types: [option("smallCharms")],
      quality: "unique",
      tier: "elite",
      socketsOperator: "==",
      sockets: "4",
      ethereal: false,
    }).expression).toBe(`[type] == "scha" && [quality] == "unique"`);
  });

  it("kombiniert Zauber und Ausrüstung weiterhin mit Sockelfiltern", () => {
    expect(buildCombinedRuleExpression({
      types: [option("smallCharms"), option("polearms")],
      quality: "",
      tier: "elite",
      socketsOperator: "==",
      sockets: "0",
      ethereal: false,
    }).expression).toBe(`([type] == "scha" || [type] == "pole") && [tier] == "elite" && [sockets] == 0`);
  });

  it("liefert deutsche Pflichtfeldfehler", () => {
    expect(buildCombinedRuleExpression({
      types: [],
      quality: "",
      tier: "",
      socketsOperator: "",
      sockets: "",
      ethereal: false,
    })).toEqual({
      expression: "",
      errors: {
        types: "Mindestens einen Itemtyp auswählen.",
      },
    });
  });
});

describe("wertvolle Eigenschaften", () => {
  const charmRule = { quality: "", tier: "" as const, socketsOperator: "" as const, sockets: "", ethereal: false };

  it("bildet eine einzelne Eigenschaft ohne Klammer ab", () => {
    expect(valuableStatCondition({ statIDs: [22], min: 3 })).toBe("[stat:22] >= 3");
  });

  it("verlangt bei einer Gruppe alle beteiligten IDs", () => {
    expect(valuableStatCondition({ statIDs: [39, 41, 43, 45], min: 4 }))
      .toBe("([stat:39] >= 4 && [stat:41] >= 4 && [stat:43] >= 4 && [stat:45] >= 4)");
  });

  it("verknüpft ausgewählte Eigenschaften mit ODER", () => {
    expect(buildCombinedRuleExpression({
      ...charmRule,
      types: [option("smallCharms")],
      valuableStats: [{ statIDs: [39, 41, 43, 45], min: 4 }, { statIDs: [22], min: 3 }],
    }).expression).toBe(`[type] == "scha" && (([stat:39] >= 4 && [stat:41] >= 4 && [stat:43] >= 4 && [stat:45] >= 4) || [stat:22] >= 3)`);
  });

  it("hält eine einzelne Eigenschaft ohne Klammer", () => {
    expect(buildCombinedRuleExpression({
      ...charmRule,
      types: [option("jewels")],
      valuableStats: [{ statIDs: [17], min: 40 }],
    }).expression).toBe(`[type] == "jewl" && [stat:17] >= 40`);
  });

  it("lehnt ungültige Mindestwerte ab", () => {
    expect(buildCombinedRuleExpression({
      ...charmRule,
      types: [option("jewels")],
      valuableStats: [{ statIDs: [17], min: 0 }],
    }).errors.valuableStats).toBe("Mindestwert muss eine ganze Zahl ab 1 sein.");
  });

  it("filtert Katalogeinträge auf die gewählten Itemtypen", () => {
    const stats = [
      { key: "all_resist", types: ["scha", "jewl"] },
      { key: "enhanced_damage", types: ["jewl"] },
    ];
    expect(valuableStatsForTypes(stats, ["jewl"]).map((entry) => entry.key)).toEqual(["all_resist", "enhanced_damage"]);
    expect(valuableStatsForTypes(stats, ["scha"]).map((entry) => entry.key)).toEqual(["all_resist"]);
    expect(valuableStatsForTypes(stats, ["shie"])).toEqual([]);
  });

  it("baut die Verkaufsregel für identifizierte Ware", () => {
    expect(buildIdentifiedSellExpression([option("jewels")])).toBe(`[type] == "jewl" && [flag] == identified`);
    expect(buildIdentifiedSellExpression([option("smallCharms"), option("jewels")]))
      .toBe(`([type] == "scha" || [type] == "jewl") && [flag] == identified`);
    expect(buildIdentifiedSellExpression([])).toBe("");
  });
});

describe("equipmentTypeOptions", () => {
  it("verwendet nur Typcodes, die der API-Katalog liefert", () => {
    const catalogTypes = [
      "abow", "amul", "ashd", "aspe", "axe", "bow", "circ", "club", "grim", "h2h", "h2h2",
      "hamm", "head", "helm", "jewl", "knif", "lcha", "mace", "mcha", "orb", "pelt", "phlm", "pole",
      "ring", "scep", "scha", "shie", "spea", "staf", "swor", "tors", "wand", "xbow",
    ];
    const apiCatalog = {
      bases: catalogTypes.map((type, txt_file_no) => ({ txt_file_no, code: `base-${type}`, name: type, type, base_tier: "normal" })),
    };
    expect(missingEquipmentTypeCodes(apiCatalog.bases.map((base) => base.type))).toEqual([]);
  });

  it("ist deutsch alphabetisch sortiert", () => {
    const labels = equipmentTypeOptions.map((entry) => equipmentTypeLabel(entry.id, i18n.t));
    expect(labels).toEqual([...labels].sort((left, right) => left.localeCompare(right, "de")));
  });

  it("ordnet Grimoires dem Hexenmeister und Köpfe dem Nekromanten zu", () => {
    expect(option("warlockGrimoires").codes).toEqual(["grim"]);
    expect(option("necromancerHeads").codes).toEqual(["head"]);
    expect(option("necromancerHeads").codes).not.toContain("grim");
  });

  it("behandelt Ringe und Amulette als Schmuck ohne Stufe, Sockel und Äther", () => {
    expect(option("rings").codes).toEqual(["ring"]);
    expect(option("amulets").codes).toEqual(["amul"]);
    expect(option("rings").socketless).toBe(true);
    expect(option("amulets").socketless).toBe(true);
    expect(buildCombinedRuleExpression({
      types: [option("rings"), option("amulets")],
      quality: "rare",
      tier: "elite",
      socketsOperator: "==",
      sockets: "4",
      ethereal: true,
    }).expression).toBe(`([type] == "ring" || [type] == "amul") && [quality] == "rare"`);
  });
});
