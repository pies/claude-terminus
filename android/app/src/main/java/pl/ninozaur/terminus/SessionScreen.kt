package pl.ninozaur.terminus

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.util.Base64
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row as LayoutRow
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SmallFloatingActionButton
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import java.io.ByteArrayOutputStream
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionScreen(hub: Hub, ref: SessionRef, onBack: () -> Unit) {
  val c = remember(ref) { hub.conversation(ref) }
  DisposableEffect(c) { onDispose { hub.close(c); hub.looking(ref.computer, null) } }
  val shown by c.shown.collectAsStateWithLifecycle()
  val s = shown.state
  val owner = LocalLifecycleOwner.current
  LaunchedEffect(s?.id, shown.online) { // the notices of what one looks at are no news
    val id = s?.id ?: return@LaunchedEffect
    owner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
      hub.looking(ref.computer, id)
      try {
        awaitCancellation()
      } finally {
        hub.looking(ref.computer, null)
      }
    }
  }
  val scope = rememberCoroutineScope()
  val snack = remember { SnackbarHostState() }
  val run = { what: suspend () -> Unit ->
    scope.launch {
      try {
        what()
      } catch (e: IOException) {
        snack.showSnackbar(e.message ?: "That did not work")
      }
    }
    Unit
  }
  val list = rememberLazyListState()
  val rows = remember(shown.items) { shown.items.filter { it.row.tool?.let { t -> t.name in STEPS && !t.error } != true }.asReversed() }
  // The list is upside down, so that it stays at its end by itself, and earlier rows move nothing.
  LaunchedEffect(list, c) {
    snapshotFlow { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 8 && c.shown.value.past > 0 && list.layoutInfo.totalItemsCount > 0 && !shown.reading }
      .collect { if (it) c.more() }
  }
  // A new row at the end would leave the view at the one before: it follows, unless the user reads further up.
  val stick = remember(c) { mutableStateOf(true) }
  LaunchedEffect(list, c) {
    snapshotFlow { list.isScrollInProgress }.collect { if (!it) stick.value = list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset < 100 }
  }
  LaunchedEffect(rows.firstOrNull()?.id) { if (stick.value) list.requestScrollToItem(0) }
  val keyboard = LocalSoftwareKeyboardController.current
  val away by remember { derivedStateOf { list.firstVisibleItemIndex > 2 } }

  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    topBar = {
      TopAppBar(
        navigationIcon = { IconButton(onClick = onBack) { MIcon(painterResource(R.drawable.ic_back), "Back") } },
        title = {
          Column {
            MText(s?.title?.ifEmpty { null } ?: "New session", maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.titleMedium)
            val sub = listOfNotNull(
              s?.cwd?.trimEnd('/')?.substringAfterLast('/'), s?.model?.let { modelName(it) },
              if (s != null && s.contextSize > 0 && s.context > 0) "${100L * s.context / s.contextSize}% context" else null,
            ).joinToString(" · ")
            MText(if (!shown.online && s != null) "Connecting…" else sub, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
          }
        },
      )
    },
    bottomBar = {
      Column(Modifier.background(MaterialTheme.colorScheme.background).windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))) {
        if (s != null) Progress(s)
        PromptBar(ref, s, enabled = s != null, onStop = { run { c.does("interrupt") } }) { text, images, done ->
          run {
            c.send(text, images)
            done()
            keyboard?.hide()
            stick.value = true
            list.requestScrollToItem(0)
          }
        }
      }
    },
  ) { pad ->
    Box(Modifier.fillMaxSize().padding(pad)) {
      if (shown.error != null && rows.isEmpty()) MText(shown.error!!, Modifier.align(Alignment.Center).padding(32.dp), color = MaterialTheme.colorScheme.error)
      else if (s == null) CircularProgressIndicator(Modifier.align(Alignment.Center))
      SelectionContainer {
        LazyColumn(Modifier.fillMaxSize(), state = list, reverseLayout = true, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp)) {
          items(rows, { it.id }, { kind(it.row) }) { RowView(it.row, s?.cwd.orEmpty(), c, run) }
          if (shown.past > 0) item("past") {
            Box(Modifier.fillMaxWidth().padding(12.dp), Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) }
          }
        }
      }
      if (away) SmallFloatingActionButton(onClick = { stick.value = true; list.requestScrollToItem(0) }, Modifier.align(Alignment.BottomEnd).padding(12.dp)) {
        MIcon(painterResource(R.drawable.ic_end), "To the end")
      }
    }
  }
}

/** The tools that keep the list of steps: Progress shows it. */
private val STEPS = setOf("TodoWrite", "TaskCreate", "TaskUpdate", "TaskList")

/** claude-opus-5-6[1m] is Opus 5.6. */
fun modelName(id: String): String {
  val m = Regex("claude-([a-z]+)-(\\d+)(?:-(\\d{1,2}))?(?!\\d)").find(id) ?: return id
  val (name, major, minor) = m.destructured
  return name.replaceFirstChar { it.uppercase() } + " " + major + if (minor.isEmpty()) "" else ".$minor"
}

private fun kind(r: Row) = when {
  r.prompt != null -> 0
  r.text != null -> 1
  r.tool != null -> 2
  r.request != null -> 3
  else -> 4
}

/** What Claude does now, and its list of steps: a tap shows all of them. */
@Composable
private fun Progress(s: State) {
  val todos = s.todos?.get("").orEmpty()
  val step = stepOf(todos)
  val steps = step != null && (s.busy || step.done < step.count)
  val background = s.background.orEmpty()
  val text = progress(s)
  if (!s.busy && !steps && background.isEmpty() && s.state != "error") return
  var open by rememberSaveable { mutableStateOf(false) }
  val scheme = MaterialTheme.colorScheme
  Column(Modifier.fillMaxWidth().clickable(enabled = steps || background.isNotEmpty()) { open = !open }.animateContentSize()) {
    HorizontalDivider(color = scheme.outlineVariant)
    if (open) Column(Modifier.heightIn(max = 260.dp).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
      if (steps) for (t in todos) LayoutRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        when (t.status) {
          "completed" -> MIcon(painterResource(R.drawable.ic_check), "Done", Modifier.size(18.dp), tint = Shades.good)
          "in_progress" -> Box(Modifier.size(18.dp), Alignment.Center) { CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp) }
          else -> MText("○", Modifier.size(18.dp), color = scheme.outline, fontSize = 14.sp)
        }
        MText(t.subject, style = MaterialTheme.typography.bodyMedium, color = if (t.status == "completed") scheme.onSurfaceVariant else scheme.onSurface, fontWeight = if (t.status == "in_progress") FontWeight.Bold else null)
      }
      for (t in background) MText("In the background: ${t.text}", style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
    }
    LayoutRow(Modifier.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
      if (s.state == "working") CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
      MText(text, Modifier.weight(1f), maxLines = if (s.state == "error") 4 else 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = when (s.state) {
        "waiting" -> Shades.waiting
        "error" -> scheme.error
        else -> scheme.onSurfaceVariant
      })
      if (steps) MText("${step.done}/${step.count}", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
    }
    if (steps) LinearProgressIndicator({ step.done.toFloat() / step.count }, Modifier.fillMaxWidth(), drawStopIndicator = {})
  }
}

@Composable
private fun PromptBar(ref: SessionRef, s: State?, enabled: Boolean, onStop: () -> Unit, onSend: (String, List<String>, () -> Unit) -> Unit) {
  val context = LocalContext.current
  val scope = rememberCoroutineScope()
  val drafts = remember { context.getSharedPreferences("drafts", Context.MODE_PRIVATE) }
  val draft = "${ref.computer}/${ref.key}"
  var text by rememberSaveable(draft) { mutableStateOf(drafts.getString(draft, "").orEmpty()) }
  var images by remember(draft) { mutableStateOf(emptyList<String>()) }
  var sending by remember(draft) { mutableStateOf(false) }
  val set = { t: String ->
    text = t
    drafts.edit().apply { if (t.isBlank()) remove(draft) else putString(draft, t) }.apply()
  }
  val pick = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(5)) { all ->
    scope.launch { images = images + all.mapNotNull { picture(context, it) } }
  }
  if (images.isNotEmpty()) LayoutRow(Modifier.padding(horizontal = 12.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    images.forEachIndexed { i, img ->
      Box(Modifier.clickable { images = images.filterIndexed { j, _ -> j != i } }) {
        Picture(img, Modifier.size(56.dp))
        MIcon(painterResource(R.drawable.ic_close), "Remove", Modifier.align(Alignment.TopEnd).size(18.dp).background(MaterialTheme.colorScheme.surface, RoundedCornerShape(9.dp)))
      }
    }
  }
  LayoutRow(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
    IconButton(onClick = { pick.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }, enabled = enabled) { MIcon(painterResource(R.drawable.ic_picture), "Add a picture") }
    TextField(
      text, set, Modifier.weight(1f), enabled = enabled, maxLines = 7, placeholder = { MText("Tell Claude…") },
      keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences), shape = RoundedCornerShape(24.dp),
      colors = TextFieldDefaults.colors(focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent, disabledIndicatorColor = Color.Transparent),
    )
    val empty = text.isBlank() && images.isEmpty()
    if (empty && s?.busy == true) FilledIconButton(onClick = onStop) { MIcon(painterResource(R.drawable.ic_stop), "Stop Claude") }
    else FilledIconButton(onClick = {
      sending = true
      scope.launch {
        onSend(text.trim(), images) { set(""); images = emptyList(); sending = false }
        kotlinx.coroutines.delay(24_000) // it failed: the text stays, to try again
        sending = false
      }
    }, enabled = enabled && !empty && !sending) {
      if (sending) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else MIcon(painterResource(R.drawable.ic_send), "Send")
    }
  }
}

/** A picture from the phone as base64, not larger than Claude looks at. */
private suspend fun picture(context: Context, uri: Uri): String? = withContext(Dispatchers.IO) {
  runCatching {
    val b = ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { d, info, _ ->
      d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
      val by = 1568f / maxOf(info.size.width, info.size.height)
      if (by < 1) d.setTargetSize((info.size.width * by).toInt().coerceAtLeast(1), (info.size.height * by).toInt().coerceAtLeast(1))
    }
    ByteArrayOutputStream().also { b.compress(Bitmap.CompressFormat.JPEG, 88, it) }.toByteArray().let { Base64.encodeToString(it, Base64.NO_WRAP) }
  }.getOrNull()
}

@Composable
private fun Picture(data: String, modifier: Modifier = Modifier) {
  val image = remember(data) {
    runCatching {
      val bytes = Base64.decode(data, Base64.DEFAULT)
      val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
      BitmapFactory.decodeByteArray(bytes, 0, bytes.size, size)
      val by = maxOf(1, maxOf(size.outWidth, size.outHeight) / 1200)
      BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = by })?.asImageBitmap()
    }.getOrNull()
  } ?: return
  Image(image, null, modifier.clip(RoundedCornerShape(8.dp)))
}

// --- the conversation --------------------------------------------------------------------

@Composable
private fun RowView(r: Row, cwd: String, c: Conversation, run: (suspend () -> Unit) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  when {
    r.prompt != null -> Column(Modifier.fillMaxWidth().padding(top = 14.dp, bottom = 6.dp), horizontalAlignment = Alignment.End) {
      Column(Modifier.widthIn(max = 330.dp).clip(RoundedCornerShape(16.dp)).background(scheme.secondaryContainer).padding(horizontal = 14.dp, vertical = 9.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        r.prompt.images.orEmpty().forEach { Picture(it) }
        if (r.prompt.text.isNotEmpty()) MText(r.prompt.text, color = scheme.onSecondaryContainer)
      }
    }
    r.text != null -> Markdown(r.text.text, Modifier.fillMaxWidth().padding(vertical = 6.dp))
    r.tool != null -> ToolView(r.tool, cwd)
    r.shell != null -> Column(Modifier.padding(vertical = 6.dp)) {
      CodeBox(listOfNotNull("! " + r.shell.command, r.shell.out?.ifEmpty { null }, r.shell.err?.ifEmpty { null }).joinToString("\n").takeLast(20_000))
    }
    r.request != null -> RequestView(r.request, cwd, c, run)
    r.note != null -> MText(r.note.text, Modifier.fillMaxWidth().padding(vertical = 6.dp), style = MaterialTheme.typography.bodySmall, color = if (r.note.error) scheme.error else scheme.onSurfaceVariant)
  }
}

fun JsonObject?.str(vararg names: String): String {
  for (n in names) (this?.get(n) as? JsonPrimitive)?.contentOrNull?.takeIf { it.isNotEmpty() }?.let { return it }
  return ""
}

fun short(path: String, cwd: String) = if (cwd.isNotEmpty()) path.removePrefix(cwd.trimEnd('/') + "/") else path

/** A few words on what the call is about, as claude.Activity.Summary. */
fun summary(t: Tool, cwd: String): String {
  val i = t.input
  if (t.name == "Bash") return i.str("description", "command").lineSequence().first()
  i.str("file_path", "notebook_path", "path").ifEmpty { null }?.let { return short(it, cwd) }
  i.str("pattern", "url", "query", "description", "subject", "skill", "prompt").ifEmpty { null }?.let { return it.lineSequence().first() }
  return i?.entries?.sortedBy { it.key }?.firstNotNullOfOrNull { (_, v) -> (v as? JsonPrimitive)?.takeIf { it.isString }?.content?.ifEmpty { null } }?.lineSequence()?.first().orEmpty()
}

private const val MOST = 12_000 // letters of a result: more takes too long to lay out

@Composable
private fun ToolView(t: Tool, cwd: String) {
  var open by rememberSaveable(t.id) { mutableStateOf(false) }
  val scheme = MaterialTheme.colorScheme
  Column(Modifier.fillMaxWidth()) {
    LayoutRow(
      Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { open = !open }.padding(vertical = 5.dp),
      verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
      Box(Modifier.size(16.dp), Alignment.Center) {
        when {
          !t.done -> CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
          t.error -> MIcon(painterResource(R.drawable.ic_fail), "Failed", tint = scheme.error)
          else -> MIcon(painterResource(R.drawable.ic_check), "Done", tint = scheme.outline)
        }
      }
      MText(buildAnnotatedString {
        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(toolName(t.name)) }
        append("  " + summary(t, cwd))
      }, Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 13.sp, color = scheme.onSurfaceVariant)
      val lines = t.changes.orEmpty().flatMap { it.hunks.orEmpty() }.flatMap { it.lines.orEmpty() }
      if (lines.isNotEmpty()) MText("+${lines.count { it.startsWith("+") }} −${lines.count { it.startsWith("-") }}", fontSize = 12.sp, color = scheme.onSurfaceVariant)
    }
    if (open) Column(Modifier.padding(start = 24.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
      if (t.name.startsWith("mcp__")) MText(t.name, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
      val detail = when (t.name) {
        "Bash" -> "$ " + t.input.str("command")
        "Edit", "Write", "MultiEdit", "Read" -> ""
        "Agent", "Task" -> t.input.str("prompt")
        else -> t.input?.entries?.joinToString("\n") { (k, v) -> "$k: " + ((v as? JsonPrimitive)?.contentOrNull ?: v.toString()) }.orEmpty()
      }
      if (detail.isNotEmpty()) CodeBox(detail.take(MOST))
      if (!t.changes.isNullOrEmpty()) t.changes.forEach { Diff(it.hunks.orEmpty().map { h -> h.lines.orEmpty() }) }
      else if (!t.text.isNullOrEmpty()) CodeBox(if (t.text.length > MOST) t.text.take(MOST) + "\n… the rest is on the computer" else t.text)
      t.images.orEmpty().forEach { Picture(it) }
    }
  }
}

/** mcp__shop__find is "shop: find". */
fun toolName(name: String): String {
  val parts = name.removePrefix("mcp__").split("__")
  return if (name.startsWith("mcp__") && parts.size >= 2) parts[0] + ": " + parts.drop(1).joinToString("__") else name
}

@Composable
private fun Diff(hunks: List<List<String>>) {
  val add = Shades.good
  val gone = MaterialTheme.colorScheme.error
  CodeBox(remember(hunks, add) {
    buildAnnotatedString {
      hunks.flatMapIndexed { i, h -> if (i == 0) h else listOf("⋯") + h }.take(400).forEachIndexed { i, l ->
        if (i > 0) append("\n")
        withStyle(SpanStyle(color = when { l.startsWith("+") -> add; l.startsWith("-") -> gone; else -> Color.Unspecified })) { append(l) }
      }
    }
  })
}

// --- permissions and questions --------------------------------------------------------------

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RequestView(r: Request, cwd: String, c: Conversation, run: (suspend () -> Unit) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  if (!r.open) {
    MText("${r.verdict ?: "Settled"}: ${r.name.ifEmpty { r.tool }}", Modifier.padding(vertical = 6.dp), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
    return
  }
  Card(Modifier.fillMaxWidth().padding(vertical = 8.dp), colors = CardDefaults.cardColors(containerColor = scheme.surfaceContainerHigh)) {
    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
      val questions = if (r.tool == "AskUserQuestion") questions(r.input) else emptyList()
      if (questions.isNotEmpty()) {
        Questions(r.id, questions, { run { c.does("answer", r.id, answers = it) } }) { run { c.does("deny", r.id, text = "The user skipped the question.") } }
        return@Column
      }
      val plan = r.tool == "ExitPlanMode"
      MText(if (plan) "Plan" else "Allow ${r.name.ifEmpty { r.tool }}?", style = MaterialTheme.typography.titleMedium)
      if (!plan && !r.about.isNullOrEmpty()) MText(r.about, color = scheme.onSurfaceVariant)
      val hunks = proposed(r.tool, r.input)
      when {
        plan -> Markdown(r.input.str("plan"))
        r.tool == "Bash" -> MText("$ " + r.input.str("command"), Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(scheme.surface).padding(10.dp), style = mono) // wrapped: all of it is to be seen
        hunks.isNotEmpty() -> {
          MText(short(r.input.str("file_path"), cwd), style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
          Diff(hunks)
        }
        !r.input.isNullOrEmpty() -> MText(r.input.entries.joinToString("\n") { (k, v) -> "$k: " + ((v as? JsonPrimitive)?.contentOrNull ?: v.toString()) }.take(MOST), Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(scheme.surface).padding(10.dp), style = mono)
      }
      FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = { run { c.does("allow", r.id) } }) { MText(if (plan) "Approve" else "Allow") }
        always(r.suggestions)?.let { OutlinedButton(onClick = { run { c.does("allow", r.id, always = true) } }) { MText(it) } }
        TextButton(onClick = { run { c.does("deny", r.id) } }) { MText(if (plan) "Keep Planning" else "Deny") }
      }
    }
  }
}

private fun always(suggestions: List<kotlinx.serialization.json.JsonElement>?): String? {
  val first = suggestions?.firstOrNull() ?: return null
  val o = first as? JsonObject
  return if (o.str("type") == "setMode" && o.str("mode") == "acceptEdits") "Allow All Edits This Session" else "Always Allow"
}

/** What an edit would change, as claude.ProposedHunks. */
fun proposed(tool: String, input: JsonObject?): List<List<String>> {
  fun hunk(o: JsonObject?) = (if (o.str("old_string").isEmpty()) emptyList() else o.str("old_string").split("\n").map { "-$it" }) + o.str("new_string").split("\n").map { "+$it" }
  return when (tool) {
    "Edit" -> listOf(hunk(input))
    "Write" -> listOf(input.str("content").split("\n").map { "+$it" })
    "MultiEdit" -> (input?.get("edits") as? JsonArray).orEmpty().map { hunk(it as? JsonObject) }
    else -> emptyList()
  }
}

data class Question(val question: String, val options: List<Pair<String, String>>, val several: Boolean)

fun questions(input: JsonObject?): List<Question> = (input?.get("questions") as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }.map { q ->
  Question(
    q.str("question"),
    (q["options"] as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }.map { it.str("label") to it.str("description") },
    q["multiSelect"]?.let { it is JsonPrimitive && it.jsonPrimitive.content == "true" } == true,
  )
}

/** The answers Claude gets: what was chosen, and what was typed, which replaces a single choice. */
fun answers(all: List<Question>, chosen: Map<Int, Set<String>>, own: Map<Int, String>): Map<String, String>? {
  val out = linkedMapOf<String, String>()
  all.forEachIndexed { i, q ->
    val typed = own[i].orEmpty().trim()
    val picked = q.options.map { it.first }.filter { it in chosen[i].orEmpty() }
    val answer = (if (typed.isNotEmpty() && !q.several) listOf(typed) else picked + listOf(typed).filter { it.isNotEmpty() })
    if (answer.isEmpty()) return null
    out[q.question] = answer.joinToString(", ")
  }
  return out
}

@Composable
private fun Questions(id: String, all: List<Question>, onAnswer: (Map<String, String>) -> Unit, onSkip: () -> Unit) {
  val chosen = remember(id) { mutableStateMapOf<Int, Set<String>>() }
  val own = remember(id) { mutableStateMapOf<Int, String>() }
  all.forEachIndexed { i, q ->
    MText(q.question, style = MaterialTheme.typography.titleMedium)
    Column {
      for ((label, about) in q.options) {
        val on = label in chosen[i].orEmpty()
        val pick = {
          chosen[i] = if (!q.several) setOf(label) else if (on) chosen[i].orEmpty() - label else chosen[i].orEmpty() + label
          if (!q.several) own.remove(i)
        }
        LayoutRow(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { pick() }, verticalAlignment = Alignment.CenterVertically) {
          if (q.several) Checkbox(on, { pick() }) else RadioButton(on, { pick() })
          Column(Modifier.padding(vertical = 6.dp)) {
            MText(label)
            if (about.isNotEmpty()) MText(about, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
          }
        }
      }
      OutlinedTextField(own[i].orEmpty(), { own[i] = it }, Modifier.fillMaxWidth(), placeholder = { MText("Something else…") }, maxLines = 4)
    }
  }
  LayoutRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    val ready = answers(all, chosen, own)
    Button(onClick = { ready?.let(onAnswer) }, enabled = ready != null) { MText("Answer") }
    TextButton(onClick = onSkip) { MText("Skip") }
  }
}
