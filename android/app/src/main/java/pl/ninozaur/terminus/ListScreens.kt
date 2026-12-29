package pl.ninozaur.terminus

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row as LayoutRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.withLink
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.io.IOException
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive

/** The three parts of the app, at the bottom. */
enum class Place(val title: String, val icon: Int) {
  SESSIONS("Sessions", R.drawable.ic_sessions), TODO("To-do", R.drawable.ic_todo), INBOX("Inbox", R.drawable.ic_inbox)
}

@Composable
fun PlaceBar(hub: Hub, at: Place, go: (Place) -> Unit) {
  val lists by hub.lists.collectAsStateWithLifecycle()
  val home by hub.home.collectAsStateWithLifecycle()
  val count = { p: Place ->
    when (p) {
      Place.SESSIONS -> home.sessions.values.sumOf { all -> all.count { it.state == "waiting" } }
      Place.TODO -> 0
      Place.INBOX -> lists.page?.feed?.unseen ?: 0
    }
  }
  NavigationBar {
    for (p in Place.entries) NavigationBarItem(p == at, { go(p) }, label = { MText(p.title) }, icon = {
      val n = count(p)
      BadgedBox({ if (n > 0) Badge { MText("$n") } }) { MIcon(painterResource(p.icon), null) }
    })
  }
}

// --- to-do ---------------------------------------------------------------------------------

val KINDS = listOf("" to "To do", "reply" to "Reply", "judge" to "To judge", "test" to "To test", "waiting" to "Waiting", "later" to "Later")

/** The headings to show with their tasks, without those that a search leaves out. */
fun parts(p: Page, byNext: Boolean, query: String): List<PagePart> {
  val all = if (byNext) p.next else p.areas
  if (query.isBlank()) return all
  return all.map { a -> a.copy(tasks = a.tasks.filter { id -> p.tasks[id]?.let { t -> fits(query, t.title, t.details, t.place, t.from, t.links?.joinToString(" ") { it.name }, t.steps?.joinToString(" ") { it.title }) } == true }) }.filter { it.tasks.isNotEmpty() }
}

/** What is said under a task, short. */
fun taskMeta(t: PageTask, byNext: Boolean): String = listOfNotNull(
  t.place?.takeIf { byNext && it.isNotEmpty() }?.replace(": ", " › "),
  t.kind?.takeIf { !byNext && it.isNotEmpty() }?.let { k -> KINDS.firstOrNull { it.first == k }?.second },
  t.steps?.takeIf { it.isNotEmpty() }?.let { s -> "${s.count { it.done }}/${s.size} steps" },
  t.from?.ifEmpty { null },
  t.links?.takeIf { it.isNotEmpty() }?.joinToString(", ") { it.name },
).joinToString(" · ")

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TodoScreen(hub: Hub, bar: @Composable () -> Unit, onOpen: (SessionRef) -> Unit) {
  val lists by hub.lists.collectAsStateWithLifecycle()
  val home by hub.home.collectAsStateWithLifecycle()
  val byNext by hub.byNext.collectAsStateWithLifecycle()
  val scope = rememberCoroutineScope()
  val snack = remember { SnackbarHostState() }
  var query by rememberSaveable { mutableStateOf<String?>(null) }
  var folded by rememberSaveable { mutableStateOf(listOf("next:notnow", "next:later")) }
  var shown by rememberSaveable { mutableStateOf<String?>(null) } // the task in the sheet
  var adding by rememberSaveable { mutableStateOf(false) }
  var ticked by remember { mutableStateOf(setOf<String>()) } // here already, not there yet
  BackHandler(query != null) { query = null }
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
  val tick = { id: String, title: String ->
    run {
      ticked = ticked + id
      try {
        hub.list("Tick", JsonPrimitive(id), JsonPrimitive(true))
      } finally {
        ticked = ticked - id
      }
      snack.currentSnackbarData?.dismiss()
      if (snack.showSnackbar("Done: $title", "Undo") == SnackbarResult.ActionPerformed) hub.list("Tick", JsonPrimitive(id), JsonPrimitive(false))
    }
  }
  val page = lists.page

  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    bottomBar = bar,
    floatingActionButton = { if (page != null && query == null) FloatingActionButton({ adding = true }) { MIcon(painterResource(R.drawable.ic_add), "Add a task") } },
    topBar = {
      TopAppBar(title = {
        if (query != null) SearchField(query!!, { query = it }, "Search in the tasks")
        else if (lists.all.isEmpty()) MText(Place.TODO.title)
        else ListPicker(lists, home) { hub.pickList(it) }
      }, actions = {
        if (query != null) IconButton(onClick = { query = null }) { MIcon(painterResource(R.drawable.ic_close), "Close the search") }
        else IconButton(onClick = { query = "" }) { MIcon(painterResource(R.drawable.ic_search), "Search") }
      })
    },
  ) { pad ->
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = pad.calculateTopPadding(), bottom = pad.calculateBottomPadding() + 88.dp)) {
      // The state is read here once: this can run again before the screen does, with values of the screen that are older.
      val page = lists.page
      if (nothingYet(hub, lists.error, page != null, home) || page == null) return@LazyColumn
      page.error?.takeIf { it.isNotEmpty() }?.let { item("error") { Banner(it) {} } }
      item("sort") {
        LayoutRow(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
          FilterChip(!byNext, { hub.setByNext(false) }, { MText("By Area") })
          FilterChip(byNext, { hub.setByNext(true) }, { MText("What's Next") })
        }
      }
      val all = parts(page, byNext, query.orEmpty())
      if (all.isEmpty()) item("none") { Quiet(if (query.isNullOrBlank()) "Nothing to do" else "Nothing found") }
      for (p in all) {
        val key = (if (byNext) "next:" else "area:") + p.key
        val shut = key in folded && query.isNullOrBlank()
        if (p.name.isNotEmpty()) item(key) { PartHeader(p, shut) { folded = if (shut) folded - key else folded + key } }
        if (!shut) items(p.tasks, { "$key/$it" }) { id ->
          page.tasks[id]?.let { t ->
            val session = t.session?.takeIf { it.isNotEmpty() }?.let { s -> home.sessions.values.flatten().firstOrNull { it.id == s || it.key == s } }
            TaskLine(t, byNext, (p.depth * 12).dp, id in ticked, session, { tick(id, t.title) }) { shown = id }
          }
        }
      }
    }
  }
  if (adding) TextDialog("Add a Task", "", "What is to be done", "Add", { adding = false }) { text -> run { hub.list("Add", JsonPrimitive(text)) } }
  shown?.let { id ->
    val t = page?.tasks?.get(id)
    if (t == null) shown = null
    else TaskSheet(hub, id, t, { shown = null }, { shown = null; tick(id, t.title) }, onOpen)
  }
}

/** What a list is called: its project, or the main one. */
fun listName(l: ListInfo, spaces: List<Space>): String {
  val name = l.project?.ifEmpty { null } ?: return "Main"
  val icon = spaces.firstOrNull { it.project?.name == name }?.project?.icon?.takeIf { it.isNotEmpty() && !it.startsWith("icon:") }
  return listOfNotNull(icon, name).joinToString(" ")
}

/** Which buttons fit in [room], those first in [order] before others; if not all do, there is one more, [more] wide. */
fun fitting(widths: List<Int>, order: List<Int>, gap: Int, more: Int, room: Int): Set<Int> {
  if (widths.sum() + gap * (widths.size - 1) <= room) return widths.indices.toSet()
  var used = more
  return order.filterIndexed { n, i -> (n == 0 || used + gap + widths[i] <= room).also { if (it) used += gap + widths[i] } }.toSet()
}

/** A button for each list: as many of those used last as fit. The others are in a menu. */
@Composable
private fun ListPicker(lists: Lists, home: Home, onPick: (String) -> Unit) {
  var open by remember { mutableStateOf(false) }
  val measurer = rememberTextMeasurer()
  val density = LocalDensity.current
  val style = MaterialTheme.typography.labelLarge
  val names = lists.all.map { listName(it, home.spaces) }
  BoxWithConstraints(Modifier.fillMaxWidth()) {
    val shown = remember(names, lists.all.map { it.id }, lists.id, lists.recent, constraints.maxWidth, density) {
      val width = { text: String -> with(density) { measurer.measure(text, style, maxLines = 1).size.width + 34.dp.roundToPx() } }
      val rank = { id: String -> if (id == lists.id) -1 else lists.recent.indexOf(id).let { if (it < 0) Int.MAX_VALUE else it } }
      with(density) { fitting(names.map { width(it) }, lists.all.indices.sortedBy { rank(lists.all[it].id) }, 8.dp.roundToPx(), width("More") + 24.dp.roundToPx(), constraints.maxWidth) }
    }
    LayoutRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
      for (i in names.indices) if (i in shown) {
        FilterChip(lists.all[i].id == lists.id, { onPick(lists.all[i].id) }, { MText(names[i], maxLines = 1, overflow = TextOverflow.Ellipsis, style = style) }, if (shown.size == 1) Modifier.weight(1f, fill = false) else Modifier) // one alone may be too wide
      }
      if (shown.size < names.size) Box {
        FilterChip(false, { open = true }, { MText("More", maxLines = 1, style = style) }, trailingIcon = { MIcon(painterResource(R.drawable.ic_down), "More lists", Modifier.size(18.dp)) })
        DropdownMenu(open, { open = false }) {
          for (i in names.indices) if (i !in shown) DropdownMenuItem({ MText(names[i]) }, onClick = { open = false; onPick(lists.all[i].id) }, trailingIcon = { MText("${lists.all[i].open}", color = MaterialTheme.colorScheme.onSurfaceVariant) })
        }
      }
    }
  }
}

/** Shows why there is no list to show, if there is none. */
private fun LazyListScope.nothingYet(hub: Hub, error: String?, there: Boolean, home: Home): Boolean {
  if (!home.connected && home.trouble != null) item("trouble") { Banner(home.trouble) { TextButton(onClick = { hub.wake() }) { MText("Try Again") } } }
  if (error != null) item("why") { Banner(error) {} }
  if (there) return false
  if (error == null && home.trouble == null) item("loading") { Box(Modifier.fillMaxWidth().padding(48.dp), Alignment.Center) { CircularProgressIndicator() } }
  return true
}

@Composable
private fun Quiet(text: String) = MText(text, Modifier.fillMaxWidth().padding(32.dp), textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.onSurfaceVariant)

@Composable
private fun PartHeader(p: PagePart, shut: Boolean, onClick: () -> Unit) {
  val scheme = MaterialTheme.colorScheme
  LayoutRow(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(start = 16.dp + (p.depth * 12).dp, end = 16.dp, top = if (p.depth == 0) 18.dp else 10.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    MText(p.name, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = if (p.depth == 0) scheme.primary else scheme.onSurface, fontWeight = FontWeight.Bold)
    if (p.tasks.isNotEmpty()) MText("${p.tasks.size}", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
    MIcon(painterResource(if (shut) R.drawable.ic_down else R.drawable.ic_up), if (shut) "Show" else "Hide", Modifier.size(18.dp), tint = scheme.onSurfaceVariant)
  }
}

@Composable
private fun TaskLine(t: PageTask, byNext: Boolean, indent: androidx.compose.ui.unit.Dp, ticked: Boolean, session: State?, onTick: () -> Unit, onClick: () -> Unit) {
  val scheme = MaterialTheme.colorScheme
  LayoutRow(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(start = 4.dp + indent, end = 16.dp), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
    Checkbox(ticked, { if (!ticked) onTick() })
    Column(Modifier.weight(1f).padding(vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
      LayoutRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        if (t.priority > 0) MText("P${t.priority}", color = if (t.priority <= 2) scheme.error else scheme.onSurfaceVariant, fontWeight = FontWeight.Bold)
        MText(t.title, Modifier.weight(1f), textDecoration = if (ticked) TextDecoration.LineThrough else null)
        if (session != null && session.state.isNotEmpty()) StateDot(session.state, null)
      }
      if (!t.details.isNullOrEmpty()) MText(t.details, maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
      if (!t.waits.isNullOrEmpty()) MText((if (t.ready) "✓ " else "⏳ ") + t.waits, maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = if (t.ready) Shades.good else Shades.waiting)
      if (!t.notDone.isNullOrEmpty()) MText("✗ ${t.notDone}", maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.error)
      val meta = taskMeta(t, byNext)
      if (meta.isNotEmpty()) MText(meta, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.labelMedium, color = scheme.outline)
    }
  }
}

private val url = Regex("""https?://[^\s<>"]+[^\s<>".,;:)]""")

/** A text whose web addresses can be opened. */
@Composable
private fun linked(text: String): AnnotatedString {
  val look = TextLinkStyles(SpanStyle(color = MaterialTheme.colorScheme.primary, textDecoration = TextDecoration.Underline))
  return buildAnnotatedString {
    var at = 0
    for (m in url.findAll(text)) {
      append(text.substring(at, m.range.first))
      withLink(LinkAnnotation.Url(m.value, look)) { append(m.value) }
      at = m.range.last + 1
    }
    append(text.substring(at))
  }
}

/** All of a task, and what can be done with it. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
private fun TaskSheet(hub: Hub, id: String, t: PageTask, onClose: () -> Unit, onDone: () -> Unit, onOpen: (SessionRef) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  val scope = rememberCoroutineScope()
  val web = LocalUriHandler.current
  var editing by rememberSaveable { mutableStateOf(false) }
  var details by rememberSaveable { mutableStateOf("") }
  var busy by remember { mutableStateOf(false) }
  var error by remember { mutableStateOf<String?>(null) }
  val run = { what: suspend () -> Unit ->
    error = null
    scope.launch {
      try {
        what()
      } catch (e: IOException) {
        error = e.message ?: "That did not work"
      }
      busy = false
    }
    Unit
  }
  ModalBottomSheet(onClose, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).imePadding().navigationBarsPadding().padding(bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
      if (!t.place.isNullOrEmpty()) MText(t.place.replace(": ", " › "), style = MaterialTheme.typography.labelMedium, color = scheme.primary)
      MText(linked(t.title), style = MaterialTheme.typography.titleMedium)
      if (!t.details.isNullOrEmpty()) MText(linked(t.details), color = scheme.onSurfaceVariant)
      if (!t.from.isNullOrEmpty()) MText("Asked for: ${t.from}", Modifier.clickable(!t.fromLink.isNullOrEmpty()) { web.show(t.fromLink) }, style = MaterialTheme.typography.bodySmall, color = if (t.fromLink.isNullOrEmpty()) scheme.onSurfaceVariant else scheme.primary)
      if (!t.waits.isNullOrEmpty()) MText((if (t.ready) "Happened: " else "Waits for: ") + t.waits + if (t.note.isNullOrEmpty()) "" else " (${t.note})", style = MaterialTheme.typography.bodySmall, color = if (t.ready) Shades.good else Shades.waiting)
      if (!t.notDone.isNullOrEmpty()) MText("Checked, not done: ${t.notDone}", style = MaterialTheme.typography.bodySmall, color = scheme.error)
      if (!t.links.isNullOrEmpty()) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        for (l in t.links) AssistChip({ web.show(l.url) }, { MText(l.name) }, enabled = !l.url.isNullOrEmpty(), leadingIcon = { MIcon(painterResource(R.drawable.ic_link), null, Modifier.size(16.dp)) })
      }
      for (s in t.steps.orEmpty()) LayoutRow(Modifier.fillMaxWidth().padding(start = (s.depth * 20).dp), verticalAlignment = Alignment.CenterVertically) {
        Checkbox(s.done, { on -> run { hub.list("Tick", JsonPrimitive(s.id), JsonPrimitive(on)) } }, enabled = s.id.isNotEmpty())
        MText(s.title, style = MaterialTheme.typography.bodyMedium, color = if (s.done) scheme.onSurfaceVariant else scheme.onSurface, textDecoration = if (s.done) TextDecoration.LineThrough else null)
      }
      val has = !t.session.isNullOrEmpty()
      if (!has) OutlinedTextField(details, { details = it }, Modifier.fillMaxWidth(), label = { MText("Details for the session (optional)") }, maxLines = 5)
      LayoutRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        Button({ busy = true; run { onOpen(hub.work(id, details.trim())) } }, enabled = !busy) { MText(if (has) "Open Session" else "Start Session") }
        TextButton(onDone) { MText("Done") }
        TextButton({ editing = true }) { MText("Edit") }
        if (busy) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
      }
      error?.let { MText(it, color = scheme.error) }
      MText("Kind", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
      FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        for ((kind, name) in KINDS) FilterChip(kind == t.kind.orEmpty(), { run { hub.list("SetKind", JsonPrimitive(id), JsonPrimitive(kind)) } }, { MText(name) })
        FilterChip(t.back, { run { hub.list("SetNotNow", JsonPrimitive(id), JsonPrimitive(!t.back), JsonPrimitive(OffsetDateTime.now().format(DateTimeFormatter.ISO_OFFSET_DATE_TIME))) } }, { MText("Not today") })
      }
      MText("Priority", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
      FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        for (p in 1..5) FilterChip(p == t.priority, { run { hub.list("SetPriority", JsonPrimitive(id), JsonPrimitive(if (p == t.priority) 0 else p)) } }, { MText("P$p") })
      }
    }
  }
  if (editing) TextDialog("Edit the Task", t.text, "Title | details", "Save", { editing = false }) { text -> run { hub.list("Reword", JsonPrimitive(id), JsonPrimitive(text)) } }
}

private fun androidx.compose.ui.platform.UriHandler.show(url: String?) {
  if (url != null && url.startsWith("http")) runCatching { openUri(url) }
}

@Composable
private fun TextDialog(title: String, was: String, hint: String, ok: String, onClose: () -> Unit, onText: (String) -> Unit) {
  var text by rememberSaveable { mutableStateOf(was) }
  val focus = remember { FocusRequester() }
  LaunchedEffect(Unit) { focus.requestFocus() }
  AlertDialog(
    onDismissRequest = onClose,
    title = { MText(title) },
    text = { OutlinedTextField(text, { text = it }, Modifier.fillMaxWidth().focusRequester(focus), placeholder = { MText(hint) }, maxLines = 8) },
    confirmButton = { TextButton({ onClose(); onText(text.trim()) }, enabled = text.isNotBlank()) { MText(ok) } },
    dismissButton = { TextButton(onClose) { MText("Cancel") } },
  )
}

// --- Inbox -----------------------------------------------------------------------------------

/** A time, short: 14:05 today, "Tue 14:05" this week, else "3 Dec". */
fun shortTime(at: String?, today: LocalDate = LocalDate.now(), zone: ZoneId = ZoneId.systemDefault()): String {
  val t = at?.let { runCatching { OffsetDateTime.parse(it).atZoneSameInstant(zone) }.getOrNull() } ?: return ""
  if (t.year < 2000) return ""
  val day = t.toLocalDate()
  return t.format(DateTimeFormatter.ofPattern(if (day == today) "HH:mm" else if (day > today.minusDays(6)) "EEE HH:mm" else "d MMM"))
}

/** Who and where things are from, and when the newest came. */
fun feedMeta(items: List<FeedItem>): String {
  val who = items.map { it.who }.filter { it.isNotEmpty() }.distinct()
  val newest = items.maxByOrNull { i -> i.at?.let { runCatching { OffsetDateTime.parse(it).toEpochSecond() }.getOrNull() } ?: 0 }
  return listOf((who.take(2) + if (who.size > 2) listOf("…") else emptyList()).joinToString(", "), items.map { it.source }.filter { it.isNotEmpty() }.distinct().joinToString(", "), shortTime(newest?.at))
    .filter { it.isNotEmpty() }.joinToString(" · ")
}

fun feedStatus(f: Feed): String = when {
  f.looking -> "Looking…"
  f.failed == "none" || f.failed == "off" -> ""
  !f.failed.isNullOrEmpty() -> "Failed: ${f.failed}"
  shortTime(f.at).isNotEmpty() -> "Looked at ${shortTime(f.at)}"
  else -> "Not looked yet"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun InboxScreen(hub: Hub, bar: @Composable () -> Unit) {
  val lists by hub.lists.collectAsStateWithLifecycle()
  val home by hub.home.collectAsStateWithLifecycle()
  val scope = rememberCoroutineScope()
  val snack = remember { SnackbarHostState() }
  var query by rememberSaveable { mutableStateOf<String?>(null) }
  var open by rememberSaveable { mutableStateOf(listOf<String>()) }
  var menu by remember { mutableStateOf(false) }
  var gone by remember { mutableStateOf(setOf<String>()) } // here already, not there yet
  BackHandler(query != null) { query = null }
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
  val feed = lists.page?.feed
  val acts = object : Acts {
    override fun star(items: List<FeedItem>, on: Boolean) = run { hub.list("StarFeed", JsonPrimitive(on), keys(items)) }
    override fun archive(items: List<FeedItem>) = away(items) { hub.list("DismissFeed", keys(items)) }
    override fun task(title: String, detail: String, items: List<FeedItem>) = away(items) {
      hub.list("TaskOfFeed", JsonPrimitive(title), JsonPrimitive(detail), keys(items))
      scope.launch { snack.showSnackbar("Added to To-do") }
    }
    private fun keys(items: List<FeedItem>) = JsonArray(items.map { JsonPrimitive(it.key) })
    private fun away(items: List<FeedItem>, what: suspend () -> Unit) = run {
      val keys = items.map { it.key }.toSet()
      gone = gone + keys
      try {
        what()
      } finally {
        gone = gone - keys
      }
    }
  }
  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    bottomBar = bar,
    topBar = {
      TopAppBar(title = {
        if (query != null) SearchField(query!!, { query = it }, "Search in Inbox")
        else if (lists.all.size > 1) ListPicker(lists, home) { // each list has an inbox of its own
          hub.seen()
          hub.pickList(it)
        } else Column {
          MText(Place.INBOX.title)
          val sub = if (!home.connected) "Not connected" else feed?.let { feedStatus(it) }.orEmpty()
          if (sub.isNotEmpty()) MText(sub, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
      }, actions = {
        if (query != null) {
          IconButton(onClick = { query = null }) { MIcon(painterResource(R.drawable.ic_close), "Close the search") }
          return@TopAppBar
        }
        if (feed?.looking == true) CircularProgressIndicator(Modifier.padding(12.dp).size(20.dp), strokeWidth = 2.dp)
        else IconButton(onClick = { run { hub.list("LookAtFeed") } }, enabled = feed != null) { MIcon(painterResource(R.drawable.ic_refresh), "Look now") }
        IconButton(onClick = { query = "" }) { MIcon(painterResource(R.drawable.ic_search), "Search") }
        IconButton(onClick = { menu = true }) { MIcon(painterResource(R.drawable.ic_more), "Menu") }
        DropdownMenu(menu, { menu = false }) {
          DropdownMenuItem({ MText("Mark all seen") }, onClick = { menu = false; run { hub.list("SeeFeed") } }, enabled = (feed?.unseen ?: 0) > 0)
          DropdownMenuItem({ MText("Archive all but the starred") }, onClick = { menu = false; run { hub.list("DismissFeed", JsonArray(listOf(JsonPrimitive("")))) } }, enabled = feed != null)
        }
      })
    },
  ) { pad ->
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = pad.calculateTopPadding(), bottom = pad.calculateBottomPadding() + 24.dp)) {
      val feed = lists.page?.feed // read here once, as in TodoScreen
      if (nothingYet(hub, lists.error, feed != null, home) || feed == null) return@LazyColumn
      if (lists.all.size > 1 && query == null) item("status") {
        val status = feedStatus(feed)
        if (status.isNotEmpty()) MText(status, Modifier.padding(horizontal = 16.dp), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
      }
      val f = found(feed, query.orEmpty(), gone)
      if (f.loose.isEmpty() && f.topics.isEmpty()) {
        item("none") {
          Quiet(when {
            !query.isNullOrBlank() -> "Nothing found"
            feed.failed == NO_SOURCES -> "What is new for you, in one place. Connect your mail, Slack, Jira or calendar to Claude (in claude.ai, Settings → Connectors), and it is summed up here by topic. It only reads."
            feed.failed == ALL_OFF -> "Every source is off. Turn one on in the desktop app"
            else -> "Nothing new"
          })
        }
        return@LazyColumn
      }
      val toggle = { key: String -> open = if (key in open) open - key else open + key }
      val isOpen = { key: String -> key in open || !query.isNullOrBlank() }
      if (f.loose.isNotEmpty()) {
        if (f.topics.isNotEmpty()) item("just in") { Header("Just in") }
        items(f.loose, { "loose/" + it.key }) { InboxCard { ItemView(it, acts) } }
      }
      for ((title, topics) in listOf("Needs you" to f.topics.filter { it.needs }, "Good to know" to f.topics.filter { !it.needs })) {
        if (topics.isEmpty()) continue
        item(title) { Header(title) }
        items(topics, { "topic/" + it.name }) { TopicView(it, isOpen, toggle, acts) }
      }
    }
  }
}

const val NO_SOURCES = "none"
const val ALL_OFF = "off"

/** What a search leaves of the feed, without what goes away just now. */
fun found(f: Feed, query: String, gone: Set<String>): Feed {
  val fits = { i: FeedItem, topic: String -> i.key !in gone && (query.isBlank() || fits(query, i.title, i.detail, i.who, i.source, topic)) }
  return f.copy(
    loose = f.loose.filter { fits(it, "") },
    topics = f.topics.map { t -> t.copy(parts = t.parts.map { p -> p.copy(items = p.items.filter { fits(it, t.name + " " + t.summary.orEmpty() + " " + p.title.orEmpty()) }) }.filter { it.items.isNotEmpty() }) }.filter { it.parts.isNotEmpty() },
  )
}

private interface Acts {
  fun star(items: List<FeedItem>, on: Boolean)
  fun archive(items: List<FeedItem>)
  fun task(title: String, detail: String, items: List<FeedItem>)
}

@Composable
private fun InboxCard(content: @Composable () -> Unit) =
  Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 5.dp), colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow)) {
    Column(Modifier.padding(start = 14.dp, end = 6.dp, top = 10.dp, bottom = 2.dp)) { content() }
  }

@Composable
private fun TopicView(t: Topic, isOpen: (String) -> Boolean, toggle: (String) -> Unit, acts: Acts) = InboxCard {
  val items = t.items
  val new = items.count { it.new }
  LayoutRow(Modifier.fillMaxWidth().clickable { toggle(t.name) }.padding(end = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    MText(t.summary?.ifEmpty { null } ?: t.name, Modifier.weight(1f), fontWeight = if (new > 0) FontWeight.SemiBold else null)
    if (new > 0) Badge { MText("$new") }
    MIcon(painterResource(if (isOpen(t.name)) R.drawable.ic_up else R.drawable.ic_down), if (isOpen(t.name)) "Hide" else "Show", Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
  }
  Foot(items, t.name, t.summary.orEmpty(), acts)
  if (isOpen(t.name)) Column(Modifier.padding(start = 10.dp, bottom = 6.dp)) {
    for (p in t.parts) {
      if (p.items.size == 1) {
        ItemView(p.items[0], acts)
        continue
      }
      val key = t.name + "\n" + p.title
      LayoutRow(Modifier.fillMaxWidth().clickable { toggle(key) }.padding(top = 8.dp, end = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        MText(p.title.orEmpty(), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, fontWeight = if (p.items.any { it.new }) FontWeight.SemiBold else null)
        MText("×${p.items.size}", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
      }
      Foot(p.items, p.title.orEmpty(), p.items[0].detail, acts)
      if (isOpen(key)) Column(Modifier.padding(start = 10.dp)) { for (i in p.items) ItemView(i, acts) }
    }
  }
}

@Composable
private fun ItemView(i: FeedItem, acts: Acts) {
  val web = LocalUriHandler.current
  Column(Modifier.fillMaxWidth().clickable(i.link.isNotEmpty()) { web.show(i.link) }.padding(top = 6.dp, end = 8.dp)) {
    MText(i.title, style = MaterialTheme.typography.bodyMedium, fontWeight = if (i.new) FontWeight.SemiBold else null, color = if (i.link.isEmpty()) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.primary)
    if (i.detail.isNotEmpty()) MText(i.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
  }
  Foot(listOf(i), i.title, i.detail, acts)
}

/** From whom and when, and what can be done with all of it. */
@Composable
private fun Foot(items: List<FeedItem>, title: String, detail: String, acts: Acts) {
  val web = LocalUriHandler.current
  val quiet = MaterialTheme.colorScheme.onSurfaceVariant
  LayoutRow(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
    MText(feedMeta(items), Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.labelMedium, color = quiet)
    val act = @Composable { icon: Int, tip: String, tint: androidx.compose.ui.graphics.Color, what: () -> Unit ->
      IconButton(what, Modifier.size(40.dp)) { MIcon(painterResource(icon), tip, Modifier.size(20.dp), tint = tint) }
    }
    val link = items.map { it.link }.distinct().singleOrNull()?.ifEmpty { null }
    if (link != null) act(R.drawable.ic_link, "Open", quiet) { web.show(link) }
    val starred = items.any { it.star }
    act(if (starred) R.drawable.ic_starred else R.drawable.ic_star, if (starred) "Unstar" else "Star", if (starred) Shades.waiting else quiet) { acts.star(items, !starred) }
    act(R.drawable.ic_add, "Add to To-do", quiet) { acts.task(title, detail, items) }
    act(R.drawable.ic_archive, "Archive", quiet) { acts.archive(items) }
  }
}
