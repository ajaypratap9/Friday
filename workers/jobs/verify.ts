import { existsSync, readFileSync, rmSync } from "node:fs";
import {
  type ConversionOutput,
  type IntakeRecord,
  type ParsedSpreadsheetSheet,
  type UncertainOcrField,
  parseCellRef,
  parseZipEntries,
  readSpreadsheet,
  sha256File,
} from "./intake.ts";

export interface RecomputedTotalCheck {
  sheetName: string;
  cellRef: string;
  formula: string;
  cachedValue: number;
  recomputedValue: number;
  matched: boolean;
}

export interface SampleManifest {
  sourcePath: string;
  sourceRevision: string;
  sourceDigestBefore: string;
  sourceDigestAfter: string;
  originalUntouched: boolean;
  artifactPath: string;
  artifactDigest: string;
  macrosDisabled: boolean;
  externalLinksDisabled: boolean;
  sheetCount: number;
  formulaCount: number;
  recomputedTotals: RecomputedTotalCheck[];
  uncertainFields: UncertainOcrField[];
  uncertainLinksValid: boolean;
  validationFindings: string[];
  caveats: string[];
  verified: boolean;
}

export interface VerifyArtifactOptions {
  sourceRevision?: string;
  expectedMinFormulas?: number;
  mediaDurationToleranceMs?: { expectedMs: number; actualMs: number };
}

function evaluateSimpleFormula(formula: string, sheet: ParsedSpreadsheetSheet): number {
  const byRef = new Map<string, number>();
  for (const c of sheet.cells) {
    if (typeof c.value === "number" && Number.isFinite(c.value)) {
      byRef.set(c.ref.toUpperCase(), c.value);
    }
  }

  const trimmed = formula.trim().toUpperCase();
  const sumMatch = /^SUM\(([A-Z]+\d+):([A-Z]+\d+)\)$/.exec(trimmed);
  if (sumMatch) {
    const start = parseCellRef(sumMatch[1]);
    const end = parseCellRef(sumMatch[2]);
    let total = 0;
    for (const c of sheet.cells) {
      if (c.col >= Math.min(start.col, end.col) && c.col <= Math.max(start.col, end.col) &&
          c.row >= Math.min(start.row, end.row) && c.row <= Math.max(start.row, end.row) &&
          typeof c.value === "number" && Number.isFinite(c.value)) {
        total += c.value;
      }
    }
    return Number(total.toFixed(6));
  }

  // Support A1+B1-C1 cell arithmetic expressions safely without eval
  if (/^[A-Z0-9+\-*/().\s]+$/.test(trimmed)) {
    const tokens = trimmed.match(/[A-Z]+\d+|\d+(?:\.\d+)?|[+-]/g) ?? [];
    if (tokens.length > 0 && tokens.every((t) => /^(?:[A-Z]+\d+|\d+(?:\.\d+)?|[+-])$/.test(t))) {
      let sum = 0;
      let sign = 1;
      for (const tok of tokens) {
        if (tok === "+") {
          sign = 1;
        } else if (tok === "-") {
          sign = -1;
        } else if (/^[A-Z]+\d+$/.test(tok)) {
          sum += sign * (byRef.get(tok) ?? 0);
        } else {
          sum += sign * Number(tok);
        }
      }
      return Number(sum.toFixed(6));
    }
  }

  throw new Error(`Unsupported formula for independent check: ${formula}`);
}

/**
 * Independently reopens the newly generated XLSX artifact from disk, confirms original digest
 * immutability, validates disabled macros & external links, checks uncertain OCR source links,
 * and recomputes spreadsheet formula totals (`P13-01`, `P13-02`, Step 3).
 */
export function verifyConvertedArtifact(
  intake: IntakeRecord,
  conversion: ConversionOutput,
  opts: VerifyArtifactOptions = {}
): SampleManifest {
  const sourceDigestAfter = sha256File(intake.resolvedPath);
  const originalUntouched = sourceDigestAfter === intake.originalDigest && sourceDigestAfter === conversion.sourceDigestBefore;

  const rawArtifact = readFileSync(conversion.outputPath);
  const artifactDigest = sha256File(conversion.outputPath);
  const zipEntries = parseZipEntries(rawArtifact);
  const reopened = readSpreadsheet(conversion.outputPath);

  const hasMacros = reopened.hasMacros || zipEntries.some((e) => e.name.toLowerCase().includes("vbaproject"));
  const macrosDisabled = !hasMacros;
  const externalLinksDisabled = reopened.externalLinks.length === 0;

  const findings: string[] = [];
  if (!originalUntouched) {
    findings.push("CRITICAL: source file digest changed during conversion!");
  }
  if (!macrosDisabled) {
    findings.push("SECURITY: VBA macros detected in converted artifact.");
  }
  if (!externalLinksDisabled) {
    findings.push(`SECURITY: external links present (${reopened.externalLinks.join(", ")}).`);
  }
  if (opts.expectedMinFormulas !== undefined && reopened.formulaCount < opts.expectedMinFormulas) {
    findings.push(`FORMULA_COUNT_MISMATCH: expected >= ${opts.expectedMinFormulas}, got ${reopened.formulaCount}.`);
  }

  const recomputedTotals: RecomputedTotalCheck[] = [];
  for (const sheet of reopened.sheets) {
    for (const cell of sheet.cells) {
      if (cell.kind === "formula" && cell.formula) {
        const recomputed = evaluateSimpleFormula(cell.formula, sheet);
        const cached = typeof cell.value === "number" ? cell.value : Number(cell.value);
        const matched = Number.isFinite(cached) && Math.abs(recomputed - cached) < 0.001;
        recomputedTotals.push({
          sheetName: sheet.name,
          cellRef: cell.ref,
          formula: cell.formula,
          cachedValue: cached,
          recomputedValue: recomputed,
          matched,
        });
        if (!matched) {
          findings.push(`TOTAL_MISMATCH at ${sheet.name}!${cell.ref}: formula=${cell.formula} cached=${cached} != recomputed=${recomputed}`);
        }
      }
    }
  }

  let uncertainLinksValid = true;
  if (conversion.uncertainFields.length > 0) {
    const uncertainSheet = reopened.sheets.find((s) => s.name === "UncertainFields");
    if (!uncertainSheet) {
      uncertainLinksValid = false;
      findings.push("MISSING_UNCERTAIN_FIELDS_SHEET: converted workbook lacks UncertainFields source backlinks.");
    } else {
      for (const u of conversion.uncertainFields) {
        const hasValidSourcePage = u.pageNumber >= 1 && u.bbox.width > 0 && u.bbox.height > 0;
        const pageCellPresent = uncertainSheet.cells.some(
          (c) => c.col === 2 && Number(c.value) === u.pageNumber
        );
        const bboxCellPresent = uncertainSheet.cells.some(
          (c) => c.col === 5 && String(c.value) === `${u.bbox.x},${u.bbox.y},${u.bbox.width},${u.bbox.height}`
        );
        if (!hasValidSourcePage || !pageCellPresent || !bboxCellPresent) {
          uncertainLinksValid = false;
          findings.push(`INVALID_OCR_SOURCE_LINK for ${u.fieldId} (page ${u.pageNumber})`);
        }
      }
    }
  }

  if (opts.mediaDurationToleranceMs) {
    const diff = Math.abs(opts.mediaDurationToleranceMs.expectedMs - opts.mediaDurationToleranceMs.actualMs);
    if (diff > 500) {
      findings.push(`MEDIA_DURATION_DRIFT: ${diff}ms exceeded 500ms tolerance`);
    }
  }

  const verified = findings.length === 0;
  return {
    sourcePath: intake.resolvedPath,
    sourceRevision: opts.sourceRevision ?? "rev-local-1",
    sourceDigestBefore: intake.originalDigest,
    sourceDigestAfter,
    originalUntouched,
    artifactPath: conversion.outputPath,
    artifactDigest,
    macrosDisabled,
    externalLinksDisabled,
    sheetCount: reopened.sheets.length,
    formulaCount: reopened.formulaCount,
    recomputedTotals,
    uncertainFields: conversion.uncertainFields,
    uncertainLinksValid,
    validationFindings: verified ? ["Reopened workbook independently; all checks passed."] : findings,
    caveats: conversion.caveats,
    verified,
  };
}

/** Rollback deletes ONLY the new generated artifact while confirming the original file stays untouched. */
export function rollbackGeneratedArtifact(manifest: SampleManifest): { removedOutput: boolean; originalIntact: boolean } {
  let removedOutput = false;
  if (manifest.artifactPath && existsSync(manifest.artifactPath)) {
    rmSync(manifest.artifactPath, { force: true });
    removedOutput = !existsSync(manifest.artifactPath);
  }
  const originalIntact = existsSync(manifest.sourcePath) && sha256File(manifest.sourcePath) === manifest.sourceDigestBefore;
  return { removedOutput, originalIntact };
}
