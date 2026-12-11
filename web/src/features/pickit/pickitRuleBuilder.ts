import type { AppTranslator } from "../../i18n/presenters";

const equipmentTypeTranslationKeys = {
  amulets: "pickit.equipmentTypes.amulets",
  crossbows: "pickit.equipmentTypes.crossbows",
  axes: "pickit.equipmentTypes.axes",
  bows: "pickit.equipmentTypes.bows",
  amazonBows: "pickit.equipmentTypes.amazonBows",
  daggers: "pickit.equipmentTypes.daggers",
  largeCharms: "pickit.equipmentTypes.largeCharms",
  hammers: "pickit.equipmentTypes.hammers",
  helms: "pickit.equipmentTypes.helms",
  jewels: "pickit.equipmentTypes.jewels",
  barbarianHelms: "pickit.equipmentTypes.barbarianHelms",
  druidHelms: "pickit.equipmentTypes.druidHelms",
  circlets: "pickit.equipmentTypes.circlets",
  clubs: "pickit.equipmentTypes.clubs",
  assassinClaws: "pickit.equipmentTypes.assassinClaws",
  smallCharms: "pickit.equipmentTypes.smallCharms",
  bodyArmor: "pickit.equipmentTypes.bodyArmor",
  sorceressOrbs: "pickit.equipmentTypes.sorceressOrbs",
  grandCharms: "pickit.equipmentTypes.grandCharms",
  rings: "pickit.equipmentTypes.rings",
  shields: "pickit.equipmentTypes.shields",
  warlockGrimoires: "pickit.equipmentTypes.warlockGrimoires",
  necromancerHeads: "pickit.equipmentTypes.necromancerHeads",
  paladinShields: "pickit.equipmentTypes.paladinShields",
  swords: "pickit.equipmentTypes.swords",
  spears: "pickit.equipmentTypes.spears",
  amazonSpears: "pickit.equipmentTypes.amazonSpears",
  staves: "pickit.equipmentTypes.staves",
  polearms: "pickit.equipmentTypes.polearms",
  maces: "pickit.equipmentTypes.maces",
  scepters: "pickit.equipmentTypes.scepters",
  wands: "pickit.equipmentTypes.wands",
} as const;

export type EquipmentTypeID = keyof typeof equipmentTypeTranslationKeys;

export interface EquipmentTypeOption {
  id: EquipmentTypeID;
  codes: readonly string[];
  // Zauber, Juwelen, Ringe und Amulette haben weder Sockel noch eine
  // Gegenstandsstufe und können nicht ätherisch sein; die Sockel-, Stufen- und
  // Ätherfilter des Kombinationsbauers sagen für sie nichts aus.
  socketless?: boolean;
}

export const equipmentTypeOptions: readonly EquipmentTypeOption[] = [
  { id: "amulets", codes: ["amul"], socketless: true },
  { id: "crossbows", codes: ["xbow"] },
  { id: "axes", codes: ["axe"] },
  { id: "bows", codes: ["bow"] },
  { id: "amazonBows", codes: ["abow"] },
  { id: "daggers", codes: ["knif"] },
  { id: "largeCharms", codes: ["mcha"], socketless: true },
  { id: "hammers", codes: ["hamm"] },
  { id: "helms", codes: ["helm"] },
  { id: "barbarianHelms", codes: ["phlm"] },
  { id: "druidHelms", codes: ["pelt"] },
  { id: "circlets", codes: ["circ"] },
  { id: "jewels", codes: ["jewl"], socketless: true },
  { id: "clubs", codes: ["club"] },
  { id: "assassinClaws", codes: ["h2h", "h2h2"] },
  { id: "smallCharms", codes: ["scha"], socketless: true },
  { id: "bodyArmor", codes: ["tors"] },
  { id: "sorceressOrbs", codes: ["orb"] },
  { id: "grandCharms", codes: ["lcha"], socketless: true },
  { id: "rings", codes: ["ring"], socketless: true },
  { id: "shields", codes: ["shie"] },
  { id: "warlockGrimoires", codes: ["grim"] },
  { id: "necromancerHeads", codes: ["head"] },
  { id: "paladinShields", codes: ["ashd"] },
  { id: "swords", codes: ["swor"] },
  { id: "spears", codes: ["spea"] },
  { id: "amazonSpears", codes: ["aspe"] },
  { id: "staves", codes: ["staf"] },
  { id: "polearms", codes: ["pole"] },
  { id: "maces", codes: ["mace"] },
  { id: "scepters", codes: ["scep"] },
  { id: "wands", codes: ["wand"] },
];

export const socketOperators = ["==", "!=", ">", ">=", "<", "<="] as const;
export type SocketOperator = (typeof socketOperators)[number];

export function equipmentTypeLabel(id: EquipmentTypeID, t: AppTranslator): string {
  return t(equipmentTypeTranslationKeys[id]);
}

const valuableStatTranslationKeys = {
  all_resist: "pickit.valuableStats.all_resist",
  fire_resist: "pickit.valuableStats.fire_resist",
  cold_resist: "pickit.valuableStats.cold_resist",
  lightning_resist: "pickit.valuableStats.lightning_resist",
  poison_resist: "pickit.valuableStats.poison_resist",
  life: "pickit.valuableStats.life",
  mana: "pickit.valuableStats.mana",
  magic_find: "pickit.valuableStats.magic_find",
  max_damage: "pickit.valuableStats.max_damage",
  faster_hit_recovery: "pickit.valuableStats.faster_hit_recovery",
  skill_tab: "pickit.valuableStats.skill_tab",
  enhanced_damage: "pickit.valuableStats.enhanced_damage",
  attack_speed: "pickit.valuableStats.attack_speed",
  cast_speed: "pickit.valuableStats.cast_speed",
} as const;

// valuableStatLabel übersetzt einen Katalogeintrag. Ein unbekannter Schlüssel
// bleibt als Rohwert sichtbar, damit ein erweiterter Katalog nicht die ganze
// Oberfläche sprachlos macht.
export function valuableStatLabel(key: string, t: AppTranslator): string {
  const translationKey = valuableStatTranslationKeys[key as keyof typeof valuableStatTranslationKeys];
  return translationKey ? t(translationKey) : key;
}

export interface ValuableStatSelection {
  // Mehrere IDs bilden eine Gruppe, die gemeinsam erfüllt sein muss.
  statIDs: readonly number[];
  min: number;
}

interface CombinedRuleInput {
  types: readonly EquipmentTypeOption[];
  quality: string;
  tier: "" | "normal" | "exceptional" | "elite";
  socketsOperator: SocketOperator | "";
  sockets: string;
  ethereal: boolean;
  valuableStats?: readonly ValuableStatSelection[];
}

export interface CombinedRuleResult {
  expression: string;
  errors: {
    types?: string;
    socketsOperator?: string;
    sockets?: string;
    valuableStats?: string;
  };
}

// valuableStatCondition bildet eine ausgewählte Eigenschaft ab. Eine Gruppe aus
// mehreren IDs (z. B. alle vier Resistenzen) muss vollständig erfüllt sein.
export function valuableStatCondition(selection: ValuableStatSelection): string {
  const parts = selection.statIDs.map((id) => `[stat:${id}] >= ${selection.min}`);
  return parts.length === 1 ? parts[0] : `(${parts.join(" && ")})`;
}

// valuableStatsForTypes filtert die Katalogeinträge auf die gewählten Itemtypen.
export function valuableStatsForTypes<T extends { types: readonly string[] }>(stats: readonly T[], codes: Iterable<string>): T[] {
  const selected = new Set(codes);
  return stats.filter((entry) => entry.types.some((code) => selected.has(code)));
}

// buildIdentifiedSellExpression erzeugt die Ergänzungsregel für identifizierte
// Ware, die keine der wertvollen Eigenschaften erfüllt. Sie steht immer hinter
// der Behalte-Regel, damit der erste Treffer entscheidet.
export function buildIdentifiedSellExpression(types: readonly EquipmentTypeOption[]): string {
  const codes = [...new Set(types.flatMap((option) => option.codes))];
  if (codes.length === 0) return "";
  const typeConditions = codes.map((code) => `[type] == ${JSON.stringify(code)}`);
  const typeClause = typeConditions.length === 1 ? typeConditions[0] : `(${typeConditions.join(" || ")})`;
  return `${typeClause} && [flag] == identified`;
}

export function buildCombinedRuleExpression(input: CombinedRuleInput): CombinedRuleResult {
  const errors: CombinedRuleResult["errors"] = {};
  if (input.types.length === 0) errors.types = i18n.t("pickit.typeRequired");
  const valuableStats = input.valuableStats ?? [];
  for (const selection of valuableStats) {
    if (selection.statIDs.length === 0 || !Number.isInteger(selection.min) || selection.min < 1) {
      errors.valuableStats = i18n.t("pickit.workspace.valuableStatsInvalid");
      break;
    }
  }

  // Eine reine Zauber-Auswahl kennt keine Gegenstandsstufe, keine Sockel und
  // keinen ätherischen Zustand. Würden die Vorgabewerte des Bauers (Elite, 4
  // Sockel) mitgeschrieben, entstünde eine Regel, die nie greift.
  const socketlessOnly = input.types.length > 0 && input.types.every((option) => option.socketless);

  // Empty operator and count omit the socket clause ("any"). Count 0 is
  // unsocketed (`[sockets] == 0`); 1–6 are exact totals.
  const omitSockets = socketlessOnly || (!input.socketsOperator && input.sockets.trim() === "");
  let sockets = 0;
  if (!omitSockets) {
    if (!input.socketsOperator) errors.socketsOperator = i18n.t("pickit.socketOperatorRequired");
    sockets = Number(input.sockets);
    if (!Number.isInteger(sockets) || sockets < 0 || sockets > 6 || input.sockets.trim() === "") {
      errors.sockets = i18n.t("pickit.socketCountInvalid");
    }
  }
  if (Object.keys(errors).length > 0) return { expression: "", errors };

  const typeConditions = [...new Set(input.types.flatMap((option) => option.codes))]
    .map((code) => `[type] == ${JSON.stringify(code)}`);
  const conditions = [
    typeConditions.length === 1 ? typeConditions[0] : `(${typeConditions.join(" || ")})`,
  ];
  if (input.quality) conditions.push(`[quality] == ${JSON.stringify(input.quality)}`);
  if (!socketlessOnly && input.tier) conditions.push(`[tier] == ${JSON.stringify(input.tier)}`);
  if (!omitSockets) conditions.push(`[sockets] ${input.socketsOperator} ${sockets}`);
  if (!socketlessOnly && input.ethereal) conditions.push("[flag] == ethereal");
  if (valuableStats.length > 0) {
    // Ausgewählte Eigenschaften sind Alternativen: Eine davon genügt.
    const alternatives = valuableStats.map((selection) => valuableStatCondition(selection));
    conditions.push(alternatives.length === 1 ? alternatives[0] : `(${alternatives.join(" || ")})`);
  }

  return { expression: conditions.join(" && "), errors };
}

export function missingEquipmentTypeCodes(catalogTypes: Iterable<string>): string[] {
  const available = new Set(catalogTypes);
  return [...new Set(equipmentTypeOptions.flatMap((option) => option.codes))]
    .filter((code) => !available.has(code));
}
import { i18n } from "../../i18n";
