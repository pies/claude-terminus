package pl.ninozaur.terminus

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.util.Base64
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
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
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalClipboardManager
import android.widget.Toast
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.time.Instant
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionScreen(hub: Hub, ref: SessionRef, onOpen: (SessionRef) -> Unit, onBack: () -> Unit) {
  val c = remember(ref) { hub.conversation(ref) }
  DisposableEffect(c) { onDispose { hub.close(c); hub.looking(ref.computer, null) } }
  val shown by c.shown.collectAsStateWithLifecycle()
  val s = shown.state
  val home by hub.home.collectAsStateWithLifecycle()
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
  val context = LocalContext.current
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
  val side = remember(home.spaces, s?.id) { s?.let { hub.tabOf(ref.computer, it.id)?.second?.side } }
  var main by rememberSaveable { mutableStateOf(false) } // a side session shows its main one's part too
  val (items, cut) = remember(shown.items, side, main) { sideItems(shown.items, side, main) }
  val rows = remember(items) { visible(items) }
  val allRows = rememberUpdatedState(rows)
  val isCut = rememberUpdatedState(cut)
  // The list is upside down, so that it stays at its end by itself, and earlier rows move nothing.
  LaunchedEffect(list, c) {
    snapshotFlow { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 8 && c.shown.value.past > 0 && !isCut.value && list.layoutInfo.totalItemsCount > 0 && !shown.reading }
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
  var picking by remember { mutableStateOf(false) } // the menu of modes and models is open
  var answer by remember { mutableStateOf<Did.Answer?>(null) }
  // Claude Code runs from the first prompt on; what there is to choose is known once it does.
  val start = { if (s != null && s.state == "" && !s.starting) run { c.does("start") } }
  var prompts by remember { mutableStateOf(false) } // their list is open
  val again = remember { mutableStateOf<String?>(null) } // a text for the prompt field
  val find = remember(c) { Finder(c, list, { allRows.value }, { if (isCut.value) 0 else c.shown.value.past }) { stick.value = false } }
  BackHandler(find.open) { find.close() }
  LaunchedEffect(find.query) {
    delay(300)
    find.go(1, fresh = true)
  }

  var choose by remember { mutableStateOf<Did.Choose?>(null) }
  var ask by remember { mutableStateOf<Did.Ask?>(null) }
  val clipboard = LocalClipboardManager.current
  val hint = { text: String -> scope.launch { snack.showSnackbar(text) }; Unit }
  val close = {
    val tell = if (s?.let { childFolder(it.cwd) } == true) " If all of its branch is merged, its worktree goes too." else ""
    ask = Did.Ask("Close this session?", (if (s?.busy == true) "It is still working. " else "") + "It stays in the list of earlier sessions.$tell", listOf(Choice("Close") {
      s?.let { hub.closeSession(c.ref, it) }?.let { left -> Toast.makeText(context, left, Toast.LENGTH_LONG).show() }
      onBack()
      Did.Done
    }))
  }
  val handle = { did: Did ->
    when (did) {
      is Did.Hint -> hint(did.text)
      is Did.Answer -> { snack.currentSnackbarData?.dismiss(); answer = did }
      Did.PickModel -> { start(); picking = true }
      Did.Close -> close()
      is Did.Choose -> if (did.all.isEmpty()) hint(did.none) else choose = did
      is Did.Ask -> ask = did
      is Did.Opened -> { did.hint?.let { Toast.makeText(context, it, Toast.LENGTH_LONG).show() }; onOpen(did.ref) }
      is Did.Put -> again.value = did.text
      is Did.Copy -> { clipboard.setText(AnnotatedString(did.text)); hint("Copied") }
      Did.Done -> {}
    }
  }

  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    topBar = {
      Column { TopAppBar(
        navigationIcon = { IconButton(onClick = onBack) { MIcon(painterResource(R.drawable.ic_back), "Back") } },
        actions = {
          if (find.open) {
            IconButton(onClick = { scope.launch { find.go(1) } }, enabled = !find.busy) { MIcon(painterResource(R.drawable.ic_up), "Earlier") }
            IconButton(onClick = { scope.launch { find.go(-1) } }, enabled = !find.busy) { MIcon(painterResource(R.drawable.ic_down), "Later") }
            IconButton(onClick = { find.close() }) { MIcon(painterResource(R.drawable.ic_close), "Close the search") }
          } else {
            Box {
              IconButton(onClick = { start(); picking = true }, enabled = s != null) { MIcon(painterResource(R.drawable.ic_more), "Menu") }
              if (s != null) Choosers(s, shown.models, home.limits[ref.computer]?.get(s.account.orEmpty()).orEmpty(), picking, { picking = false }, hub.mainTabOf(ref.computer, s.id) != null, { find.open = true }, { prompts = true }, { run { hint("Making the session…"); val (to, tell) = hub.child(ref.computer, s); handle(Did.Opened(to, tell)) } }, { run { handle(ownCommand(c, "/btw") ?: Did.Done) } }, close, { run { if (s.state == "") c.does("start"); c.does("mode", text = it) } }) { run { c.does("model", text = it) } }
            }
          }
        },
        title = {
          if (find.open) SearchField(find.query, { find.query = it }, "Search", find.status) { scope.launch { find.go(1) } }
          else Column {
            val known = s ?: home.sessions[ref.computer]?.firstOrNull { it.key == ref.key } // until it is here
            MText(known?.title?.ifEmpty { null } ?: if (known == null) "" else "New session", maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.titleMedium)
            val sub = listOfNotNull(
              s?.cwd?.trimEnd('/')?.substringAfterLast('/'), s?.mode?.takeIf { it.isNotEmpty() && it != "default" }?.let { modeName(it) }, s?.model?.ifEmpty { null }?.let { modelName(it) },
              if (s != null && s.contextSize > 0 && s.context > 0) "${100L * s.context / s.contextSize}% context" else null,
            ).joinToString(" · ")
            MText(if (!shown.online && s != null) "Connecting…" else sub, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
          }
        },
      )
      if (s != null && !find.open) FamilyBar(hub, c, s, side, run, hint, onOpen) }
    },
    bottomBar = {
      Column(Modifier.background(MaterialTheme.colorScheme.background).windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))) {
        if (s != null) Progress(s)
        if (!find.open) PromptBar(ref, s, shown.commands, again, enabled = s != null, onSlash = start, onStop = { run { c.does("interrupt") } }) { text, images, done ->
          run {
            val command = if (images.isEmpty()) shellCommand(text) else null
            val did = if (command != null) Did.Done.also { c.does("shell", text = command) }
            else if (images.isEmpty()) {
              if (text.startsWith("/btw ")) scope.launch { snack.showSnackbar("Asking…") }
              ownCommand(c, text)
            } else null
            if (did == null) {
              val first = side?.takeIf { !it.told && !text.startsWith("/") } // it says what this is
              c.send(text, images, first?.let { SideNote(it.question, it.answer) })
              if (first != null && s != null) {
                hub.sideTold(c.ref, s.id)
                if (s.title == "Side session") hub.rename(c.ref, s.id, firstWords(first.question?.ifEmpty { null } ?: text))
              }
            }
            done()
            if (did != null) handle(did)
            keyboard?.hide()
            stick.value = true
            list.requestScrollToItem(0)
          }
        }
      }
    },
  ) { pad ->
    val zoom by hub.zoom.collectAsStateWithLifecycle()
    val density = LocalDensity.current
    Box(Modifier.fillMaxSize().padding(pad).pinch({ hub.zoom.value }, hub::setZoom)) {
      if (shown.error != null && rows.isEmpty()) MText(shown.error!!, Modifier.align(Alignment.Center).padding(32.dp), color = MaterialTheme.colorScheme.error)
      else if (s == null) CircularProgressIndicator(Modifier.align(Alignment.Center))
      CompositionLocalProvider(LocalDensity provides Density(density.density, density.fontScale * zoom)) { SelectionContainer {
        LazyColumn(Modifier.fillMaxSize(), state = list, reverseLayout = true, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp)) {
          items(rows, { it.id }, { kind(it.row) }) {
            Box(if (it.id == find.at) Modifier.clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.16f)) else Modifier) { RowView(it, s?.cwd.orEmpty(), c, run) }
          }
          if (side != null && (cut || main)) item("main") {
            Box(Modifier.fillMaxWidth().padding(8.dp), Alignment.Center) { TextButton({ main = !main }) { MText(if (main) "Hide the Main Session" else "Show the Main Session") } }
          }
          if (shown.past > 0 && !cut) item("past") {
            Box(Modifier.fillMaxWidth().padding(12.dp), Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) }
          }
        }
      } }
      if (away) SmallFloatingActionButton(onClick = { stick.value = true; list.requestScrollToItem(0) }, Modifier.align(Alignment.BottomEnd).padding(12.dp)) {
        MIcon(painterResource(R.drawable.ic_end), "To the end")
      }
    }
  }
  choose?.let { d -> ChooseSheet(d, { choose = null }) { k -> choose = null; run { handle(k.does()) } } }
  ask?.let { d -> AskDialog(d, { ask = null }) { k -> ask = null; run { handle(k.does()) } } }
  if (prompts) PromptList(shown.copy(items = items, past = if (cut) 0 else shown.past), { c.more() }, { prompts = false }, { again.value = it }) { id -> scope.launch { find.show(id) } }
  answer?.let { a ->
    AlertDialog(
      onDismissRequest = { answer = null },
      title = { MText(a.title) },
      text = {
        SelectionContainer {
          Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Markdown(a.text, Modifier.fillMaxWidth())
            for (ch in a.changes) {
              MText(short(ch.path, s?.cwd.orEmpty()), style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
              Diff(ch.hunks.orEmpty().map { it.lines.orEmpty() })
            }
          }
        }
      },
      confirmButton = { TextButton(onClick = { answer = null }) { MText("Close") } },
      dismissButton = {
        if (a.question != null && s != null) TextButton({ answer = null; run { onOpen(hub.side(ref.computer, s, a.question, a.text)) } }) { MText("Continue in a Tab") }
      },
    )
  }
}

/** Two fingers change the text's size, in steps; one still scrolls and selects. */
private fun Modifier.pinch(now: () -> Float, set: (Float) -> Unit) = pointerInput(Unit) {
  awaitEachGesture {
    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
    var to = now()
    do {
      val e = awaitPointerEvent(PointerEventPass.Initial)
      if (e.changes.count { it.pressed } < 2) continue
      to = (to * e.calculateZoom()).coerceIn(0.6f, 2.5f)
      val step = (to * 20).roundToInt() / 20f
      if (step != now()) set(step)
      e.changes.forEach { it.consume() }
    } while (e.changes.any { it.pressed })
  }
}

/** The rows that show, the latest first. */
private fun visible(items: List<Item>) = items.filter { it.row.tool?.let { t -> t.name in STEPS && !t.error } != true }.asReversed()

/** Searches in a conversation from its end backwards; earlier messages are read as it gets to them. */
private class Finder(val c: Conversation, val list: LazyListState, val rows: () -> List<Item>, val past: () -> Long, val onMove: () -> Unit) {
  var open by mutableStateOf(false)
  var query by mutableStateOf("")
  var at by mutableStateOf<String?>(null) // the row found
  var status by mutableStateOf("")
  var busy by mutableStateOf(false)

  fun close() {
    open = false
    query = ""
    at = null
    status = ""
  }

  /** Goes to a row, and marks it for a moment. */
  suspend fun show(id: String) {
    val n = rows().indexOfFirst { it.id == id }
    if (n < 0) return
    onMove()
    at = id
    list.scrollToItem(n)
    val info = list.layoutInfo // at the top, so that what came of it shows
    info.visibleItemsInfo.firstOrNull { it.index == n }?.let { list.scrollToItem(n, -(info.viewportSize.height - it.size - 60).coerceAtLeast(0)) }
    delay(2500)
    if (at == id && !open) at = null
  }

  /** To the next one: 1 is earlier, -1 is later. */
  suspend fun go(by: Int, fresh: Boolean = false) {
    val q = query.trim()
    if (fresh) at = null
    if (!open || q.length < 2) {
      status = ""
      return
    }
    busy = true
    try {
      while (true) {
        val past = past()
        val (rows, hits) = withContext(Dispatchers.Default) {
          val rows = rows()
          rows to rows.indices.filter { rows[it].row.has(q) }
        }
        val now = rows.indexOfFirst { it.id == at }
        val next = if (by > 0) hits.firstOrNull { it > now } else hits.lastOrNull { it < now }
        if (next != null) {
          at = rows[next].id
          status = "${hits.indexOf(next) + 1}/${hits.size}" + if (past > 0) "+" else ""
          onMove()
          withFrameNanos {} // rows that have just come are in the list now
          list.scrollToItem(next)
          return
        }
        if (by < 0 || past == 0L) {
          if (hits.isEmpty()) status = "None"
          return
        }
        status = "…"
        c.shown.first { !it.reading }
        c.more().join()
        withFrameNanos {} // until they are in the list
        if (c.shown.value.past == past) { // not connected
          status = "None yet"
          return
        }
      }
    } finally {
      busy = false
    }
  }
}

/** What the user asked, the latest first; ! commands too. A tap goes there. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PromptList(shown: Shown, more: () -> Unit, onClose: () -> Unit, onAgain: (String) -> Unit, onGo: (String) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  val all = remember(shown.items) { prompts(shown.items) }
  val list = rememberLazyListState()
  val end by remember { derivedStateOf { (list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= list.layoutInfo.totalItemsCount - 4 } }
  LaunchedEffect(end, shown.past, shown.reading) { if (end && shown.past > 0 && !shown.reading) more() }
  ModalBottomSheet(onClose) {
    MText("Previous prompts", Modifier.padding(horizontal = 20.dp, vertical = 4.dp), style = MaterialTheme.typography.titleMedium)
    LazyColumn(Modifier.fillMaxWidth(), list, contentPadding = PaddingValues(bottom = 24.dp)) {
      items(all, { it.first }) { (id, text) ->
        LayoutRow(Modifier.fillMaxWidth().clickable { onClose(); onGo(id) }.padding(start = 20.dp, end = 8.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
          MText(text, Modifier.weight(1f), maxLines = 3, overflow = TextOverflow.Ellipsis)
          IconButton(onClick = { onClose(); onAgain(text) }) { MIcon(painterResource(R.drawable.ic_again), "Use it again", tint = scheme.onSurfaceVariant) }
        }
      }
      if (shown.past > 0) item("past") { Box(Modifier.fillMaxWidth().padding(12.dp), Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) } }
      else if (all.isEmpty()) item("none") { MText("None yet", Modifier.padding(20.dp), color = scheme.onSurfaceVariant) }
    }
  }
}

/** A line to type a search in, for the top bar. */
@Composable
fun SearchField(text: String, onText: (String) -> Unit, hint: String, status: String = "", focused: Boolean = true, onGo: () -> Unit = {}) {
  val focus = remember { FocusRequester() }
  LaunchedEffect(Unit) { if (focused) focus.requestFocus() }
  val scheme = MaterialTheme.colorScheme
  LayoutRow(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    BasicTextField(
      text, onText, Modifier.weight(1f).focusRequester(focus), singleLine = true, textStyle = MaterialTheme.typography.bodyLarge.copy(color = scheme.onSurface), cursorBrush = SolidColor(scheme.primary),
      keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Search), keyboardActions = KeyboardActions(onSearch = { onGo() }),
      decorationBox = { field -> Box { if (text.isEmpty()) MText(hint, color = scheme.onSurfaceVariant, style = MaterialTheme.typography.bodyLarge); field() } },
    )
    if (status.isNotEmpty()) MText(status, style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
  }
}

/** A usage limit: the tick is where even use until the reset would be now. */
@Composable
private fun LimitView(l: Limit) {
  val scheme = MaterialTheme.colorScheme
  val now = remember(l) { Instant.now() }
  val color = if (l.percent >= 90) scheme.error else scheme.primary
  Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 5.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
    LayoutRow {
      MText(l.name, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
      MText("${l.percent.roundToInt()}%", style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
    }
    val pace = l.elapsed(now)
    Canvas(Modifier.fillMaxWidth().height(8.dp)) {
      val round = CornerRadius(size.height / 2)
      drawRoundRect(scheme.surfaceContainerHighest, cornerRadius = round)
      val part = (l.percent / 100).toFloat().coerceIn(0f, 1f)
      if (part > 0) drawRoundRect(color, size = Size((size.width * part).coerceAtLeast(size.height), size.height), cornerRadius = round)
      if (pace != null) drawRect(scheme.onSurface, Offset((size.width * pace - 1.dp.toPx()).coerceIn(0f, size.width - 2.dp.toPx()), 0f), Size(2.dp.toPx(), size.height))
    }
    l.resetText(now)?.let { MText(it, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant) }
  }
}

/** The menu: search, prompts, usage limits, permission modes and models. */
@Composable
private fun Choosers(s: State, models: List<Model>, limits: List<Limit>, open: Boolean, onClose: () -> Unit, child: Boolean, onFind: () -> Unit, onPrompts: () -> Unit, onChild: () -> Unit, onSide: () -> Unit, onEnd: () -> Unit, onMode: (String) -> Unit, onModel: (String) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  DropdownMenu(open, onClose, Modifier.widthIn(min = 280.dp)) {
    DropdownMenuItem({ MText("Search in this session") }, onClick = { onClose(); onFind() }, leadingIcon = { MIcon(painterResource(R.drawable.ic_search), null, Modifier.size(20.dp)) })
    DropdownMenuItem({ MText("Previous prompts") }, onClick = { onClose(); onPrompts() }, leadingIcon = { MIcon(painterResource(R.drawable.ic_again), null, Modifier.size(20.dp)) })
    DropdownMenuItem({ MText(if (child) "New sibling session" else "New child session") }, onClick = { onClose(); onChild() }, leadingIcon = { MIcon(painterResource(R.drawable.ic_add), null, Modifier.size(20.dp)) })
    DropdownMenuItem({ MText("Side session") }, onClick = { onClose(); onSide() }, leadingIcon = { MIcon(painterResource(R.drawable.ic_sessions), null, Modifier.size(20.dp)) })
    DropdownMenuItem({ MText("Close this session…") }, onClick = { onClose(); onEnd() }, leadingIcon = { MIcon(painterResource(R.drawable.ic_close), null, Modifier.size(20.dp)) })
    HorizontalDivider(Modifier.padding(vertical = 4.dp))
    if (limits.isNotEmpty()) {
      MText("Usage", Modifier.padding(horizontal = 12.dp, vertical = 6.dp), style = MaterialTheme.typography.labelMedium, color = scheme.primary)
      for (l in limits) LimitView(l)
      HorizontalDivider(Modifier.padding(vertical = 4.dp))
    }
    MText("Mode", Modifier.padding(horizontal = 12.dp, vertical = 6.dp), style = MaterialTheme.typography.labelMedium, color = scheme.primary)
    LayoutRow(Modifier.fillMaxWidth().padding(horizontal = 8.dp).padding(bottom = 4.dp).selectableGroup(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
      for ((mode, name) in MODES) {
        val on = mode == s.mode
        Box(
          Modifier.weight(1f).height(40.dp).clip(RoundedCornerShape(20.dp)).background(if (on) scheme.primary else scheme.surfaceContainerHighest)
            .selectable(on, role = Role.RadioButton) { onClose(); onMode(mode) }, Alignment.Center,
        ) { MText(name, maxLines = 1, style = MaterialTheme.typography.labelLarge, color = if (on) scheme.onPrimary else scheme.onSurface) }
      }
    }
    HorizontalDivider(Modifier.padding(vertical = 4.dp))
    MText("Model", Modifier.padding(horizontal = 12.dp, vertical = 6.dp), style = MaterialTheme.typography.labelMedium, color = scheme.primary)
    val now = modelNow(models, s.model)
    var more by remember { mutableStateOf(false) } // until the menu closes
    val short = latest(models, now)
    for (m in if (more) short + (models - short.toSet()) else short) DropdownMenuItem({
      Column(Modifier.widthIn(max = 260.dp).padding(vertical = 4.dp)) {
        MText(m.displayName)
        if (m.description.isNotEmpty()) MText(m.description, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
      }
    }, onClick = { onClose(); onModel(m.value) }, leadingIcon = { Tick(m === now) })
    if (!more && short.size < models.size) DropdownMenuItem({ MText("More…") }, onClick = { more = true }, leadingIcon = { Tick(false) })
    if (models.isEmpty()) DropdownMenuItem({ MText("Claude Code is starting…") }, onClick = {}, enabled = false)
  }
}

@Composable
private fun Tick(on: Boolean) = Box(Modifier.size(20.dp)) { if (on) MIcon(painterResource(R.drawable.ic_check), "In use") }

/** The commands that fit what is typed: a tap puts one in the prompt. */
@Composable
private fun Suggestions(all: List<Command>, onPick: (Command) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  HorizontalDivider(color = scheme.outlineVariant)
  LazyColumn(Modifier.fillMaxWidth().heightIn(max = 230.dp)) {
    items(all, { it.name }) { k ->
      Column(Modifier.fillMaxWidth().clickable { onPick(k) }.padding(horizontal = 16.dp, vertical = 7.dp)) {
        MText(buildAnnotatedString {
          withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append("/" + k.name) }
          if (k.argumentHint.isNotEmpty()) withStyle(SpanStyle(color = scheme.onSurfaceVariant)) { append(" " + k.argumentHint) }
        }, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (k.description.isNotEmpty()) MText(k.description, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
      }
    }
  }
}

/** A ! command. While it runs, what is typed goes to it. */
@Composable
private fun ShellView(s: Shell, c: Conversation, run: (suspend () -> Unit) -> Unit) {
  Column(Modifier.padding(vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
    CodeBox(listOfNotNull("! " + s.command, s.out?.ifEmpty { null }, s.err?.ifEmpty { null }).joinToString("\n").takeLast(20_000))
    if (!s.running) return@Column
    var text by remember { mutableStateOf("") }
    val send = {
      val t = text
      run { c.does("type", text = t + "\r"); text = "" }
    }
    LayoutRow(verticalAlignment = Alignment.CenterVertically) {
      OutlinedTextField(
        text, { text = it }, Modifier.weight(1f), singleLine = true, placeholder = { MText(if (s.hidden) "Password (hidden)" else "Answer the command") },
        visualTransformation = if (s.hidden) PasswordVisualTransformation() else VisualTransformation.None,
        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = if (s.hidden) KeyboardType.Password else KeyboardType.Text, imeAction = ImeAction.Send), keyboardActions = KeyboardActions(onSend = { send() }),
      )
      IconButton(onClick = send) { MIcon(painterResource(R.drawable.ic_send), "Send to the command") }
      IconButton(onClick = { run { c.does("stop-shell") } }) { MIcon(painterResource(R.drawable.ic_stop), "Stop the command") }
    }
  }
}

/** The tools that keep the list of steps: Progress shows it. */
private val STEPS = setOf("TodoWrite", "TaskCreate", "TaskUpdate", "TaskList")

val MODEL = Regex("claude-([a-z]+)-(\\d+)(?:-(\\d{1,2}))?(?!\\d)")

/** claude-opus-5-6[1m] is Opus 5.6. */
fun modelName(id: String): String {
  val m = MODEL.find(id) ?: return id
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
private fun PromptBar(ref: SessionRef, s: State?, commands: List<Command>, again: MutableState<String?>, enabled: Boolean, onSlash: () -> Unit, onStop: () -> Unit, onSend: (String, List<String>, () -> Unit) -> Unit) {
  val context = LocalContext.current
  val scope = rememberCoroutineScope()
  val drafts = remember { context.getSharedPreferences("drafts", Context.MODE_PRIVATE) }
  val draft = "${ref.computer}/${ref.key}"
  var field by rememberSaveable(draft, stateSaver = TextFieldValue.Saver) { mutableStateOf(drafts.getString(draft, "").orEmpty().let { TextFieldValue(it, TextRange(it.length)) }) }
  val text = field.text
  var images by remember(draft) { mutableStateOf(emptyList<String>()) }
  var sending by remember(draft) { mutableStateOf(false) }
  val set = { t: TextFieldValue ->
    if (t.text != field.text) drafts.edit().apply { if (t.text.isBlank()) remove(draft) else putString(draft, t.text) }.apply()
    field = t
  }
  LaunchedEffect(again.value) {
    again.value?.let { t -> set(TextFieldValue(t, TextRange(t.length))) }
    again.value = null
  }
  val fitting = remember(text, commands) { suggestions(text, commands) }
  if (fitting.isNotEmpty() && fitting.singleOrNull()?.name != text.drop(1)) Suggestions(fitting) { k ->
    val t = "/" + k.name + if (k.argumentHint.isEmpty()) "" else " "
    set(TextFieldValue(t, TextRange(t.length)))
  }
  LaunchedEffect(text.startsWith("/")) { if (text.startsWith("/")) onSlash() }
  val code = text.startsWith("!") // no words to correct (a change of this restarts the keyboard: seldom, then)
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
      field, set, Modifier.weight(1f), enabled = enabled, maxLines = 7, placeholder = { MText("Prompt, / or !") },
      textStyle = if (code) LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace) else LocalTextStyle.current,
      keyboardOptions = if (code) KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false) else KeyboardOptions(capitalization = KeyboardCapitalization.Sentences), shape = RoundedCornerShape(24.dp),
      colors = TextFieldDefaults.colors(focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent, disabledIndicatorColor = Color.Transparent),
    )
    val empty = text.isBlank() && images.isEmpty()
    if (empty && s?.busy == true) FilledIconButton(onClick = onStop) { MIcon(painterResource(R.drawable.ic_stop), "Stop Claude") }
    else FilledIconButton(onClick = {
      sending = true
      scope.launch {
        onSend(text.trim(), images) { set(TextFieldValue()); images = emptyList(); sending = false }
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

/** All of a row that came without its long parts, once it is here. */
@Composable
private fun whole(i: Item, c: Conversation): Row? {
  var got by remember(i.id) { mutableStateOf<Row?>(null) }
  LaunchedEffect(i.id, i.row.seq) {
    while (true) {
      c.whole(i)?.let { got = it; return@LaunchedEffect }
      delay(3000) // no connection
    }
  }
  return got
}

// --- the conversation --------------------------------------------------------------------

@Composable
private fun RowView(i: Item, cwd: String, c: Conversation, run: (suspend () -> Unit) -> Unit) {
  val r = i.row
  val scheme = MaterialTheme.colorScheme
  when {
    r.prompt != null -> Column(Modifier.fillMaxWidth().padding(top = 14.dp, bottom = 6.dp), horizontalAlignment = Alignment.End) {
      Column(Modifier.widthIn(max = 330.dp).clip(RoundedCornerShape(16.dp)).background(scheme.secondaryContainer).padding(horizontal = 14.dp, vertical = 9.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val images = if (r.cut == null) r.prompt.images else whole(i, c)?.prompt?.images
        images.orEmpty().forEach { Picture(it) }
        if (r.cut != null && images == null) CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
        if (r.prompt.text.isNotEmpty()) MText(r.prompt.text, color = scheme.onSecondaryContainer)
      }
    }
    r.text != null -> Markdown(r.text.text, Modifier.fillMaxWidth().padding(vertical = 6.dp))
    r.tool != null -> ToolView(r.tool, i, c, cwd)
    r.shell != null -> ShellView(r.shell, c, run)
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
private fun ToolView(short: Tool, i: Item, c: Conversation, cwd: String) {
  var open by rememberSaveable(short.id) { mutableStateOf(false) }
  val all = if (open && i.row.cut != null) whole(i, c) else null
  val t = all?.tool ?: short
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
      val added = i.row.cut?.added ?: lines.count { it.startsWith("+") }
      val removed = i.row.cut?.removed ?: lines.count { it.startsWith("-") }
      if (added + removed > 0) MText("+$added −$removed", fontSize = 12.sp, color = scheme.onSurfaceVariant)
    }
    if (open) Column(Modifier.fillMaxWidth().clickable(remember { MutableInteractionSource() }, null, onClickLabel = "Fold") { open = false }.padding(start = 24.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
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
      if (i.row.cut != null && all == null) CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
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
