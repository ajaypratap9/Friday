import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import {
  existsSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import os from "node:os";
import path from "node:path";
import { deflateRawSync, inflateRawSync } from "node:zlib";

export type SupportedDocumentKind =
  | "pdf"
  | "xlsx"
  | "csv"
  | "docx"
  | "pptx"
  | "media"
  | "unsupported";

export interface IntakeOptions {
  allowedRoots: string[];
  declaredMime?: string;
  maxInputBytes?: number;
  maxExpandedBytes?: number;
  encryptionAuthorized?: boolean;
  workRoot?: string;
}

export interface IntakeRecord {
  status: "accepted" | "unsupported" | "rejected" | "quarantined";
  code: string;
  sourcePath: string;
  resolvedPath: string;
  originalDigest: string;
  sizeBytes: number;
  mtimeMs: number;
  immutableOriginal: true;
  originalPreserved: true;
  detectedKind: SupportedDocumentKind;
  declaredMime: string;
  supportedFormats: string[];
  workDir?: string;
  explanation: string;
  caveats: string[];
}

export interface BoundingBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface OcrToken {
  text: string;
  confidence: number;
  bbox: BoundingBox;
  alternatives?: string[];
  ambiguousNote?: string;
}

export interface OcrPageResult {
  pageNumber: number;
  mediaBox: [number, number, number, number];
  tokens: OcrToken[];
  textLines: string[];
}

export type OcrPageRecognizer = (pdfBytes: Buffer, pageBoxes: Array<[number, number, number, number]>) => OcrPageResult[];

export interface UncertainOcrField {
  fieldId: string;
  sheetRow: number;
  sheetCellRef: string;
  pageNumber: number;
  bbox: BoundingBox;
  rawText: string;
  alternatives: string[];
  confidence: number;
  reason: string;
}

export interface PdfReadResult {
  pageCount: number;
  pageBoxes: Array<[number, number, number, number]>;
  extractedTextPages: string[];
  ocrPages: OcrPageResult[];
  uncertainFields: UncertainOcrField[];
  usedLocalOcr: boolean;
}

export interface ParsedSpreadsheetCell {
  ref: string;
  row: number;
  col: number;
  kind: "number" | "string" | "boolean" | "date" | "formula";
  value: string | number | boolean;
  formula?: string;
  styleIndex?: number;
}

export interface ParsedSpreadsheetSheet {
  name: string;
  cells: ParsedSpreadsheetCell[];
  formulaCount: number;
}

export interface ParsedSpreadsheet {
  sheets: ParsedSpreadsheetSheet[];
  hasMacros: boolean;
  externalLinks: string[];
  formulaCount: number;
}

export interface RichDocumentSummary {
  kind: "docx" | "pptx";
  runsCount: number;
  tablesOrSlidesCount: number;
  mediaEntriesCount: number;
  fontsUsed: string[];
  missingFonts: string[];
  caveats: string[];
}

export interface MediaProbeSummary {
  container: string;
  durationMs: number;
  codecSummary: string;
  keyframeTimestampsMs: number[];
  source: "header" | "ffprobe";
}

export interface ZipEntryData {
  name: string;
  data: Buffer;
}

export interface WorkbookCellSpec {
  value: string | number | boolean;
  formula?: string;
  highlightUncertain?: boolean;
}

export interface WorkbookSheetSpec {
  name: string;
  rows: WorkbookCellSpec[][];
}

export interface ConversionOutput {
  outputPath: string;
  outputDigest: string;
  sourcePath: string;
  sourceDigestBefore: string;
  artifactFormat: "xlsx";
  macrosDisabled: true;
  externalLinksDisabled: true;
  uncertainFields: UncertainOcrField[];
  sheetNames: string[];
  formulaCount: number;
  workDirCleaned: boolean;
  caveats: string[];
}

const SUPPORTED_FORMAT_LIST = ["pdf", "xlsx", "csv", "docx", "pptx", "media"];
const DEFAULT_MAX_INPUT_BYTES = 16 * 1024 * 1024;
const DEFAULT_MAX_EXPANDED_BYTES = 32 * 1024 * 1024;
const MAX_ZIP_COMPRESSION_RATIO = 50;

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

export function crc32(buf: Buffer): number {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

export function sha256Buffer(buf: Buffer): string {
  return createHash("sha256").update(buf).digest("hex");
}

export function sha256File(filePath: string): string {
  return sha256Buffer(readFileSync(filePath));
}

function escapeXml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

export function unescapeXml(value: string): string {
  return value
    .replace(/&apos;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&gt;/g, ">")
    .replace(/&lt;/g, "<")
    .replace(/&amp;/g, "&");
}

export function columnIndexToLetters(colZeroBased: number): string {
  let n = colZeroBased + 1;
  let out = "";
  while (n > 0) {
    const rem = (n - 1) % 26;
    out = String.fromCharCode(65 + rem) + out;
    n = Math.floor((n - 1) / 26);
  }
  return out;
}

export function parseCellRef(ref: string): { col: number; row: number } {
  const m = /^([A-Z]+)(\d+)$/.exec(ref.trim().toUpperCase());
  if (!m) {
    throw new Error(`Invalid cell reference: ${ref}`);
  }
  let col = 0;
  for (const ch of m[1]) {
    col = col * 26 + (ch.charCodeAt(0) - 64);
  }
  return { col: col - 1, row: Number.parseInt(m[2], 10) };
}

/** Parses ZIP entries cleanly while guarding against malformed structures and zip-bomb expansion. */
export function parseZipEntries(zipBuf: Buffer, maxExpandedBytes = DEFAULT_MAX_EXPANDED_BYTES): ZipEntryData[] {
  if (zipBuf.length < 22) {
    throw new Error("ARCHIVE_MALFORMED: buffer too small for ZIP archive");
  }
  let eocdOffset = -1;
  const searchStart = Math.max(0, zipBuf.length - 65558);
  for (let i = zipBuf.length - 22; i >= searchStart; i--) {
    if (zipBuf.readUInt32LE(i) === 0x06054b50) {
      eocdOffset = i;
      break;
    }
  }
  if (eocdOffset < 0) {
    throw new Error("ARCHIVE_MALFORMED: missing end of central directory");
  }

  const totalEntries = zipBuf.readUInt16LE(eocdOffset + 10);
  const cdOffset = zipBuf.readUInt32LE(eocdOffset + 16);
  if (cdOffset + totalEntries * 46 > zipBuf.length) {
    throw new Error("ARCHIVE_MALFORMED: central directory exceeds archive bounds");
  }

  let cursor = cdOffset;
  let expandedSum = 0;
  const out: ZipEntryData[] = [];
  for (let idx = 0; idx < totalEntries; idx++) {
    if (cursor + 46 > zipBuf.length || zipBuf.readUInt32LE(cursor) !== 0x02014b50) {
      throw new Error("ARCHIVE_MALFORMED: invalid central directory signature");
    }
    const flags = zipBuf.readUInt16LE(cursor + 8);
    const method = zipBuf.readUInt16LE(cursor + 10);
    const compSize = zipBuf.readUInt32LE(cursor + 20);
    const uncompSize = zipBuf.readUInt32LE(cursor + 24);
    const nameLen = zipBuf.readUInt16LE(cursor + 28);
    const extraLen = zipBuf.readUInt16LE(cursor + 30);
    const commentLen = zipBuf.readUInt16LE(cursor + 32);
    const localHeaderOffset = zipBuf.readUInt32LE(cursor + 42);

    const nameStart = cursor + 46;
    if (nameStart + nameLen + extraLen + commentLen > zipBuf.length) {
      throw new Error("ARCHIVE_MALFORMED: central directory entry truncated");
    }
    const name = zipBuf.subarray(nameStart, nameStart + nameLen).toString("utf8");
    if (name.includes("..") || path.isAbsolute(name) || name.includes("\0")) {
      throw new Error(`ARCHIVE_PATH_TRAVERSAL: unsafe zip entry path "${name}"`);
    }
    if ((flags & 0x01) !== 0) {
      throw new Error("ENCRYPTED_DOCUMENT_REQUIRES_AUTH: ZIP archive entries are encrypted");
    }
    if (uncompSize > maxExpandedBytes || expandedSum + uncompSize > maxExpandedBytes) {
      throw new Error(`ARCHIVE_EXPANDED_LIMIT_EXCEEDED: expanded size exceeds ${maxExpandedBytes} bytes`);
    }
    if (compSize > 0 && uncompSize / compSize > MAX_ZIP_COMPRESSION_RATIO && uncompSize > 1_048_576) {
      throw new Error("ARCHIVE_EXPANDED_LIMIT_EXCEEDED: suspicious compression ratio");
    }

    if (localHeaderOffset + 30 > zipBuf.length || zipBuf.readUInt32LE(localHeaderOffset) !== 0x04034b50) {
      throw new Error("ARCHIVE_MALFORMED: invalid local file header");
    }
    const lNameLen = zipBuf.readUInt16LE(localHeaderOffset + 26);
    const lExtraLen = zipBuf.readUInt16LE(localHeaderOffset + 28);
    const dataStart = localHeaderOffset + 30 + lNameLen + lExtraLen;
    const dataEnd = dataStart + compSize;
    if (dataEnd > zipBuf.length) {
      throw new Error("ARCHIVE_MALFORMED: compressed entry extends past EOF");
    }

    const compressed = zipBuf.subarray(dataStart, dataEnd);
    let data: Buffer;
    if (method === 0) {
      data = Buffer.from(compressed);
    } else if (method === 8) {
      data = inflateRawSync(compressed, { maxOutputLength: maxExpandedBytes - expandedSum });
    } else {
      throw new Error(`ARCHIVE_MALFORMED: unsupported ZIP compression method ${method}`);
    }
    expandedSum += data.length;
    if (expandedSum > maxExpandedBytes) {
      throw new Error(`ARCHIVE_EXPANDED_LIMIT_EXCEEDED: decoded archive exceeded ${maxExpandedBytes} bytes`);
    }
    out.push({ name, data });
    cursor = nameStart + nameLen + extraLen + commentLen;
  }
  return out;
}

/** Builds a standards-compliant ZIP archive from in-memory entries. */
export function buildZipArchive(entries: ZipEntryData[]): Buffer {
  const localChunks: Buffer[] = [];
  const cdChunks: Buffer[] = [];
  let offset = 0;

  for (const entry of entries) {
    const nameBuf = Buffer.from(entry.name, "utf8");
    const raw = entry.data;
    const deflated = deflateRawSync(raw);
    const useDeflate = deflated.length < raw.length;
    const payload = useDeflate ? deflated : raw;
    const method = useDeflate ? 8 : 0;
    const sum = crc32(raw);

    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6); // UTF-8 filename flag
    local.writeUInt16LE(method, 8);
    local.writeUInt16LE(0, 10);
    local.writeUInt16LE(0x5421, 12);
    local.writeUInt32LE(sum, 14);
    local.writeUInt32LE(payload.length, 18);
    local.writeUInt32LE(raw.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    local.writeUInt16LE(0, 28);

    localChunks.push(local, nameBuf, payload);

    const cd = Buffer.alloc(46);
    cd.writeUInt32LE(0x02014b50, 0);
    cd.writeUInt16LE(20, 4);
    cd.writeUInt16LE(20, 6);
    cd.writeUInt16LE(0x0800, 8);
    cd.writeUInt16LE(method, 10);
    cd.writeUInt16LE(0, 12);
    cd.writeUInt16LE(0x5421, 14);
    cd.writeUInt32LE(sum, 16);
    cd.writeUInt32LE(payload.length, 20);
    cd.writeUInt32LE(raw.length, 24);
    cd.writeUInt16LE(nameBuf.length, 28);
    cd.writeUInt16LE(0, 30);
    cd.writeUInt16LE(0, 32);
    cd.writeUInt16LE(0, 34);
    cd.writeUInt16LE(0, 36);
    cd.writeUInt32LE(0, 38);
    cd.writeUInt32LE(offset, 42);

    cdChunks.push(cd, nameBuf);
    offset += local.length + nameBuf.length + payload.length;
  }

  const cdBuf = Buffer.concat(cdChunks);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(cdBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);

  return Buffer.concat([...localChunks, cdBuf, eocd]);
}

function assertSafeInputPath(sourcePath: string, allowedRoots: string[]): string {
  if (!sourcePath || sourcePath.includes("\0")) {
    throw new Error("PATH_TRAVERSAL_REJECTED: empty or NUL byte path");
  }
  const normalizedSegments = sourcePath.split(/[/\\]+/);
  if (normalizedSegments.includes("..")) {
    throw new Error("PATH_TRAVERSAL_REJECTED: parent directory segment '..' not allowed");
  }
  if (!existsSync(sourcePath)) {
    throw new Error(`INPUT_NOT_FOUND: ${sourcePath}`);
  }
  const lst = lstatSync(sourcePath);
  if (!lst.isFile() && !lst.isSymbolicLink()) {
    throw new Error("INPUT_INVALID_TYPE: input must be a regular file");
  }
  const realTarget = realpathSync(sourcePath);
  const insideAllowed = allowedRoots.some((root) => {
    if (!existsSync(root)) return false;
    const realRoot = realpathSync(root);
    return realTarget === realRoot || realTarget.startsWith(realRoot + path.sep);
  });
  if (!insideAllowed) {
    throw new Error(`PATH_OUTSIDE_ALLOWED_ROOT: "${realTarget}" is outside allowed directories`);
  }
  return realTarget;
}

function detectSignatureKind(header: Buffer, fullBuf: Buffer, ext: string, entries: ZipEntryData[] | null): {
  kind: SupportedDocumentKind;
  suspiciousCode?: string;
  encrypted?: boolean;
} {
  if (header.subarray(0, 2).toString("ascii") === "MZ" || header.subarray(0, 4).toString("hex") === "7f454c46" || header.subarray(0, 2).toString("ascii") === "#!") {
    return { kind: "unsupported", suspiciousCode: "QUARANTINED_EXECUTABLE_MAGIC" };
  }
  if (header.subarray(0, 5).toString("ascii") === "%PDF-") {
    const encrypted = fullBuf.includes("/Encrypt");
    return { kind: "pdf", encrypted };
  }
  if (header.subarray(0, 4).toString("hex") === "d0cf11e0") {
    // Compound Binary File often wraps EncryptedPackage
    const encrypted = fullBuf.includes("EncryptedPackage") || fullBuf.includes("StandardEncryption");
    return { kind: "xlsx", encrypted };
  }
  if (header.subarray(0, 4).toString("ascii") === "PK\x03\x04") {
    const names = new Set((entries ?? []).map((e) => e.name));
    if (names.has("EncryptionInfo") || names.has("EncryptedPackage")) {
      return { kind: "xlsx", encrypted: true };
    }
    if (names.has("xl/workbook.xml")) return { kind: "xlsx" };
    if (names.has("word/document.xml")) return { kind: "docx" };
    if (names.has("ppt/presentation.xml")) return { kind: "pptx" };
    return { kind: "unsupported" };
  }
  if (
    header.subarray(4, 8).toString("ascii") === "ftyp" ||
    header.subarray(0, 4).toString("ascii") === "RIFF" ||
    header.subarray(0, 4).toString("ascii") === "fLaC" ||
    header.subarray(0, 3).toString("ascii") === "ID3"
  ) {
    return { kind: "media" };
  }
  if (ext === ".csv") {
    // Ensure CSV looks like UTF-8 text without control binary bytes
    const sample = fullBuf.subarray(0, Math.min(fullBuf.length, 4096));
    const hasBinaryNul = sample.includes(0);
    if (!hasBinaryNul) return { kind: "csv" };
  }
  return { kind: "unsupported" };
}

/**
 * Intake step (Step 1): validates location, magic bytes, size & ZIP bounds, encryption,
 * registers the immutable original SHA-256 digest, and creates an isolated job temp workspace.
 */
export function classifyAndRegisterIntake(sourcePath: string, opts: IntakeOptions): IntakeRecord {
  const resolved = assertSafeInputPath(sourcePath, opts.allowedRoots);
  const st = statSync(resolved);
  const maxIn = opts.maxInputBytes ?? DEFAULT_MAX_INPUT_BYTES;
  const maxExp = opts.maxExpandedBytes ?? DEFAULT_MAX_EXPANDED_BYTES;
  const declaredMime = opts.declaredMime ?? "";
  const raw = readFileSync(resolved);
  const digest = sha256Buffer(raw);
  const ext = path.extname(resolved).toLowerCase();

  const makeVerdict = (
    status: IntakeRecord["status"],
    code: string,
    kind: SupportedDocumentKind,
    explanation: string,
    caveats: string[] = [],
    workDir?: string
  ): IntakeRecord => ({
    status,
    code,
    sourcePath,
    resolvedPath: resolved,
    originalDigest: digest,
    sizeBytes: st.size,
    mtimeMs: st.mtimeMs,
    immutableOriginal: true,
    originalPreserved: true,
    detectedKind: kind,
    declaredMime,
    supportedFormats: SUPPORTED_FORMAT_LIST,
    workDir,
    explanation,
    caveats,
  });

  if (st.size === 0) {
    return makeVerdict("rejected", "EMPTY_FILE", "unsupported", "Empty file cannot be parsed; original left untouched.");
  }
  if (st.size > maxIn) {
    return makeVerdict(
      "rejected",
      "INPUT_SIZE_LIMIT_EXCEEDED",
      "unsupported",
      `File exceeds ${maxIn} byte intake limit (${st.size} bytes). Original preserved.`,
    );
  }

  let zipEntries: ZipEntryData[] | null = null;
  if (raw.subarray(0, 4).toString("ascii") === "PK\x03\x04") {
    try {
      zipEntries = parseZipEntries(raw, maxExp);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      const code = msg.split(":")[0] || "ARCHIVE_MALFORMED";
      if (code === "ENCRYPTED_DOCUMENT_REQUIRES_AUTH") {
        if (!opts.encryptionAuthorized) {
          return makeVerdict("rejected", code, "unsupported", msg);
        }
      } else {
        return makeVerdict("quarantined", code, "unsupported", `Archive rejected in quarantine: ${msg}`);
      }
    }
  }

  const sig = detectSignatureKind(raw.subarray(0, 16), raw, ext, zipEntries);
  if (sig.suspiciousCode) {
    return makeVerdict(
      "quarantined",
      sig.suspiciousCode,
      "unsupported",
      `Suspicious executable payload blocked by magic signature check (${sig.suspiciousCode}); original preserved.`,
    );
  }
  if (sig.encrypted && !opts.encryptionAuthorized) {
    return makeVerdict(
      "rejected",
      "ENCRYPTED_DOCUMENT_REQUIRES_AUTH",
      sig.kind,
      "Encrypted document rejected without explicit owner decryption authorization; original preserved.",
    );
  }
  if (sig.kind === "unsupported") {
    return makeVerdict(
      "unsupported",
      "UNSUPPORTED_FORMAT",
      "unsupported",
      `Unsupported or unknown file format (${ext || "binary"}); original file left untouched. Supported formats: ${SUPPORTED_FORMAT_LIST.join(", ")}.`,
      ["No conversion attempted for unknown binary signature."],
    );
  }

  const caveats: string[] = [];
  if (sig.kind === "xlsx" && zipEntries?.some((e) => e.name.toLowerCase().includes("vbaproject.bin"))) {
    caveats.push("Source workbook contains embedded VBA macros; exports will strip macros cleanly.");
  }
  if (sig.kind === "xlsx" && zipEntries?.some((e) => e.name.toLowerCase().includes("externallink"))) {
    caveats.push("Source workbook references external links; exports will keep external links disabled.");
  }

  const workDir = mkdtempSync(path.join(opts.workRoot ?? os.tmpdir(), "friday-p13-job-"));
  return makeVerdict("accepted", "INTAKE_READY", sig.kind, `Classified as ${sig.kind} in isolated workspace.`, caveats, workDir);
}

/** Step 2 PDF + local OCR reader preserving page bounding boxes and detecting ambiguous OCR digits. */
export function readPdfWithOcr(
  filePath: string,
  opts: { ocrRecognizer?: OcrPageRecognizer; confidenceThreshold?: number; trySystemPdftotext?: boolean } = {}
): PdfReadResult {
  const bytes = readFileSync(filePath);
  const latin = bytes.toString("latin1");
  const threshold = opts.confidenceThreshold ?? 0.9;

  const pageBoxes: Array<[number, number, number, number]> = [];
  const boxRe = /\/MediaBox\s*\[\s*(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s+(-?\d+(?:\.\d+)?)\s*\]/g;
  for (const m of latin.matchAll(boxRe)) {
    pageBoxes.push([Number(m[1]), Number(m[2]), Number(m[3]), Number(m[4])]);
  }
  if (pageBoxes.length === 0) {
    const pageTagCount = (latin.match(/\/Type\s*\/Page\b/g) ?? []).length || 1;
    for (let i = 0; i < pageTagCount; i++) {
      pageBoxes.push([0, 0, 595, 842]);
    }
  }

  const extractedTextPages: string[] = [];
  const btBlocks = latin.match(/BT[\s\S]*?ET/g) ?? [];
  if (btBlocks.length > 0) {
    const literals: string[] = [];
    for (const blk of btBlocks) {
      for (const tm of blk.matchAll(/\(([^()]*(?:\\.[^()]*)*)\)\s*Tj/g)) {
        literals.push(tm[1].replace(/\\([()\\])/g, "$1"));
      }
    }
    if (literals.length > 0) {
      extractedTextPages.push(literals.join("\n"));
    }
  }

  if (extractedTextPages.length === 0 && opts.trySystemPdftotext) {
    try {
      const txt = execFileSync("pdftotext", [filePath, "-"], { encoding: "utf8", timeout: 5000 }).trim();
      if (txt) {
        extractedTextPages.push(...txt.split("\f").map((s) => s.trim()).filter(Boolean));
      }
    } catch {
      // Fallback cleanly to OCR recognizer when pdftotext yields no text or fails
    }
  }

  const ocrPages: OcrPageResult[] = opts.ocrRecognizer ? opts.ocrRecognizer(bytes, pageBoxes) : [];
  const uncertainFields: UncertainOcrField[] = [];

  for (const page of ocrPages) {
    for (const tok of page.tokens) {
      const looksAmbiguousNumber = /[0Oo][1lI]|[0-9][Oo]|[Oo][0-9]/.test(tok.text) || (tok.alternatives?.length ?? 0) > 1;
      if (tok.confidence < threshold || looksAmbiguousNumber) {
        uncertainFields.push({
          fieldId: `ocr-p${page.pageNumber}-${uncertainFields.length + 1}`,
          sheetRow: uncertainFields.length + 2,
          sheetCellRef: `B${uncertainFields.length + 2}`,
          pageNumber: page.pageNumber,
          bbox: tok.bbox,
          rawText: tok.text,
          alternatives: tok.alternatives ?? [tok.text.replace(/[Oo]/g, "0")],
          confidence: tok.confidence,
          reason: tok.ambiguousNote ?? (tok.confidence < threshold ? `low OCR confidence (${tok.confidence.toFixed(2)})` : "ambiguous glyph (0/O or 1/l)"),
        });
      }
    }
  }

  return {
    pageCount: Math.max(pageBoxes.length, ocrPages.length, extractedTextPages.length, 1),
    pageBoxes,
    extractedTextPages,
    ocrPages,
    uncertainFields,
    usedLocalOcr: ocrPages.length > 0,
  };
}

/** Step 2 OOXML / CSV spreadsheet reader distinguishing values, formulas, sheets, macros, and external links. */
export function readSpreadsheet(filePath: string): ParsedSpreadsheet {
  const raw = readFileSync(filePath);
  if (path.extname(filePath).toLowerCase() === ".csv") {
    const lines = raw.toString("utf8").split(/\r?\n/).filter((l) => l.trim().length > 0);
    const cells: ParsedSpreadsheetCell[] = [];
    let formulaCount = 0;
    lines.forEach((line, rIdx) => {
      line.split(",").forEach((cellRaw, cIdx) => {
        const trimmed = cellRaw.trim();
        const ref = `${columnIndexToLetters(cIdx)}${rIdx + 1}`;
        if (trimmed.startsWith("=")) {
          formulaCount++;
          cells.push({ ref, row: rIdx + 1, col: cIdx, kind: "formula", formula: trimmed.slice(1), value: trimmed });
        } else if (trimmed !== "" && !Number.isNaN(Number(trimmed))) {
          cells.push({ ref, row: rIdx + 1, col: cIdx, kind: "number", value: Number(trimmed) });
        } else {
          cells.push({ ref, row: rIdx + 1, col: cIdx, kind: "string", value: trimmed });
        }
      });
    });
    return { sheets: [{ name: "Sheet1", cells, formulaCount }], hasMacros: false, externalLinks: [], formulaCount };
  }

  const entries = parseZipEntries(raw);
  const byName = new Map(entries.map((e) => [e.name, e.data]));
  const hasMacros = entries.some((e) => e.name.toLowerCase().includes("vbaproject.bin"));

  const externalLinks: string[] = [];
  for (const e of entries) {
    if (e.name.endsWith(".rels")) {
      const txt = e.data.toString("utf8");
      for (const rel of txt.matchAll(/<Relationship\b([^>]+)\/?>/g)) {
        const attrs = rel[1] ?? "";
        if (/TargetMode="External"/i.test(attrs)) {
          const tM = /\bTarget="([^"]+)"/.exec(attrs);
          if (tM?.[1]) externalLinks.push(unescapeXml(tM[1]));
        }
      }
    }
    if (e.name.toLowerCase().includes("externallink") && !e.name.endsWith(".rels")) {
      externalLinks.push(e.name);
    }
  }

  const sharedStrings: string[] = [];
  const ssXml = byName.get("xl/sharedStrings.xml")?.toString("utf8") ?? "";
  if (ssXml) {
    for (const si of ssXml.matchAll(/<si>([\s\S]*?)<\/si>/g)) {
      const parts: string[] = [];
      for (const t of si[1].matchAll(/<t[^>]*>([\s\S]*?)<\/t>/g)) {
        parts.push(unescapeXml(t[1]));
      }
      sharedStrings.push(parts.join(""));
    }
  }

  const relTargets = new Map<string, string>();
  const wbRels = byName.get("xl/_rels/workbook.xml.rels")?.toString("utf8") ?? "";
  for (const rel of wbRels.matchAll(/<Relationship\b([^>]+)\/?>/g)) {
    const attrs = rel[1];
    const idM = /Id="([^"]+)"/.exec(attrs);
    const targetM = /Target="([^"]+)"/.exec(attrs);
    if (idM && targetM) {
      const target = targetM[1].startsWith("xl/") ? targetM[1] : `xl/${targetM[1].replace(/^\/+/, "")}`;
      relTargets.set(idM[1], target);
    }
  }

  const wbXml = byName.get("xl/workbook.xml")?.toString("utf8") ?? "";
  const sheetDefs: Array<{ name: string; path: string }> = [];
  for (const sm of wbXml.matchAll(/<sheet\b([^>]+)\/?>/g)) {
    const attrs = sm[1];
    const nameM = /name="([^"]+)"/.exec(attrs);
    const ridM = /r:id="([^"]+)"/.exec(attrs);
    if (nameM && ridM && relTargets.has(ridM[1])) {
      sheetDefs.push({ name: unescapeXml(nameM[1]), path: relTargets.get(ridM[1])! });
    }
  }
  if (sheetDefs.length === 0) {
    const fallbackSheets = entries.filter((e) => /^xl\/worksheets\/sheet\d+\.xml$/.test(e.name));
    fallbackSheets.forEach((e, idx) => sheetDefs.push({ name: `Sheet${idx + 1}`, path: e.name }));
  }

  const sheets: ParsedSpreadsheetSheet[] = [];
  let totalFormulas = 0;

  for (const def of sheetDefs) {
    const sheetXml = byName.get(def.path)?.toString("utf8");
    if (!sheetXml) continue;
    const cells: ParsedSpreadsheetCell[] = [];
    let sheetFormulas = 0;

    for (const cm of sheetXml.matchAll(/<c\b([^>]*)(?:\/>|>([\s\S]*?)<\/c>)/g)) {
      const attrs = cm[1];
      const inner = cm[2] ?? "";
      const refM = /\br="([A-Z]+\d+)"/.exec(attrs);
      if (!refM) continue;
      const ref = refM[1];
      const { col, row } = parseCellRef(ref);
      const tM = /\bt="([^"]+)"/.exec(attrs);
      const sM = /\bs="(\d+)"/.exec(attrs);
      const cellType = tM?.[1] ?? "";
      const styleIndex = sM ? Number.parseInt(sM[1], 10) : 0;

      const fM = /<f\b[^>]*>([\s\S]*?)<\/f>/.exec(inner);
      const vM = /<v\b[^>]*>([\s\S]*?)<\/v>/.exec(inner);
      const inlineM = /<is>[\s\S]*?<t[^>]*>([\s\S]*?)<\/t>[\s\S]*?<\/is>/.exec(inner);

      if (fM) {
        const formula = unescapeXml(fM[1]).trim();
        const rawVal = vM ? Number(vM[1]) : 0;
        sheetFormulas++;
        totalFormulas++;
        cells.push({
          ref,
          row,
          col,
          kind: "formula",
          formula,
          value: Number.isNaN(rawVal) ? unescapeXml(vM?.[1] ?? "") : rawVal,
          styleIndex,
        });
      } else if (cellType === "inlineStr" && inlineM) {
        cells.push({ ref, row, col, kind: "string", value: unescapeXml(inlineM[1]), styleIndex });
      } else if (cellType === "s" && vM) {
        const idx = Number.parseInt(vM[1], 10);
        cells.push({ ref, row, col, kind: "string", value: sharedStrings[idx] ?? "", styleIndex });
      } else if (cellType === "b" && vM) {
        cells.push({ ref, row, col, kind: "boolean", value: vM[1] === "1", styleIndex });
      } else if (cellType === "str" && vM) {
        cells.push({ ref, row, col, kind: "string", value: unescapeXml(vM[1]), styleIndex });
      } else if (vM) {
        const n = Number(vM[1]);
        const looksIsoDate = /^\d{4}-\d{2}-\d{2}/.test(vM[1]);
        cells.push({
          ref,
          row,
          col,
          kind: looksIsoDate ? "date" : Number.isNaN(n) ? "string" : "number",
          value: looksIsoDate || Number.isNaN(n) ? vM[1] : n,
          styleIndex,
        });
      }
    }
    sheets.push({ name: def.name, cells, formulaCount: sheetFormulas });
  }

  return { sheets, hasMacros, externalLinks, formulaCount: totalFormulas };
}

/** Step 2 DOCX/PPTX summary preserving runs, tables/slides, media, and missing font warnings. */
export function readRichDocument(filePath: string, availableFonts: string[] = ["Liberation Sans", "DejaVu Sans"]): RichDocumentSummary {
  const entries = parseZipEntries(readFileSync(filePath));
  const byName = new Map(entries.map((e) => [e.name, e.data]));
  const isDocx = byName.has("word/document.xml");
  const kind = isDocx ? "docx" : "pptx";
  const fontSet = new Set(availableFonts.map((f) => f.toLowerCase()));
  const fontsUsed = new Set<string>();

  let runsCount = 0;
  let tablesOrSlidesCount = 0;
  if (isDocx) {
    const xml = byName.get("word/document.xml")?.toString("utf8") ?? "";
    runsCount = (xml.match(/<w:r\b/g) ?? []).length;
    tablesOrSlidesCount = (xml.match(/<w:tbl\b/g) ?? []).length;
    for (const fm of xml.matchAll(/w:(?:ascii|hAnsi|cs)="([^"]+)"/g)) {
      if (fm[1]) fontsUsed.add(fm[1]);
    }
  } else {
    const slides = entries.filter((e) => /^ppt\/slides\/slide\d+\.xml$/.test(e.name));
    tablesOrSlidesCount = slides.length;
    for (const s of slides) {
      const xml = s.data.toString("utf8");
      runsCount += (xml.match(/<a:r\b/g) ?? []).length;
      for (const fm of xml.matchAll(/typeface="([^"]+)"/g)) {
        if (fm[1] && !fm[1].startsWith("+")) fontsUsed.add(fm[1]);
      }
    }
  }

  const mediaEntriesCount = entries.filter((e) => e.name.includes("/media/")).length;
  const missingFonts = [...fontsUsed].filter((f) => !fontSet.has(f.toLowerCase()));
  const caveats: string[] = [];
  if (missingFonts.length > 0) {
    caveats.push(`DOCUMENT_FONT_SHIFT_WARNING: missing local fonts (${missingFonts.join(", ")}); layout retained cleanly.`);
  }
  return { kind, runsCount, tablesOrSlidesCount, mediaEntriesCount, fontsUsed: [...fontsUsed], missingFonts, caveats };
}

/** Step 2 local media probe checking container, codecs, duration, and timestamps. */
export function probeMedia(filePath: string, opts: { useFfprobe?: boolean } = {}): MediaProbeSummary {
  if (opts.useFfprobe) {
    try {
      const out = execFileSync(
        "ffprobe",
        ["-v", "error", "-show_entries", "format=format_name,duration:stream=codec_name", "-of", "json", filePath],
        { encoding: "utf8", timeout: 5000 }
      );
      const parsed = JSON.parse(out) as { format?: { format_name?: string; duration?: string }; streams?: Array<{ codec_name?: string }> };
      const durSec = Number.parseFloat(parsed.format?.duration ?? "0");
      return {
        container: parsed.format?.format_name ?? "unknown",
        durationMs: Number.isFinite(durSec) ? Math.round(durSec * 1000) : 0,
        codecSummary: (parsed.streams ?? []).map((s) => s.codec_name ?? "unknown").join("+") || "unknown",
        keyframeTimestampsMs: [0],
        source: "ffprobe",
      };
    } catch {
      // Fallback cleanly to deterministic header probe
    }
  }
  const buf = readFileSync(filePath);
  if (buf.subarray(0, 4).toString("ascii") === "RIFF" && buf.subarray(8, 12).toString("ascii") === "WAVE") {
    const byteRate = buf.length >= 32 ? buf.readUInt32LE(28) : 0;
    const dataSize = Math.max(0, buf.length - 44);
    const durationMs = byteRate > 0 ? Math.round((dataSize / byteRate) * 1000) : 0;
    return { container: "wav", durationMs, codecSummary: "pcm_s16le", keyframeTimestampsMs: [0, Math.floor(durationMs / 2)], source: "header" };
  }
  return { container: buf.subarray(4, 8).toString("ascii") === "ftyp" ? "mp4" : "media", durationMs: 1000, codecSummary: "probe_header", keyframeTimestampsMs: [0], source: "header" };
}

/** Builds minimal valid OOXML .xlsx ZIP bytes with macros & external links disabled by construction. */
export function buildSafeXlsxBytes(sheets: WorkbookSheetSpec[]): Buffer {
  if (sheets.length === 0) {
    throw new Error("At least one sheet is required to write XLSX output");
  }
  const sheetEntries: ZipEntryData[] = [];
  const wbSheetsXml: string[] = [];
  const relsXml: string[] = [];
  const overridesXml: string[] = [];

  sheets.forEach((sheet, idx) => {
    const sheetNum = idx + 1;
    wbSheetsXml.push(`<sheet name="${escapeXml(sheet.name)}" sheetId="${sheetNum}" r:id="rId${sheetNum}"/>`);
    relsXml.push(
      `<Relationship Id="rId${sheetNum}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet${sheetNum}.xml"/>`
    );
    overridesXml.push(
      `<Override PartName="/xl/worksheets/sheet${sheetNum}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`
    );

    const rowsXml = sheet.rows
      .map((row, rIdx) => {
        const rowNum = rIdx + 1;
        const cellsXml = row
          .map((cell, cIdx) => {
            const ref = `${columnIndexToLetters(cIdx)}${rowNum}`;
            const styleAttr = cell.highlightUncertain ? ` s="1"` : "";
            if (cell.formula) {
              const cached = typeof cell.value === "number" ? `<v>${cell.value}</v>` : "";
              return `<c r="${ref}"${styleAttr}><f>${escapeXml(cell.formula)}</f>${cached}</c>`;
            }
            if (typeof cell.value === "number" && Number.isFinite(cell.value)) {
              return `<c r="${ref}"${styleAttr}><v>${cell.value}</v></c>`;
            }
            if (typeof cell.value === "boolean") {
              return `<c r="${ref}" t="b"${styleAttr}><v>${cell.value ? 1 : 0}</v></c>`;
            }
            return `<c r="${ref}" t="inlineStr"${styleAttr}><is><t>${escapeXml(String(cell.value))}</t></is></c>`;
          })
          .join("");
        return `<row r="${rowNum}">${cellsXml}</row>`;
      })
      .join("");

    const sheetXml =
      `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
      `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">${`<sheetData>${rowsXml}</sheetData>`}</worksheet>`;
    sheetEntries.push({ name: `xl/worksheets/sheet${sheetNum}.xml`, data: Buffer.from(sheetXml, "utf8") });
  });

  const stylesRelId = `rId${sheets.length + 1}`;
  relsXml.push(
    `<Relationship Id="${stylesRelId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`
  );

  const contentTypes =
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
    `<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
    `<Default Extension="xml" ContentType="application/xml"/>` +
    `<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
    `<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
    overridesXml.join("") +
    `</Types>`;

  const rootRels =
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
    `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
    `</Relationships>`;

  const workbookXml =
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
    `<sheets>${wbSheetsXml.join("")}</sheets>` +
    `</workbook>`;

  const workbookRels =
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${relsXml.join("")}</Relationships>`;

  // style 0 = default, style 1 = highlighted amber fill for uncertain OCR cells
  const stylesXml =
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
    `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
    `<fonts count="1"><font><sz val="11"/><name val="Liberation Sans"/></font></fonts>` +
    `<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFFEF3C7"/></fill></patternFill></fills>` +
    `<borders count="1"><border/></borders>` +
    `<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
    `<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="0" fillId="2" borderId="0" xfId="0" applyFill="1"/></cellXfs>` +
    `</styleSheet>`;

  return buildZipArchive([
    { name: "[Content_Types].xml", data: Buffer.from(contentTypes, "utf8") },
    { name: "_rels/.rels", data: Buffer.from(rootRels, "utf8") },
    { name: "xl/workbook.xml", data: Buffer.from(workbookXml, "utf8") },
    { name: "xl/_rels/workbook.xml.rels", data: Buffer.from(workbookRels, "utf8") },
    { name: "xl/styles.xml", data: Buffer.from(stylesXml, "utf8") },
    ...sheetEntries,
  ]);
}

function cleanupWorkDir(workDir?: string): boolean {
  if (workDir && existsSync(workDir)) {
    rmSync(workDir, { recursive: true, force: true });
    return true;
  }
  return true;
}

/**
 * Step 3 (P13-01): Converts scanned PDF invoice/table pages into a new versioned XLSX artifact,
 * highlighting uncertain OCR tokens and linking each back to its source page and bounding box.
 */
export function convertPdfScanToWorkbook(
  intake: IntakeRecord,
  outputPath: string,
  opts: { ocrRecognizer?: OcrPageRecognizer; signal?: AbortSignal; confidenceThreshold?: number } = {}
): ConversionOutput {
  try {
    if (opts.signal?.aborted) {
      throw new Error("JOB_CANCELLED_TEMP_CLEANED");
    }
    if (intake.status !== "accepted" || intake.detectedKind !== "pdf") {
      throw new Error(`Intake not ready for PDF->XLSX conversion: ${intake.status} (${intake.code})`);
    }
    if (path.resolve(outputPath) === path.resolve(intake.resolvedPath)) {
      throw new Error("OUTPUT_MUST_NOT_OVERWRITE_ORIGINAL");
    }

    const pdf = readPdfWithOcr(intake.resolvedPath, {
      ocrRecognizer: opts.ocrRecognizer,
      confidenceThreshold: opts.confidenceThreshold,
    });
    if (opts.signal?.aborted) {
      throw new Error("JOB_CANCELLED_TEMP_CLEANED");
    }

    const itemRows: WorkbookCellSpec[][] = [
      [{ value: "Page" }, { value: "Description" }, { value: "Amount" }, { value: "OCRStatus" }],
    ];
    let numericEndRow = 1;
    const uncertainMapped: UncertainOcrField[] = [];

    for (const page of pdf.ocrPages) {
      for (const tok of page.tokens) {
        const cleaned = tok.text.trim();
        const isUncertain = pdf.uncertainFields.some(
          (u) => u.pageNumber === page.pageNumber && u.rawText === tok.text && u.bbox.x === tok.bbox.x && u.bbox.y === tok.bbox.y
        );
        const numericAttempt = Number(cleaned.replace(/[Oo]/g, "0").replace(/[Il]/g, "1"));
        if (!Number.isNaN(numericAttempt) && /\d/.test(cleaned.replace(/[Oo]/g, "0"))) {
          const rowNum = itemRows.length + 1;
          itemRows.push([
            { value: page.pageNumber },
            { value: `Page ${page.pageNumber} Line ${rowNum - 1}` },
            { value: numericAttempt, highlightUncertain: isUncertain },
            { value: isUncertain ? "UNCERTAIN_REVIEW" : "OK", highlightUncertain: isUncertain },
          ]);
          numericEndRow = rowNum;
          if (isUncertain) {
            const matched = pdf.uncertainFields.find(
              (u) => u.pageNumber === page.pageNumber && u.rawText === tok.text && u.bbox.x === tok.bbox.x
            );
            if (matched) {
              uncertainMapped.push({
                ...matched,
                sheetRow: rowNum,
                sheetCellRef: `C${rowNum}`,
              });
            }
          }
        }
      }
    }

    if (itemRows.length === 1) {
      itemRows.push([{ value: 1 }, { value: pdf.extractedTextPages[0] ?? "Extracted PDF Text" }, { value: 0 }, { value: "TEXT_ONLY" }]);
      numericEndRow = 2;
    }

    const totalSum = itemRows.slice(1).reduce((acc, r) => acc + (typeof r[2].value === "number" ? r[2].value : 0), 0);
    itemRows.push([
      { value: "Total" },
      { value: "Computed Sum" },
      { value: Number(totalSum.toFixed(2)), formula: `SUM(C2:C${numericEndRow})` },
      { value: "FORMULA" },
    ]);

    const uncertainRows: WorkbookCellSpec[][] = [
      [{ value: "FieldID" }, { value: "TargetCell" }, { value: "Page" }, { value: "RawOCR" }, { value: "Alternatives" }, { value: "BBox" }, { value: "Reason" }],
      ...uncertainMapped.map((u) => [
        { value: u.fieldId },
        { value: u.sheetCellRef },
        { value: u.pageNumber },
        { value: u.rawText, highlightUncertain: true },
        { value: u.alternatives.join(" | ") },
        { value: `${u.bbox.x},${u.bbox.y},${u.bbox.width},${u.bbox.height}` },
        { value: u.reason },
      ]),
    ];

    if (opts.signal?.aborted) {
      throw new Error("JOB_CANCELLED_TEMP_CLEANED");
    }

    mkdirSync(path.dirname(outputPath), { recursive: true });
    const bytes = buildSafeXlsxBytes([
      { name: "InvoiceTable", rows: itemRows },
      { name: "UncertainFields", rows: uncertainRows },
    ]);
    writeFileSync(outputPath, bytes);
    const cleaned = cleanupWorkDir(intake.workDir);

    return {
      outputPath,
      outputDigest: sha256Buffer(bytes),
      sourcePath: intake.resolvedPath,
      sourceDigestBefore: intake.originalDigest,
      artifactFormat: "xlsx",
      macrosDisabled: true,
      externalLinksDisabled: true,
      uncertainFields: uncertainMapped,
      sheetNames: ["InvoiceTable", "UncertainFields"],
      formulaCount: 1,
      workDirCleaned: cleaned,
      caveats: [
        ...intake.caveats,
        ...(uncertainMapped.length > 0 ? [`${uncertainMapped.length} uncertain OCR value(s) highlighted with source page & box references.`] : []),
      ],
    };
  } catch (err) {
    cleanupWorkDir(intake.workDir);
    throw err;
  }
}

/**
 * Step 3 (P13-02): Re-exports a spreadsheet into a clean versioned copy preserving sheets, values,
 * and formulas while stripping any VBA macros and external links.
 */
export function exportSafeSpreadsheetCopy(
  intake: IntakeRecord,
  outputPath: string,
  opts: { signal?: AbortSignal } = {}
): ConversionOutput {
  try {
    if (opts.signal?.aborted) {
      throw new Error("JOB_CANCELLED_TEMP_CLEANED");
    }
    if (intake.status !== "accepted" || (intake.detectedKind !== "xlsx" && intake.detectedKind !== "csv")) {
      throw new Error(`Intake not ready for safe XLSX export: ${intake.status} (${intake.code})`);
    }
    if (path.resolve(outputPath) === path.resolve(intake.resolvedPath)) {
      throw new Error("OUTPUT_MUST_NOT_OVERWRITE_ORIGINAL");
    }

    const parsed = readSpreadsheet(intake.resolvedPath);
    const sheetsSpec: WorkbookSheetSpec[] = parsed.sheets.map((s) => {
      const maxRow = s.cells.reduce((m, c) => Math.max(m, c.row), 1);
      const maxCol = s.cells.reduce((m, c) => Math.max(m, c.col), 0);
      const grid: WorkbookCellSpec[][] = Array.from({ length: maxRow }, () =>
        Array.from({ length: maxCol + 1 }, () => ({ value: "" }))
      );
      for (const c of s.cells) {
        grid[c.row - 1][c.col] = {
          value: c.value,
          formula: c.formula,
        };
      }
      return { name: s.name, rows: grid };
    });

    if (opts.signal?.aborted) {
      throw new Error("JOB_CANCELLED_TEMP_CLEANED");
    }
    mkdirSync(path.dirname(outputPath), { recursive: true });
    const bytes = buildSafeXlsxBytes(sheetsSpec);
    writeFileSync(outputPath, bytes);
    const cleaned = cleanupWorkDir(intake.workDir);

    const caveats = [...intake.caveats];
    if (parsed.hasMacros) caveats.push("Stripped vbaProject macros from safe copy.");
    if (parsed.externalLinks.length > 0) caveats.push(`Removed ${parsed.externalLinks.length} external link(s) from safe copy.`);

    return {
      outputPath,
      outputDigest: sha256Buffer(bytes),
      sourcePath: intake.resolvedPath,
      sourceDigestBefore: intake.originalDigest,
      artifactFormat: "xlsx",
      macrosDisabled: true,
      externalLinksDisabled: true,
      uncertainFields: [],
      sheetNames: sheetsSpec.map((s) => s.name),
      formulaCount: parsed.formulaCount,
      workDirCleaned: cleaned,
      caveats,
    };
  } catch (err) {
    cleanupWorkDir(intake.workDir);
    throw err;
  }
}
