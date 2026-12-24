import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import {
  buildSafeXlsxBytes,
  buildZipArchive,
  classifyAndRegisterIntake,
  convertPdfScanToWorkbook,
  exportSafeSpreadsheetCopy,
  parseZipEntries,
  probeMedia,
  readRichDocument,
  readSpreadsheet,
  sha256File,
  type OcrPageResult,
} from "../jobs/intake.ts";
import { rollbackGeneratedArtifact, verifyConvertedArtifact } from "../jobs/verify.ts";

function buildSyntheticPdfBytes(pages: Array<{ textLines: string[]; mediaBox?: [number, number, number, number] }>): Buffer {
  const chunks: string[] = ["%PDF-1.4\n"];
  pages.forEach((p, idx) => {
    const box = p.mediaBox ?? [0, 0, 595, 842];
    const body = p.textLines.map((line) => `(${line.replace(/[()\\]/g, "\\$&")}) Tj`).join("\n");
    chunks.push(
      `${idx + 1} 0 obj\n<< /Type /Page /MediaBox [${box.join(" ")}] >>\nstream\nBT\n${body}\nET\nendstream\nendobj\n`
    );
  });
  chunks.push("%%EOF\n");
  return Buffer.from(chunks.join(""), "latin1");
}

test("P13-01 & Reproducible Drill: two-page synthetic scanned invoice converts to XLSX with uncertain OCR page/box backlinks and untouched original", () => {
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), "friday-p13-01-"));
  try {
    const sourcePdf = path.join(tmpDir, "scanned-invoice-2page.pdf");
    const outputXlsx = path.join(tmpDir, "out", "invoice-v1.xlsx");

    writeFileSync(
      sourcePdf,
      buildSyntheticPdfBytes([
        { textLines: ["Page 1 Scan Only"], mediaBox: [0, 0, 595, 842] },
        { textLines: ["Page 2 Scan Only"], mediaBox: [0, 0, 595, 842] },
      ])
    );

    const intake = classifyAndRegisterIntake(sourcePdf, { allowedRoots: [tmpDir], workRoot: tmpDir });
    assert.equal(intake.status, "accepted");
    assert.equal(intake.detectedKind, "pdf");

    const fakeLocalOcr = (_bytes: Buffer, boxes: Array<[number, number, number, number]>): OcrPageResult[] => {
      assert.equal(boxes.length, 2);
      return [
        {
          pageNumber: 1,
          mediaBox: boxes[0],
          textLines: ["Widget Hosting 1200"],
          tokens: [
            { text: "1200", confidence: 0.99, bbox: { x: 420, y: 210, width: 64, height: 18 } },
          ],
        },
        {
          pageNumber: 2,
          mediaBox: boxes[1],
          textLines: ["Domain Renewal 8O0 (ambiguous zero/O)"],
          tokens: [
            {
              text: "8O0",
              confidence: 0.62,
              bbox: { x: 422, y: 340, width: 52, height: 18 },
              alternatives: ["800", "880"],
              ambiguousNote: "OCR confused 0 and O on skewed scan crop",
            },
          ],
        },
      ];
    };

    const conversion = convertPdfScanToWorkbook(intake, outputXlsx, { ocrRecognizer: fakeLocalOcr });
    assert.equal(conversion.workDirCleaned, true);
    if (intake.workDir) {
      assert.equal(existsSync(intake.workDir), false, "temporary job workspace must be cleaned up");
    }
    assert.equal(conversion.uncertainFields.length, 1);
    assert.equal(conversion.uncertainFields[0].pageNumber, 2);
    assert.deepEqual(conversion.uncertainFields[0].bbox, { x: 422, y: 340, width: 52, height: 18 });

    const manifest = verifyConvertedArtifact(intake, conversion, {
      sourceRevision: "invoice-fixture-v1",
      expectedMinFormulas: 1,
    });
    assert.equal(manifest.verified, true, `unexpected findings: ${manifest.validationFindings.join("; ")}`);
    assert.equal(manifest.originalUntouched, true);
    assert.equal(manifest.sourceDigestBefore, manifest.sourceDigestAfter);
    assert.equal(manifest.macrosDisabled, true);
    assert.equal(manifest.externalLinksDisabled, true);
    assert.equal(manifest.uncertainLinksValid, true);
    assert.equal(manifest.recomputedTotals.length, 1);
    assert.equal(manifest.recomputedTotals[0].recomputedValue, 2000);
    assert.equal(manifest.recomputedTotals[0].matched, true);

    // Reopening from disk verifies styled uncertain cell highlight & UncertainFields sheet.
    const reopened = readSpreadsheet(outputXlsx);
    assert.deepEqual(reopened.sheets.map((s) => s.name), ["InvoiceTable", "UncertainFields"]);
    const uncertainCell = reopened.sheets[0].cells.find((c) => c.ref === "C3");
    assert.equal(uncertainCell?.styleIndex, 1, "uncertain OCR digit must carry amber highlight style");

    // Verify rollback removes ONLY generated output while keeping source digest intact.
    const rb = rollbackGeneratedArtifact(manifest);
    assert.equal(rb.removedOutput, true);
    assert.equal(rb.originalIntact, true);
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
});

test("P13-02: spreadsheet export preserves formulas & sheets, strips macros & external links, and verifies totals after reopen", () => {
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), "friday-p13-02-"));
  try {
    const srcXlsx = path.join(tmpDir, "budget-with-macros.xlsx");
    const safeOut = path.join(tmpDir, "budget-safe-copy.xlsx");

    const baseXlsx = buildSafeXlsxBytes([
      {
        name: "Summary",
        rows: [
          [{ value: "Category" }, { value: "Cost" }],
          [{ value: "VPS" }, { value: 450 }],
          [{ value: "Backups" }, { value: 150 }],
          [{ value: "Total" }, { value: 600, formula: "SUM(B2:B3)" }],
        ],
      },
      {
        name: "Notes",
        rows: [[{ value: "Q1 Personal Infra" }], [{ value: "Keep within budget" }]],
      },
    ]);

    // Inject synthetic VBA macro binary & External relationship into source workbook to verify stripping.
    const baseEntries = [
      ...parseZipEntries(baseXlsx),
      { name: "xl/vbaProject.bin", data: Buffer.from("FAKE_VBA_MACRO_PAYLOAD", "utf8") },
      {
        name: "xl/_rels/externalLink1.xml.rels",
        data: Buffer.from(
          `<Relationships><Relationship Id="rId1" Target="https://evil.example/leak.xlsx" TargetMode="External"/></Relationships>`,
          "utf8"
        ),
      },
    ];
    writeFileSync(srcXlsx, buildZipArchive(baseEntries));

    const intake = classifyAndRegisterIntake(srcXlsx, { allowedRoots: [tmpDir], workRoot: tmpDir });
    assert.equal(intake.status, "accepted");
    assert.equal(intake.detectedKind, "xlsx");
    assert.ok(intake.caveats.some((c) => c.toLowerCase().includes("macro")));

    const conv = exportSafeSpreadsheetCopy(intake, safeOut);
    const manifest = verifyConvertedArtifact(intake, conv, { expectedMinFormulas: 1 });
    assert.equal(manifest.verified, true);
    assert.equal(manifest.originalUntouched, true);
    assert.equal(manifest.macrosDisabled, true);
    assert.equal(manifest.externalLinksDisabled, true);
    assert.equal(manifest.sheetCount, 2);
    assert.equal(manifest.formulaCount, 1);
    assert.equal(manifest.recomputedTotals[0].recomputedValue, 600);

    // Source workbook on disk still has its exact original macros & digest untouched.
    const srcParsed = readSpreadsheet(srcXlsx);
    assert.equal(srcParsed.hasMacros, true);
    assert.equal(srcParsed.externalLinks.length, 1);
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
});

test("P13-03 & Negative Security Checks: unknown format, encrypted docs, executable spoofing, zip traversal, and cancel cleanup", () => {
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), "friday-p13-03-"));
  try {
    // 1. Unknown proprietary binary format (.qxp) preserves original and explains supported formats honestly.
    const unknownFile = path.join(tmpDir, "legacy-design.qxp");
    const unknownBytes = Buffer.from("MMXPR3_PROPRIETARY_BINARY_DATA_12345", "utf8");
    writeFileSync(unknownFile, unknownBytes);
    const digestBefore = sha256File(unknownFile);

    const unsupported = classifyAndRegisterIntake(unknownFile, { allowedRoots: [tmpDir], declaredMime: "application/x-quark" });
    assert.equal(unsupported.status, "unsupported");
    assert.equal(unsupported.code, "UNSUPPORTED_FORMAT");
    assert.equal(unsupported.originalPreserved, true);
    assert.ok(unsupported.supportedFormats.includes("xlsx"));
    assert.equal(sha256File(unknownFile), digestBefore, "original bytes must remain identical");

    // 2. Executable masquerading as .pdf must be quarantined cleanly.
    const spoofedPdf = path.join(tmpDir, "spoofed.pdf");
    writeFileSync(spoofedPdf, Buffer.from("\x7fELF\x02\x01\x01\x00FAKE_BINARY", "latin1"));
    const quarantined = classifyAndRegisterIntake(spoofedPdf, { allowedRoots: [tmpDir], declaredMime: "application/pdf" });
    assert.equal(quarantined.status, "quarantined");
    assert.equal(quarantined.code, "QUARANTINED_EXECUTABLE_MAGIC");

    // 3. Encrypted PDF without authorization fails closed.
    const encryptedPdf = path.join(tmpDir, "locked.pdf");
    writeFileSync(encryptedPdf, Buffer.from("%PDF-1.5\n1 0 obj\n<< /Encrypt 2 0 R >>\n%%EOF\n", "latin1"));
    const encRes = classifyAndRegisterIntake(encryptedPdf, { allowedRoots: [tmpDir] });
    assert.equal(encRes.status, "rejected");
    assert.equal(encRes.code, "ENCRYPTED_DOCUMENT_REQUIRES_AUTH");

    // 4. Path traversal and outside-allowed-root access rejected.
    assert.throws(() => classifyAndRegisterIntake(`${tmpDir}/../etc/passwd`, { allowedRoots: [tmpDir] }), /PATH_TRAVERSAL_REJECTED/);
    assert.throws(() => classifyAndRegisterIntake("/etc/passwd", { allowedRoots: [tmpDir] }), /PATH_OUTSIDE_ALLOWED_ROOT/);

    // 5. DOCX missing font emits layout caveat cleanly & WAV probe reads duration.
    const docxPath = path.join(tmpDir, "brief.docx");
    writeFileSync(
      docxPath,
      buildZipArchive([
        { name: "[Content_Types].xml", data: Buffer.from("<Types/>", "utf8") },
        {
          name: "word/document.xml",
          data: Buffer.from(`<w:document><w:body><w:tbl/><w:p><w:r><w:rPr><w:rFonts w:ascii="CustomBrandSans"/></w:rPr><w:t>Hello</w:t></w:r></w:p></w:body></w:document>`, "utf8"),
        },
      ])
    );
    const rich = readRichDocument(docxPath);
    assert.equal(rich.kind, "docx");
    assert.equal(rich.tablesOrSlidesCount, 1);
    assert.deepEqual(rich.missingFonts, ["CustomBrandSans"]);

    const wavPath = path.join(tmpDir, "clip.wav");
    const wav = Buffer.alloc(44 + 16000);
    wav.write("RIFF", 0, "ascii");
    wav.write("WAVE", 8, "ascii");
    wav.writeUInt32LE(32000, 28); // 32KB/sec -> 16KB = 500ms
    writeFileSync(wavPath, wav);
    const media = probeMedia(wavPath);
    assert.equal(media.container, "wav");
    assert.equal(media.durationMs, 500);

    // 6. Cancellation deletes temp workspace immediately and leaves no artifact.
    const cancelPdf = path.join(tmpDir, "cancel.pdf");
    writeFileSync(cancelPdf, buildSyntheticPdfBytes([{ textLines: ["Cancel test"] }]));
    const cancelIntake = classifyAndRegisterIntake(cancelPdf, { allowedRoots: [tmpDir], workRoot: tmpDir });
    assert.equal(cancelIntake.status, "accepted");
    const ac = new AbortController();
    ac.abort();
    const abortOut = path.join(tmpDir, "aborted.xlsx");
    assert.throws(() => convertPdfScanToWorkbook(cancelIntake, abortOut, { signal: ac.signal }), /JOB_CANCELLED_TEMP_CLEANED/);
    assert.equal(existsSync(abortOut), false);
    if (cancelIntake.workDir) {
      assert.equal(existsSync(cancelIntake.workDir), false);
    }
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
});
