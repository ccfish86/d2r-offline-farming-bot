import type { AppTranslator } from "../../i18n/presenters";

const equipmentTypeTranslationKeys = {
  crossbows: "pickit.equipmentTypes.crossbows",
  axes: "pickit.equipmentTypes.axes",
  bows: "pickit.equipmentTypes.bows",
  amazonBows: "pickit.equipmentTypes.amazonBows",
  daggers: "pickit.equipmentTypes.daggers",
  largeCharms: "pickit.equipmentTypes.largeCharms",
  hammers: "pickit.equipmentTypes.hammers",
  helms: "pickit.equipmentTypes.helms",
  barbarianHelms: "pickit.equipmentTypes.barbarianHelms",
  druidHelms: "pickit.equipmentTypes.druidHelms",
  circlets: "pickit.equipmentTypes.circlets",
  clubs: "pickit.equipmentTypes.clubs",
  assassinClaws: "pickit.equipmentTypes.assassinClaws",
  smallCharms: "pickit.equipmentTypes.smallCharms",
  bodyArmor: "pickit.equipmentTypes.bodyArmor",
  sorceressOrbs: "pickit.equipmentTypes.sorceressOrbs",
  grandCharms: "pickit.equipmentTypes.grandCharms",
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
  // Charms belegen Inventarflächen, haben aber weder Sockel noch eine
  // Gegenstandsstufe; die Sockel-/Stufenfilter des Kombinationsbauers sagen
  // für sie nichts aus.
  socketless?: boolean;
}

export const equipmentTypeOptions: readonly EquipmentTypeOption[] = [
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
  { id: "clubs", codes: ["club"] },
  { id: "assassinClaws", codes: ["h2h", "h2h2"] },
  { id: "smallCharms", codes: ["scha"], socketless: true },
  { id: "bodyArmor", codes: ["tors"] },
  { id: "sorceressOrbs", codes: ["orb"] },
  { id: "grandCharms", codes: ["lcha"], socketless: true },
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

interface CombinedRuleInput {
  types: readonly EquipmentTypeOption[];
  quality: string;
  tier: "" | "normal" | "exceptional" | "elite";
  socketsOperator: SocketOperator | "";
  sockets: string;
  ethereal: boolean;
}

export interface CombinedRuleResult {
  expression: string;
  errors: {
    types?: string;
    socketsOperator?: string;
    sockets?: string;
  };
}

export function buildCombinedRuleExpression(input: CombinedRuleInput): CombinedRuleResult {
  const errors: CombinedRuleResult["errors"] = {};
  if (input.types.length === 0) errors.types = i18n.t("pickit.typeRequired");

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

  return { expression: conditions.join(" && "), errors };
}

export function missingEquipmentTypeCodes(catalogTypes: Iterable<string>): string[] {
  const available = new Set(catalogTypes);
  return [...new Set(equipmentTypeOptions.flatMap((option) => option.codes))]
    .filter((code) => !available.has(code));
}
import { i18n } from "../../i18n";
