package pl.ninozaur.terminus

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row as LayoutRow
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text as MText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.strikethrough.StrikethroughExtension
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TableCell
import org.commonmark.ext.gfm.tables.TableRow
import org.commonmark.ext.gfm.tables.TablesExtension
import org.commonmark.node.BlockQuote
import org.commonmark.node.BulletList
import org.commonmark.node.Code
import org.commonmark.node.Emphasis
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.HardLineBreak
import org.commonmark.node.Heading
import org.commonmark.node.HtmlBlock
import org.commonmark.node.HtmlInline
import org.commonmark.node.Image
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.Node
import org.commonmark.node.OrderedList
import org.commonmark.node.Paragraph
import org.commonmark.node.SoftLineBreak
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.Text as MdText
import org.commonmark.node.ThematicBreak
import org.commonmark.parser.Parser

private val parser: Parser by lazy {
  Parser.builder().extensions(listOf(TablesExtension.create(), StrikethroughExtension.create())).build()
}

fun Node.children(): List<Node> = generateSequence(firstChild) { it.next }.toList()

/** Claude's Markdown. */
@Composable
fun Markdown(text: String, modifier: Modifier = Modifier) {
  val doc = remember(text) { parser.parse(text) }
  Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) { Blocks(doc) }
}

@Composable
private fun Blocks(of: Node) {
  for (n in of.children()) Block(n)
}

@Composable
private fun Block(n: Node) {
  val scheme = MaterialTheme.colorScheme
  when (n) {
    is Heading -> MText(inline(n), style = when (n.level) {
      1 -> MaterialTheme.typography.titleLarge
      2 -> MaterialTheme.typography.titleMedium
      else -> MaterialTheme.typography.titleSmall
    }, fontWeight = FontWeight.Bold, modifier = Modifier.padding(top = 4.dp))
    is Paragraph -> MText(inline(n))
    is BulletList -> Items(n, tight = n.isTight) { "•" }
    is OrderedList -> Items(n, tight = n.isTight) { "${(n.markerStartNumber ?: 1) + it}." }
    is FencedCodeBlock -> CodeBox(n.literal.trimEnd('\n'))
    is IndentedCodeBlock -> CodeBox(n.literal.trimEnd('\n'))
    is HtmlBlock -> CodeBox(n.literal)
    is BlockQuote -> LayoutRow(Modifier.height(IntrinsicSize.Min)) {
      Box(Modifier.width(3.dp).fillMaxHeight().background(scheme.outlineVariant))
      Column(Modifier.padding(start = 10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { Blocks(n) }
    }
    is ThematicBreak -> HorizontalDivider()
    is TableBlock -> Table(n)
    else -> Blocks(n)
  }
}

@Composable
private fun Items(list: Node, tight: Boolean, marker: (Int) -> String) {
  Column(verticalArrangement = Arrangement.spacedBy(if (tight) 3.dp else 8.dp)) {
    list.children().forEachIndexed { i, item ->
      LayoutRow {
        MText(marker(i), Modifier.widthIn(min = 18.dp).padding(end = 6.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) { Blocks(item) }
      }
    }
  }
}

@Composable
private fun Table(t: TableBlock) {
  // Each row is a card of its own on a narrow screen: a wide table can't be read by scrolling sideways.
  val rows = t.children().flatMap { it.children() }.filterIsInstance<TableRow>().map { it.children() }
  if (rows.isEmpty()) return
  val columns = rows[0].size
  val scheme = MaterialTheme.colorScheme
  if (columns <= 3) {
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(scheme.surfaceContainer)) {
      rows.forEachIndexed { i, cells ->
        if (i > 0) HorizontalDivider(color = scheme.outlineVariant)
        LayoutRow(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
          cells.forEach { c ->
            MText(inline(c), Modifier.weight(1f), fontSize = 14.sp, lineHeight = 19.sp, fontWeight = if ((c as? TableCell)?.isHeader == true) FontWeight.Bold else null)
          }
        }
      }
    }
    return
  }
  val head = rows[0]
  Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
    rows.drop(1).forEach { cells ->
      Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(scheme.surfaceContainer).padding(10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        cells.forEachIndexed { i, c ->
          LayoutRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            head.getOrNull(i)?.let { MText(inline(it), Modifier.weight(1f), fontSize = 13.sp, color = scheme.onSurfaceVariant) }
            MText(inline(c), Modifier.weight(2f), fontSize = 14.sp, lineHeight = 19.sp)
          }
        }
      }
    }
  }
}

val mono = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 12.5.sp, lineHeight = 17.sp)

@Composable
fun CodeBox(text: String, modifier: Modifier = Modifier) = CodeBox(AnnotatedString(text), modifier)

@Composable
fun CodeBox(text: AnnotatedString, modifier: Modifier = Modifier) {
  Box(modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceContainer)) {
    MText(text, Modifier.horizontalScroll(rememberScrollState()).padding(10.dp), style = mono, softWrap = false)
  }
}

@Composable
private fun inline(of: Node): AnnotatedString {
  val scheme = MaterialTheme.colorScheme
  return remember(of, scheme) { buildAnnotatedString { spans(of, scheme.surfaceContainerHigh, scheme.primary) } }
}

private fun AnnotatedString.Builder.spans(of: Node, code: Color, link: Color) {
  for (n in of.children()) when (n) {
    is MdText -> append(n.literal)
    is Code -> withStyle(SpanStyle(fontFamily = FontFamily.Monospace, fontSize = 0.88f.em(), background = code)) { append(n.literal) }
    is StrongEmphasis -> withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { spans(n, code, link) }
    is Emphasis -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) { spans(n, code, link) }
    is Strikethrough -> withStyle(SpanStyle(textDecoration = TextDecoration.LineThrough)) { spans(n, code, link) }
    is Link -> if (n.destination.startsWith("http://") || n.destination.startsWith("https://")) {
      withLink(LinkAnnotation.Url(n.destination, TextLinkStyles(SpanStyle(color = link, textDecoration = TextDecoration.Underline)))) { spans(n, code, link) }
    } else spans(n, code, link) // a file on the computer
    is Image -> spans(n, code, link)
    is SoftLineBreak -> append("\n") // Claude means it: a paragraph is one line
    is HardLineBreak -> append("\n")
    is HtmlInline -> append(n.literal)
    else -> spans(n, code, link)
  }
}

private fun Float.em() = androidx.compose.ui.unit.TextUnit(this, androidx.compose.ui.unit.TextUnitType.Em)
