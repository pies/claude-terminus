package pl.ninozaur.terminus

import android.Manifest
import android.os.Build
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row as LayoutRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.time.OffsetDateTime
import kotlinx.coroutines.launch

/** A session in the list: a project's tab, or one that is open in none. */
data class Entry(val id: String, val computer: String, val tab: Tab?, val state: State?) {
  val title = state?.title?.ifEmpty { null } ?: tab?.title?.ifEmpty { null } ?: "New session"
  val icon = (state?.icon?.icon ?: tab?.icon)?.takeIf { it.isNotEmpty() && !it.startsWith("icon:") }
}

data class Group(val space: Space?, val title: String, val entries: List<Entry>)

fun groups(h: Home): List<Group> {
  val taken = mutableSetOf<Pair<String, String>>()
  val out = h.spaces.map { s ->
    val entries = s.tabs.orEmpty().filter { it.file.isNullOrEmpty() && !it.todo && !it.id.isNullOrEmpty() }.map { t ->
      val at = t.computer.orEmpty()
      val state = h.sessions[at]?.firstOrNull { it.id == t.id || it.key == t.id }
      if (state != null) taken += at to state.key
      Entry("${s.id}/${t.key}", at, t, state)
    }
    val icon = s.project?.icon?.takeIf { it.isNotEmpty() && !it.startsWith("icon:") }
    Group(s, listOfNotNull(icon, s.project?.name ?: "No project").joinToString(" "), entries)
  }.filter { it.space?.project != null || it.entries.isNotEmpty() }
  val rest = h.sessions.flatMap { (at, all) -> all.filter { (at to it.key) !in taken }.map { Entry("open/$at/${it.key}", at, null, it) } }
  return if (rest.isEmpty()) out else out + Group(null, "Other sessions", rest)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(hub: Hub, bar: @Composable () -> Unit, onTold: () -> Unit, onOther: () -> Unit, onOpen: (SessionRef) -> Unit) {
  val home by hub.home.collectAsStateWithLifecycle()
  val computer by hub.computer.collectAsStateWithLifecycle()
  val notify by hub.notify.collectAsStateWithLifecycle()
  val update by hub.update.collectAsStateWithLifecycle()
  val updating by Updater.now.collectAsStateWithLifecycle()
  val context = LocalContext.current
  val scope = rememberCoroutineScope()
  val list = rememberLazyListState()
  val snack = remember { SnackbarHostState() }
  var turned by rememberSaveable { mutableStateOf(listOf<String>()) } // groups that are folded here but not there, or the other way round
  val turn = { g: String -> turned = if (g in turned) turned - g else turned + g }
  var showClosed by rememberSaveable { mutableStateOf(false) }
  var menu by remember { mutableStateOf(false) }
  var leaving by remember { mutableStateOf(false) }
  val turnOn = {
    hub.setNotify(true)
    StayConnected.start(context)
    Unit
  }
  val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
    if (ok) turnOn() else scope.launch { snack.showSnackbar("Notifications are blocked for Terminus in Android's settings") }
  }
  val setNotify = { on: Boolean ->
    if (!on) {
      hub.setNotify(false)
      StayConnected.stop(context)
    } else if (Build.VERSION.SDK_INT >= 33) ask.launch(Manifest.permission.POST_NOTIFICATIONS) else turnOn()
  }
  val opener = remember { Opener(scope, snack, onOpen) }
  val opening = opener.now
  val go = opener::go
  val all = remember(home) { groups(home) }
  val recent by hub.recent.collectAsStateWithLifecycle()
  val picked = openProjects(home).firstOrNull { it.id == recent.firstOrNull() } // what needs the user shows from all
  val open = { e: Entry -> go(e.id) { if (e.state != null) SessionRef(e.computer, e.state.key) else hub.open(e.tab!!) } }

  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    bottomBar = bar,
    floatingActionButton = {
      if (home.connected) ExtendedFloatingActionButton({ MText("Open a Session") }, { MIcon(painterResource(R.drawable.ic_add), "Open a Session") }, onOther, expanded = list.firstVisibleItemIndex == 0)
    },
    topBar = {
      TopAppBar(title = { ProjectPicker(hub) }, actions = {
        IconButton(onClick = onTold) { MIcon(painterResource(R.drawable.ic_bell), "Notifications") }
        IconButton(onClick = { menu = true }) { MIcon(painterResource(R.drawable.ic_more), "Menu") }
        DropdownMenu(menu, { menu = false }) {
          DropdownMenuItem({ MText("Notifications") }, onClick = { setNotify(notify != true) }, trailingIcon = { Switch(notify == true, { setNotify(it) }) })
          DropdownMenuItem({ MText("Disconnect from ${computer?.name}…") }, onClick = { menu = false; leaving = true })
          val mine = remember { context.packageManager.getPackageInfo(context.packageName, 0) }
          DropdownMenuItem({ MText("Version ${mine.versionName}", color = MaterialTheme.colorScheme.onSurfaceVariant) }, onClick = { menu = false; hub.checkUpdate() })
        }
      })
    },
  ) { pad ->
    LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(top = pad.calculateTopPadding(), bottom = pad.calculateBottomPadding() + 88.dp)) {
      if (!home.connected && home.trouble != null) item("trouble") {
        Banner(home.trouble!!) { TextButton(onClick = { hub.wake() }) { MText("Try Again") } }
      }
      else if (!home.connected) item("connecting") { MText("Connecting to ${computer?.name}…", Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
      update?.let { b ->
        item("update") {
          when (val u = updating) {
            is Updater.Loading -> Banner("Getting version ${b.version}…") { LinearProgressIndicator({ u.part }, Modifier.fillMaxWidth()) }
            is Updater.Installing -> Banner("Installing version ${b.version}…") {}
            else -> Banner(if (u is Updater.Failed) u.why else "An update of this app is ready: ${b.version}") {
              Button(onClick = { hub.scope.launch { Updater.update(context.applicationContext, hub, b) } }) { MText(if (u is Updater.Failed) "Try Again" else "Update") }
            }
          }
        }
      }
      if (notify == null && home.connected) item("notify") {
        Banner("Get a notification when Claude needs you, or has finished, in a session you last used on this phone? Terminus stays connected in the background for that.") {
          TextButton(onClick = { hub.setNotify(false) }) { MText("Not Now") }
          Button(onClick = { setNotify(true) }) { MText("Turn On") }
        }
      }
      val waiting = all.flatMap { it.entries }.filter { it.state?.state == "waiting" }
      if (waiting.isNotEmpty()) {
        item("needs") { Header("Needs you") }
        items(waiting, { "needs/" + it.id }) { SessionLine(it, home, opening == it.id) { open(it) } }
      }
      val (closed, shown) = (if (picked == null) all else all.filter { it.space?.id == picked.id }).partition { (it.space?.closed ?: 0) > 0 && it.entries.none { e -> e.state?.busy == true || e.state?.state == "waiting" } }
      for (g in shown) group(g, home, opening, turned, turn, open)
      if (closed.isNotEmpty()) {
        item("closed") {
          LayoutRow(Modifier.fillMaxWidth().clickable { showClosed = !showClosed }.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            MText("Closed projects (${closed.size})", Modifier.weight(1f), color = MaterialTheme.colorScheme.onSurfaceVariant)
            MIcon(painterResource(if (showClosed) R.drawable.ic_up else R.drawable.ic_down), null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
          }
        }
        if (showClosed) for (g in closed) group(g, home, opening, turned, turn, open)
      }
      if (!home.loaded && home.trouble == null) item("loading") {
        Box(Modifier.fillMaxWidth().padding(48.dp), Alignment.Center) { CircularProgressIndicator() }
      }
    }
  }
  if (leaving) AlertDialog(
    onDismissRequest = { leaving = false },
    title = { MText("Disconnect from ${computer?.name}?") },
    text = { MText("To use it again, you scan a new code. Nothing happens to its sessions.") },
    confirmButton = { TextButton(onClick = { leaving = false; StayConnected.stop(context); hub.leave() }) { MText("Disconnect") } },
    dismissButton = { TextButton(onClick = { leaving = false }) { MText("Cancel") } },
  )
}

fun ago(time: String): String? = runCatching {
  DateUtils.getRelativeTimeSpanString(OffsetDateTime.parse(time).toInstant().toEpochMilli(), System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()
}.getOrNull()

private fun LazyListScope.group(g: Group, home: Home, opening: String?, turned: List<String>, turn: (String) -> Unit, open: (Entry) -> Unit) {
  val id = g.space?.id ?: "other"
  item("head/$id") {
    Header(g.title)
  }
  val folded = { of: String -> (g.space?.groups.orEmpty().firstOrNull { it.id == of }?.folded == true) != (of in turned) }
  items(lines(g.entries, folded), { it.entry.id }) { l -> SessionLine(l.entry, home, opening == l.entry.id, l, l.group?.let { folded(it) } == true, turn) { open(l.entry) } }
}

@Composable
fun Header(text: String, end: @Composable () -> Unit = {}) {
  LayoutRow(Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp, top = 12.dp), verticalAlignment = Alignment.CenterVertically) {
    MText(text, Modifier.weight(1f).padding(vertical = 8.dp), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary, fontWeight = FontWeight.Bold)
    end()
  }
}

@Composable
fun Banner(text: String, buttons: @Composable () -> Unit) {
  Card(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)) {
    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
      MText(text)
      LayoutRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) { buttons() }
    }
  }
}

/** What a session does now, in a line. */
fun progress(s: State): String {
  val step = stepOf(s.todos?.get(""))
  return when {
    s.state == "waiting" -> s.waiting?.ifEmpty { null } ?: "Waits for you"
    s.state == "error" -> "Stopped: ${s.error.orEmpty()}"
    !s.retry.isNullOrEmpty() -> s.retry
    s.compacting -> "Compacting…"
    s.busy && step != null && step.current.isNotEmpty() -> step.current
    s.busy -> "Working…"
    !s.background.isNullOrEmpty() -> "In the background: " + s.background[0].text
    s.interrupted -> "You stopped it"
    else -> ""
  }
}

@Composable
fun SessionLine(e: Entry, home: Home, opening: Boolean, line: Line? = null, folded: Boolean = false, onTurn: (String) -> Unit = {}, onClick: () -> Unit) {
  val s = e.state
  val scheme = MaterialTheme.colorScheme
  LayoutRow(
    Modifier.fillMaxWidth().clickable(onClick = onClick).padding(start = if (line?.under == true) 40.dp else 16.dp, end = 16.dp, top = if (line?.under == true) 7.dp else 10.dp, bottom = if (line?.under == true) 7.dp else 10.dp),
    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
  ) {
    Box(Modifier.size(24.dp), Alignment.Center) { StateDot(if (opening) "opening" else s?.state.orEmpty(), e.icon) }
    Column(Modifier.weight(1f)) {
      MText(e.title, maxLines = 1, overflow = TextOverflow.Ellipsis, color = if (s == null) scheme.onSurfaceVariant else scheme.onSurface)
      val text = s?.let { progress(it) }.orEmpty()
      if (text.isNotEmpty()) MText(text, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = when (s?.state) {
        "waiting" -> Shades.waiting
        "error" -> scheme.error
        else -> scheme.onSurfaceVariant
      })
      if (e.computer != "") MText("on " + (home.computers.firstOrNull { it.id == e.computer }?.name ?: "another computer"), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
      val step = s?.let { stepOf(it.todos?.get("")) }
      if (step != null && (s.busy || step.done < step.count)) LinearProgressIndicator({ step.done.toFloat() / step.count }, Modifier.fillMaxWidth().padding(top = 5.dp), drawStopIndicator = {})
    }
    stepOf(s?.todos?.get(""))?.let { if (s?.busy == true || it.done < it.count) MText("${it.done}/${it.count}", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant) }
    line?.group?.let { g ->
      LayoutRow(Modifier.clickable { onTurn(g) }.padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        if (folded) MText("+${line.more}", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
        MIcon(painterResource(if (folded) R.drawable.ic_down else R.drawable.ic_up), if (folded) "Show its group" else "Fold its group", tint = scheme.onSurfaceVariant)
      }
    }
  }
}

/** A session's icon, or what it does as one. */
@Composable
fun StateDot(state: String, icon: String?) {
  when {
    state == "working" || state == "opening" -> CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
    state == "waiting" -> MText("●", color = Shades.waiting)
    state == "error" -> MText("●", color = MaterialTheme.colorScheme.error)
    icon != null -> MText(icon, fontSize = 18.sp)
    else -> MText("○", color = MaterialTheme.colorScheme.outline)
  }
}
