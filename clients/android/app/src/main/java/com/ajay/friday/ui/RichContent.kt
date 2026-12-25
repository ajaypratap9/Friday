package com.ajay.friday.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

private sealed interface MdBlock {
    data class Heading(val level: Int, val text: String) : MdBlock
    data class CodeBlock(val language: String, val code: String) : MdBlock
    data class FormulaBlock(val expr: String) : MdBlock
    data class BulletItem(val bullet: String, val text: String) : MdBlock
    data class Blockquote(val text: String) : MdBlock
    data class Table(val headers: List<String>, val rows: List<List<String>>) : MdBlock
    data object Divider : MdBlock
    data class Paragraph(val text: String) : MdBlock
}

@Composable
fun RichMarkdownContent(
    markdown: String,
    textColor: Color = InkBlack,
) {
    val blocks = remember(markdown) { parseMarkdownBlocks(markdown) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        blocks.forEach { block ->
            when (block) {
                is MdBlock.Heading -> {
                    val style = when (block.level) {
                        1 -> MaterialTheme.typography.titleMedium.copy(fontSize = 18.sp, fontWeight = FontWeight.Bold)
                        2 -> MaterialTheme.typography.titleSmall.copy(fontSize = 16.sp, fontWeight = FontWeight.Bold)
                        else -> MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                    }
                    Text(
                        text = buildInlineAnnotated(block.text),
                        color = textColor,
                        style = style,
                    )
                }

                is MdBlock.CodeBlock -> CodeBlockCard(language = block.language, code = block.code)

                is MdBlock.FormulaBlock -> FormulaCard(expression = block.expr)

                is MdBlock.BulletItem -> {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = block.bullet,
                            color = MarvelDarkRed,
                            style = MaterialTheme.typography.bodyLarge,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = buildInlineAnnotated(block.text),
                            color = textColor,
                            style = MaterialTheme.typography.bodyLarge,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                is MdBlock.Blockquote -> {
                    Surface(
                        color = Color(0xFFF8F6F6),
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(modifier = Modifier.height(IntrinsicSize.Min)) {
                            Box(
                                modifier = Modifier
                                    .width(3.dp)
                                    .fillMaxHeight()
                                    .background(MarvelRed),
                            )
                            Text(
                                text = buildInlineAnnotated(block.text),
                                color = InkMuted,
                                style = MaterialTheme.typography.bodyMedium,
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            )
                        }
                    }
                }

                is MdBlock.Table -> MarkdownTableCard(headers = block.headers, rows = block.rows)

                MdBlock.Divider -> HorizontalDivider(color = HairlineBorder, thickness = 1.dp)

                is MdBlock.Paragraph -> {
                    Text(
                        text = buildInlineAnnotated(block.text),
                        color = textColor,
                        style = MaterialTheme.typography.bodyLarge,
                    )
                }
            }
        }
    }
}

@Composable
private fun MarkdownTableCard(headers: List<String>, rows: List<List<String>>) {
    val colCount = maxOf(headers.size, rows.maxOfOrNull { it.size } ?: 0).coerceAtLeast(1)
    Surface(
        color = PureWhite,
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(1.dp, HairlineBorder),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.horizontalScroll(rememberScrollState())) {
            if (headers.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .background(MarvelSoftRed.copy(alpha = 0.65f))
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    for (c in 0 until colCount) {
                        Text(
                            text = buildInlineAnnotated(headers.getOrElse(c) { "" }),
                            color = InkBlack,
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier.width(128.dp),
                        )
                    }
                }
            }
            rows.forEachIndexed { rIdx, row ->
                HorizontalDivider(color = HairlineBorder)
                Row(
                    modifier = Modifier
                        .background(if (rIdx % 2 == 1) CanvasOffWhite else PureWhite)
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    for (c in 0 until colCount) {
                        Text(
                            text = buildInlineAnnotated(row.getOrElse(c) { "" }),
                            color = InkBlack,
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.width(128.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun CodeBlockCard(language: String, code: String) {
    val clipboard = LocalClipboardManager.current
    var copied by remember { mutableStateOf(false) }

    Surface(
        color = Color(0xFF131722),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 12.dp, end = 4.dp, top = 4.dp, bottom = 2.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = language.ifBlank { "code" }.uppercase(),
                    color = Color(0xFF9CA3AF),
                    style = MaterialTheme.typography.labelSmall,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(
                    onClick = {
                        clipboard.setText(AnnotatedString(code))
                        copied = true
                    },
                    modifier = Modifier.size(30.dp),
                ) {
                    Icon(
                        imageVector = if (copied) Icons.Rounded.Check else Icons.Rounded.ContentCopy,
                        contentDescription = "Copy code",
                        tint = if (copied) Color(0xFF34D399) else Color(0xFFD1D5DB),
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(start = 12.dp, end = 12.dp, bottom = 12.dp),
            ) {
                Text(
                    text = code,
                    color = Color(0xFFF3F4F6),
                    fontFamily = FontFamily.Monospace,
                    fontSize = 13.sp,
                    lineHeight = 19.sp,
                )
            }
        }
    }
}

@Composable
private fun FormulaCard(expression: String) {
    val pretty = remember(expression) { formatMathSymbols(expression) }
    Surface(
        color = Color(0xFFF8F9FC),
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(1.dp, HairlineBorder),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 14.dp, vertical = 10.dp),
        ) {
            Text(
                text = pretty,
                color = InkBlack,
                fontFamily = FontFamily.Serif,
                fontStyle = FontStyle.Italic,
                fontSize = 16.sp,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}

private fun parseMarkdownBlocks(raw: String): List<MdBlock> {
    val cleaned = raw.replace("\r\n", "\n")
    val lines = cleaned.split("\n")
    val out = mutableListOf<MdBlock>()
    val para = mutableListOf<String>()
    var i = 0

    fun flushPara() {
        if (para.isNotEmpty()) {
            out.add(MdBlock.Paragraph(para.joinToString("\n")))
            para.clear()
        }
    }

    fun splitTableCells(rowLine: String): List<String> =
        rowLine.trim().trim('|').split('|').map { it.trim() }

    fun isTableSeparator(rowLine: String): Boolean {
        val cells = splitTableCells(rowLine)
        return cells.isNotEmpty() && cells.all { cell -> Regex("""^:?-{2,}:?$""").matches(cell) }
    }

    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()

        if (trimmed.startsWith("```")) {
            flushPara()
            val lang = trimmed.removePrefix("```").trim()
            i++
            val codeLines = mutableListOf<String>()
            while (i < lines.size && !lines[i].trim().startsWith("```")) {
                codeLines.add(lines[i])
                i++
            }
            if (i < lines.size) i++
            out.add(MdBlock.CodeBlock(lang, codeLines.joinToString("\n")))
            continue
        }

        if (trimmed.startsWith("|") && i + 1 < lines.size && isTableSeparator(lines[i + 1])) {
            flushPara()
            val headers = splitTableCells(trimmed)
            i += 2
            val tableRows = mutableListOf<List<String>>()
            while (i < lines.size && lines[i].trim().startsWith("|")) {
                tableRows.add(splitTableCells(lines[i]))
                i++
            }
            out.add(MdBlock.Table(headers, tableRows))
            continue
        }

        if (trimmed.startsWith("$$") && trimmed.endsWith("$$") && trimmed.length > 4) {
            flushPara()
            out.add(MdBlock.FormulaBlock(trimmed.removeSurrounding("$$").trim()))
            i++
            continue
        }
        if (trimmed == "$$" || trimmed == "\\[") {
            flushPara()
            val endMarker = if (trimmed == "$$") "$$" else "\\]"
            i++
            val mathLines = mutableListOf<String>()
            while (i < lines.size && lines[i].trim() != endMarker) {
                mathLines.add(lines[i])
                i++
            }
            if (i < lines.size) i++
            out.add(MdBlock.FormulaBlock(mathLines.joinToString("\n").trim()))
            continue
        }

        when {
            trimmed == "---" || trimmed == "***" || trimmed == "___" -> {
                flushPara()
                out.add(MdBlock.Divider)
            }
            trimmed.startsWith("> ") || trimmed == ">" -> {
                flushPara()
                out.add(MdBlock.Blockquote(trimmed.removePrefix(">").trim()))
            }
            trimmed.startsWith("### ") -> {
                flushPara()
                out.add(MdBlock.Heading(3, trimmed.removePrefix("### ").trim()))
            }
            trimmed.startsWith("## ") -> {
                flushPara()
                out.add(MdBlock.Heading(2, trimmed.removePrefix("## ").trim()))
            }
            trimmed.startsWith("# ") -> {
                flushPara()
                out.add(MdBlock.Heading(1, trimmed.removePrefix("# ").trim()))
            }
            trimmed.startsWith("- ") || trimmed.startsWith("* ") -> {
                flushPara()
                out.add(MdBlock.BulletItem("•", trimmed.drop(2).trim()))
            }
            Regex("""^\d+[.)]\s+.+""").matches(trimmed) -> {
                flushPara()
                val idx = trimmed.indexOfFirst { it == ' ' }
                out.add(MdBlock.BulletItem(trimmed.substring(0, idx), trimmed.substring(idx + 1).trim()))
            }
            trimmed.isEmpty() -> flushPara()
            else -> para.add(line)
        }
        i++
    }
    flushPara()
    return if (out.isEmpty()) listOf(MdBlock.Paragraph(raw)) else out
}

private val BARE_URL_REGEX = Regex("""^https?://[^\s<>)\]]+""")

private fun buildInlineAnnotated(rawText: String): AnnotatedString = buildAnnotatedString {
    // Strip broken stray placeholder "[link]" when not followed by a URL "(https://...)"
    val text = rawText.replace(Regex("""\[link\](?!\()""", RegexOption.IGNORE_CASE), "").trim()
    val linkStyles = TextLinkStyles(
        style = SpanStyle(
            color = MarvelRed,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
        )
    )
    var idx = 0
    while (idx < text.length) {
        when {
            text[idx] == '[' -> {
                val closeBracket = text.indexOf(']', idx + 1)
                if (closeBracket > idx + 1 && closeBracket + 1 < text.length && text[closeBracket + 1] == '(') {
                    val closeParen = text.indexOf(')', closeBracket + 2)
                    if (closeParen > closeBracket + 2) {
                        val labelRaw = text.substring(idx + 1, closeBracket).trim()
                        val urlRaw = text.substring(closeBracket + 2, closeParen).trim()
                        if (urlRaw.startsWith("http://") || urlRaw.startsWith("https://")) {
                            val displayLabel = if (labelRaw.equals("link", ignoreCase = true) || labelRaw.isBlank()) {
                                urlRaw.removePrefix("https://").removePrefix("http://").substringBefore('/').ifBlank { urlRaw }
                            } else {
                                labelRaw
                            }
                            withLink(LinkAnnotation.Url(url = urlRaw, styles = linkStyles)) {
                                append(displayLabel)
                            }
                            idx = closeParen + 1
                            continue
                        }
                    }
                }
                append('[')
                idx++
            }
            (text.startsWith("https://", idx) || text.startsWith("http://", idx)) -> {
                val m = BARE_URL_REGEX.find(text.substring(idx))
                if (m != null) {
                    val rawUrl = m.value.trimEnd('.', ',', ';', ':')
                    withLink(LinkAnnotation.Url(url = rawUrl, styles = linkStyles)) {
                        append(rawUrl)
                    }
                    idx += rawUrl.length
                } else {
                    append(text[idx])
                    idx++
                }
            }
            text.startsWith("**", idx) -> {
                val end = text.indexOf("**", idx + 2)
                if (end > idx + 2) {
                    val inner = text.substring(idx + 2, end).let { s ->
                        if (s.startsWith("$") && s.endsWith("$") && s.length > 2) {
                            formatMathSymbols(s.removeSurrounding("$"))
                        } else {
                            s.replace(Regex("""\$([^$\n]+)\$""")) { m -> formatMathSymbols(m.groupValues[1]) }
                        }
                    }
                    withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                        append(inner)
                    }
                    idx = end + 2
                } else {
                    append("**")
                    idx += 2
                }
            }
            text.startsWith("~~", idx) -> {
                val end = text.indexOf("~~", idx + 2)
                if (end > idx + 2) {
                    withStyle(SpanStyle(textDecoration = TextDecoration.LineThrough, color = InkMuted)) {
                        append(text.substring(idx + 2, end))
                    }
                    idx = end + 2
                } else {
                    append("~~")
                    idx += 2
                }
            }
            text[idx] == '*' && idx + 1 < text.length && text[idx + 1] != '*' && text[idx + 1] != ' ' -> {
                val end = text.indexOf('*', idx + 1)
                if (end > idx + 1 && !text.substring(idx + 1, end).contains('\n')) {
                    withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                        append(text.substring(idx + 1, end))
                    }
                    idx = end + 1
                } else {
                    append('*')
                    idx++
                }
            }
            text[idx] == '`' -> {
                val end = text.indexOf('`', idx + 1)
                if (end > idx + 1) {
                    withStyle(
                        SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            background = MarvelSoftRed,
                            color = MarvelDarkRed,
                            fontSize = 13.sp,
                        )
                    ) {
                        append(" ${text.substring(idx + 1, end)} ")
                    }
                    idx = end + 1
                } else {
                    append('`')
                    idx++
                }
            }
            text[idx] == '$' && idx + 1 < text.length && text[idx + 1] != '$' -> {
                val end = text.indexOf('$', idx + 1)
                if (end > idx + 1 && !text.substring(idx + 1, end).contains('\n')) {
                    withStyle(
                        SpanStyle(
                            fontFamily = FontFamily.Serif,
                            fontStyle = FontStyle.Italic,
                            fontWeight = FontWeight.Medium,
                            color = MarvelDarkRed,
                        )
                    ) {
                        append(formatMathSymbols(text.substring(idx + 1, end)))
                    }
                    idx = end + 1
                } else {
                    append('$')
                    idx++
                }
            }
            else -> {
                append(text[idx])
                idx++
            }
        }
    }
}

private fun formatMathSymbols(raw: String): String {
    var s = raw
        .replace(Regex("""\\frac\{([^{}]+)\}\{([^{}]+)\}"""), "($1)/($2)")
        .replace(Regex("""\\sqrt\{([^{}]+)\}"""), "√($1)")
    val map = mapOf(
        "\\times" to "×",
        "\\cdot" to "·",
        "\\div" to "÷",
        "\\pm" to "±",
        "\\leq" to "≤",
        "\\le" to "≤",
        "\\geq" to "≥",
        "\\ge" to "≥",
        "\\neq" to "≠",
        "\\approx" to "≈",
        "\\sum" to "∑",
        "\\prod" to "∏",
        "\\int" to "∫",
        "\\infty" to "∞",
        "\\pi" to "π",
        "\\alpha" to "α",
        "\\beta" to "β",
        "\\gamma" to "γ",
        "\\delta" to "δ",
        "\\Delta" to "Δ",
        "\\theta" to "θ",
        "\\lambda" to "λ",
        "\\sigma" to "σ",
        "\\Omega" to "Ω",
        "\\omega" to "ω",
        "\\rightarrow" to "→",
        "\\to" to "→",
        "^2" to "²",
        "^3" to "³",
        "^0" to "⁰",
        "^1" to "¹",
    )
    map.forEach { (k, v) -> s = s.replace(k, v) }
    return s.trim()
}
