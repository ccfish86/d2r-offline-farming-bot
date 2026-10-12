import { useRef } from "react";
import { useTranslation } from "react-i18next";

// maxRows spiegelt die größte unterstützte Inventarhöhe (Big-Inventory-Mods).
// Vanilla nutzt 4 Zeilen; Spalten bleiben immer 10.
const maxRows = 8;
const cols = 10;

export type InventoryCell = 0 | 1;
export type InventoryGrid = InventoryCell[][];

/** allLockedGrid liefert das effektive rows×10-Raster für unbestätigte Inventare. */
export function allLockedGrid(rows = 4): InventoryGrid {
  const height = normalizeRows(rows);
  return Array.from({ length: height }, () => Array.from({ length: cols }, () => 1 as InventoryCell));
}

/** cloneGrid kopiert ein Inventarraster defensiv. */
export function cloneGrid(grid: InventoryGrid): InventoryGrid {
  return grid.map((row) => [...row]);
}

/**
 * inventoryConfigured meldet, ob der Draft ein gültiges gespeichertes/bestätigtes
 * Raster trägt: 1 bis maxRows Zeilen, je 10 Spalten, nur 0/1. Die Zeilenzahl ist
 * damit die effektive Inventarhöhe (vanilla 4, Big-Inventory-Mod bis 8).
 */
export function inventoryConfigured(grid: number[][] | null | undefined): grid is InventoryGrid {
  if (!Array.isArray(grid) || grid.length < 1 || grid.length > maxRows) return false;
  return grid.every((row) => row.length === cols && row.every((cell) => cell === 0 || cell === 1));
}

/** inventoryCowSuitable spiegelt die Core-Heuristik für die Charaktere-Warnung. */
export function inventoryCowSuitable(grid: InventoryGrid): boolean {
  if (!inventoryConfigured(grid)) return false;
  const rows = grid.length;
  const locked = grid.map((row) => row.map((cell) => cell === 1));
  let hasLocked2x2 = false;
  for (let row = 0; row < rows - 1 && !hasLocked2x2; row += 1) {
    for (let col = 0; col < 9; col += 1) {
      if (locked[row][col] && locked[row][col + 1] && locked[row + 1][col] && locked[row + 1][col + 1]) {
        hasLocked2x2 = true;
        break;
      }
    }
  }
  if (!hasLocked2x2) return false;
  return canPlace(locked, rows, 1, 3) && canPlace(locked, rows, 1, 2);
}

function canPlace(locked: boolean[][], rows: number, width: number, height: number): boolean {
  for (let row = 0; row <= rows - height; row += 1) {
    for (let col = 0; col <= cols - width; col += 1) {
      let fits = true;
      for (let dy = 0; dy < height && fits; dy += 1) {
        for (let dx = 0; dx < width; dx += 1) {
          if (locked[row + dy][col + dx]) {
            fits = false;
            break;
          }
        }
      }
      if (fits) return true;
    }
  }
  return false;
}

function normalizeRows(rows: number): number {
  if (!Number.isFinite(rows) || rows < 1) return 4;
  return Math.min(maxRows, Math.floor(rows));
}

function normalizeGrid(value: number[][] | null | undefined, rows: number): InventoryGrid {
  const height = normalizeRows(rows);
  if (!inventoryConfigured(value)) return allLockedGrid(height);
  const base = cloneGrid(value);
  // Der Charakter hat ein Raster gespeichert, das kürzer oder länger als die
  // konfigurierte Inventarhöhe ist (z. B. altes 4-Zeilen-Raster mit einem
  // 8-Zeilen-Big-Inventory-Mod). Auf die konfigurierte Höhe ausgleichen:
  // fehlende Zeilen geschützt auffüllen (fail-closed), überschüssige verwerfen.
  if (base.length > height) return base.slice(0, height);
  while (base.length < height) {
    base.push(Array.from({ length: cols }, () => 1 as InventoryCell));
  }
  return base;
}

/** InventoryLockEditor ist der Schutzeditor ohne Free-Preset; rows stammt aus der Konfiguration. */
export function InventoryLockEditor({
  value, configured, mutable, rows = 4, onChange,
}: {
  value: number[][] | null | undefined;
  configured: boolean;
  mutable: boolean;
  rows?: number;
  onChange: (next: InventoryGrid) => void;
}) {
  const { t } = useTranslation();
  const dragTarget = useRef<InventoryCell | null>(null);
  const height = normalizeRows(rows);
  const grid = normalizeGrid(value, height);

  const commit = (next: InventoryGrid) => onChange(cloneGrid(next));

  const setCell = (row: number, col: number, locked: InventoryCell) => {
    if (!mutable) return;
    const next = normalizeGrid(value, height);
    next[row][col] = locked;
    commit(next);
  };

  const lockAll = () => {
    if (!mutable) return;
    commit(allLockedGrid(height));
  };

  const onPointerDown = (row: number, col: number) => {
    if (!mutable) return;
    const nextValue: InventoryCell = grid[row][col] === 1 ? 0 : 1;
    dragTarget.current = nextValue;
    setCell(row, col, nextValue);
  };

  const onPointerEnter = (row: number, col: number) => {
    if (!mutable || dragTarget.current === null) return;
    if (grid[row][col] === dragTarget.current) return;
    setCell(row, col, dragTarget.current);
  };

  const endDrag = () => {
    dragTarget.current = null;
  };

  const moveFocus = (row: number, col: number, key: string) => {
    let nextRow = row;
    let nextCol = col;
    if (key === "ArrowRight") nextCol = Math.min(cols - 1, col + 1);
    if (key === "ArrowLeft") nextCol = Math.max(0, col - 1);
    if (key === "ArrowDown") nextRow = Math.min(grid.length - 1, row + 1);
    if (key === "ArrowUp") nextRow = Math.max(0, row - 1);
    const target = document.getElementById(`inventory-cell-${nextRow}-${nextCol}`);
    target?.focus();
  };

  return <div className="inventory-lock-editor">
    <p className="hint">{t("characters.inventoryHint", { rows: height })}</p>
    {!configured && <p className="inventory-unconfirmed" role="status">{t("characters.inventoryUnconfirmed")}</p>}
    <div className="inventory-lock-legend" aria-hidden="true">
      <span className="inventory-legend-locked">{t("characters.inventoryLocked")}</span>
      <span className="inventory-legend-free">{t("characters.inventoryFree")}</span>
    </div>
    <div
      className="inventory-lock-grid"
      role="grid"
      aria-label={t("characters.inventoryGridAria", { rows: height })}
      onPointerUp={endDrag}
      onPointerCancel={endDrag}
      onPointerLeave={endDrag}
    >
      {grid.map((rowValues, row) => <div key={row} className="inventory-lock-row" role="row">
        {rowValues.map((cell, col) => {
          const locked = cell === 1;
          return <button
            key={`${row}-${col}`}
            id={`inventory-cell-${row}-${col}`}
            type="button"
            role="gridcell"
            className={locked ? "inventory-cell locked" : "inventory-cell free"}
            aria-label={t(locked ? "characters.inventoryCellLocked" : "characters.inventoryCellFree", { row: row + 1, column: col + 1 })}
            aria-pressed={locked}
            disabled={!mutable}
            onPointerDown={(event) => {
              event.preventDefault();
              onPointerDown(row, col);
            }}
            onPointerEnter={() => onPointerEnter(row, col)}
            onKeyDown={(event) => {
              if (event.key === " " || event.key === "Enter") {
                event.preventDefault();
                setCell(row, col, locked ? 0 : 1);
                return;
              }
              if (event.key.startsWith("Arrow")) {
                event.preventDefault();
                moveFocus(row, col, event.key);
              }
            }}
          >
            {locked ? <span className="inventory-lock-mark" aria-hidden="true" /> : null}
          </button>;
        })}
      </div>)}
    </div>
    <div className="inline-actions">
      <button type="button" disabled={!mutable} onClick={lockAll}>{t("characters.lockAll")}</button>
    </div>
  </div>;
}
