package pl.ninozaur.terminus

import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text as MText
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.io.IOException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/** Opens one session at a time; [now] is the row it was asked with. */
class Opener(private val scope: CoroutineScope, private val snack: SnackbarHostState, private val onOpen: (SessionRef) -> Unit) {
  var now by mutableStateOf<String?>(null)
    private set

  fun go(id: String, what: suspend () -> SessionRef) {
    if (now != null) return
    now = id
    scope.launch {
      try {
        onOpen(what())
      } catch (e: IOException) {
        snack.showSnackbar(e.message ?: "That did not work")
      } finally {
        now = null
      }
    }
  }
}

/** Whether a project lists a session as its own, as in the desktop app (project.Has). */
fun has(p: Project, id: String, cwd: String): Boolean {
  val folder = p.folder.orEmpty().trimEnd('/')
  if (folder.isEmpty() && p.sessions.isNullOrEmpty() || id in p.sessions.orEmpty()) return true
  return folder.isNotEmpty() && (cwd.trimEnd('/') + "/").startsWith("$folder/")
}

/** The sessions that are open nowhere, by what is searched for, or else the project's; null: all. */
fun closedSessions(h: Home, earlier: List<Pair<String, Earlier>>, project: Project?, query: String): List<Pair<String, Earlier>> {
  val open = h.sessions.values.flatten().map { it.id } + h.spaces.filter { it.closed == 0L }.flatMap { s -> s.tabs.orEmpty().mapNotNull { it.id } }
  val not = open.toSet()
  return earlier.filter { (_, e) -> e.id !in not && if (query.isBlank()) project == null || has(project, e.id, e.cwd) else fits(query, e.title, e.cwd) }
}

/** The open sessions with these words in their title, project or folder. */
fun openSessions(h: Home, query: String): List<Entry> = groups(h).filter { (it.space?.closed ?: 0) == 0L }
  .flatMap { g -> g.entries.filter { fits(query, it.title, g.title, it.state?.cwd ?: it.tab?.cwd) } }

/** Where a new session of a project starts. */
fun folderOf(s: Space): String? = s.project?.folder?.ifEmpty { null } ?: s.tabs?.lastOrNull { it.file.isNullOrEmpty() && it.cwd.isNotEmpty() }?.cwd

private const val MOST = 200 // sessions listed
private const val FOLDERS = 15

/** As the desktop's "Open a Session": a new one in a folder, one from before, or by a search also an open one. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun OpenScreen(hub: Hub, onBack: () -> Unit, onOpen: (SessionRef) -> Unit) {
  val home by hub.home.collectAsStateWithLifecycle()
  val scope = rememberCoroutineScope()
  val snack = remember { SnackbarHostState() }
  val opener = remember { Opener(scope, snack, onOpen) }
  var q by rememberSaveable { mutableStateOf("") }
  var at by rememberSaveable { mutableStateOf("") } // the computer for a new one
  val there = at.takeIf { id -> home.sessions.containsKey(id) }.orEmpty() // it can be reached
  var folders by rememberSaveable { mutableStateOf(false) }
  var earlier by remember { mutableStateOf<List<Pair<String, Earlier>>?>(null) }
  LaunchedEffect(home.connected) { if (home.connected) earlier = hub.earlier() }
  BackHandler { if (q.isNotEmpty()) q = "" else onBack() }
  val picked = hub.picked()
  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    topBar = {
      TopAppBar(
        title = { SearchField(q, { q = it }, "Search all sessions", focused = false) },
        navigationIcon = { IconButton(onClick = onBack) { MIcon(painterResource(R.drawable.ic_back), "Back") } },
        actions = {
          if (q.isNotEmpty()) IconButton(onClick = { q = "" }) { MIcon(painterResource(R.drawable.ic_close), "Clear the search") }
          else MIcon(painterResource(R.drawable.ic_search), null, Modifier.padding(end = 16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        },
      )
    },
  ) { pad ->
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = pad.calculateTopPadding(), bottom = pad.calculateBottomPadding() + 24.dp)) {
      val all = earlier // read here once
      if (!home.connected) item("offline") { Banner(home.trouble ?: "Connecting…") {} }
      if (q.isBlank()) {
        item("new") { Header("New session") }
        val reached = home.computers.filter { it.id in home.sessions }
        if (reached.isNotEmpty()) item("on") {
          LayoutRow(Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(there == "", { at = "" }, { MText("On ${hub.computer.value?.name?.ifEmpty { null } ?: "the main computer"}") })
            for (k in reached) FilterChip(there == k.id, { at = k.id }, { MText("On ${k.name}") })
          }
        }
        val projects = (if (picked != null) listOf(picked) else openProjects(home)).mapNotNull { s -> folderOf(s)?.let { s to it } }
        items(projects, { "new/" + it.first.id }) { (s, folder) ->
          OpenRow("In " + projectName(s), short(folder), opener.now == "new/${s.id}", R.drawable.ic_add) { opener.go("new/${s.id}") { if (there == "") hub.create(s, folder) else hub.create(s, hub.folderOn(there, folder), at = there) } }
        }
        item("folders") {
          OpenRow("In another folder", "One you used before", false, if (folders) R.drawable.ic_up else R.drawable.ic_down) { folders = !folders }
        }
        if (folders) {
          val taken = projects.map { it.second.trimEnd('/') }.toSet()
          val known = all.orEmpty().filter { it.first == there && it.second.cwd.isNotEmpty() }.map { it.second.cwd.trimEnd('/') }.distinct().filter { it !in taken }.take(FOLDERS)
          items(known, { "folder/$it" }) { f ->
            OpenRow(f.substringAfterLast('/').ifEmpty { f }, short(f), opener.now == "folder/$f", null) { opener.go("folder/$f") { hub.create(picked ?: spaceOf(home.spaces, f).takeIf { there == "" }, f, at = there) } }
          }
        }
      }
      val open = if (q.isBlank()) emptyList() else openSessions(home, q) // the main screen has them all
      if (open.isNotEmpty()) {
        item("open") { Header("Open now") }
        items(open, { "at/" + it.id }) { e ->
          SessionLine(e, home, opener.now == "at/" + e.id) { opener.go("at/" + e.id) { if (e.state != null) SessionRef(e.computer, e.state.key) else hub.open(e.tab!!) } }
        }
      }
      val found = closedSessions(home, all.orEmpty(), picked?.project, q)
      item("earlier") {
        when {
          all == null -> Box(Modifier.fillMaxWidth().padding(32.dp), Alignment.Center) { CircularProgressIndicator() }
          found.isNotEmpty() -> Header("Earlier sessions")
          q.isNotBlank() -> if (open.isEmpty()) Quiet("Nothing found")
          picked != null -> Quiet("No earlier sessions in this project. Search to find the others.")
          else -> Quiet("No earlier sessions")
        }
      }
      items(found.take(MOST), { (at, e) -> "earlier/$at/${e.id}" }) { (at, e) ->
        EarlierRow(at, e, home, opener.now == "earlier/$at/${e.id}") { opener.go("earlier/$at/${e.id}") { hub.resume(at, e, picked) } }
      }
      if (found.size > MOST) item("more") { Quiet("Search to find the other ${found.size - MOST}") }
    }
  }
}

/** The end of a long path. */
private fun short(path: String): String = path.trimEnd('/').split('/').let { if (it.size > 4) "…/" + it.takeLast(3).joinToString("/") else path }

@Composable
private fun OpenRow(title: String, about: String, busy: Boolean, icon: Int?, onClick: () -> Unit) {
  val scheme = MaterialTheme.colorScheme
  LayoutRow(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
    Box(Modifier.size(24.dp), Alignment.Center) {
      if (busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
      else if (icon != null) MIcon(painterResource(icon), null, tint = scheme.onSurfaceVariant)
    }
    Column(Modifier.weight(1f)) {
      MText(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
      MText(about, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
    }
  }
}

/** A session that is open nowhere. */
@Composable
fun EarlierRow(at: String, e: Earlier, home: Home, busy: Boolean, onClick: () -> Unit) {
  LayoutRow(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
    Column(Modifier.weight(1f)) {
      MText(e.title.ifEmpty { "Without a name" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
      val on = if (at == "") null else home.computers.firstOrNull { it.id == at }?.name?.let { "on $it" }
      MText(listOfNotNull(e.cwd.trimEnd('/').substringAfterLast('/'), ago(e.time), on).joinToString(" · "), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
  }
}
