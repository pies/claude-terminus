package pl.ninozaur.terminus

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.util.Base64
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** All that the main screen shows. */
data class Home(
  val connected: Boolean = false,
  val trouble: String? = null, // why not
  val spaces: List<Space> = emptyList(),
  val sessions: Map<String, List<State>> = emptyMap(), // by computer; "": the one the phone is paired with
  val limits: Map<String, Map<String, List<Limit>>> = emptyMap(), // by computer and account
  val computers: List<Known> = emptyList(), // the others
  val loaded: Boolean = false, // the lists came at least once
)

/** The open project whose folder it is, or else that has a session there. */
fun spaceOf(all: List<Space>, cwd: String): Space? {
  val open = all.filter { it.project != null && it.closed == 0L }
  return open.firstOrNull { it.project?.folder?.trimEnd('/') == cwd.trimEnd('/') } ?: open.firstOrNull { s -> s.tabs.orEmpty().any { it.computer.isNullOrEmpty() && it.file.isNullOrEmpty() && it.cwd.trimEnd('/') == cwd.trimEnd('/') } }
}

/** The sessions with their focus on this device, as the servers say now; those they say nothing of stay. */
fun focused(was: List<String>, all: List<State>, me: String): List<String> {
  val told = all.filter { !it.focus.isNullOrEmpty() && it.id.isNotEmpty() }
  val here = told.filter { it.focus == me }.map { it.id }
  return (was - told.filter { it.focus != me }.map { it.id }.toSet() + (here - was.toSet())).takeLast(1000)
}

/** The to-do list that shows, with Inbox; [all] are those there are. */
data class Lists(val all: List<ListInfo> = emptyList(), val id: String? = null, val page: Page? = null, val error: String? = null)

/** In place of a project's ID: all of them. */
const val ALL = "all"

private const val KEPT = 6 // conversations in memory

/** The projects that can be picked. */
fun openProjects(h: Home): List<Space> = h.spaces.filter { it.project != null && it.closed == 0L }

/** A project's list: its own, or else the main one, as in the desktop app. null: all projects. */
fun listFor(all: List<ListInfo>, project: Space?): ListInfo? {
  val main = all.firstOrNull { it.project.isNullOrEmpty() }
  val name = project?.project?.name ?: return main ?: all.firstOrNull()
  return all.firstOrNull { it.project == name } ?: main
}

/** Which session: on which computer ("": the paired one), its key there. */
data class SessionRef(val computer: String, val key: String)

/**
 * The app's connections, and what the servers last said. It works on one thread at a time
 * ([scope]); the screens read the flows.
 */
class Hub(private val context: Context) {
  private val one = Dispatchers.Default.limitedParallelism(1)
  val scope = CoroutineScope(SupervisorJob() + one)
  private val prefs = context.getSharedPreferences("terminus", Context.MODE_PRIVATE)

  private val _computer = MutableStateFlow(prefs.getString("computer", null)?.let { runCatching { json.decodeFromString<Computer>(it) }.getOrNull() })
  val computer: StateFlow<Computer?> = _computer
  private val _home = MutableStateFlow(Home())
  val home: StateFlow<Home> = _home
  private val _notices = MutableStateFlow<Map<String, List<Notice>>>(emptyMap())
  val notices: StateFlow<Map<String, List<Notice>>> = _notices
  private val _update = MutableStateFlow<AppBuild?>(null)
  /** A newer build of this app that the computer has. */
  val update: StateFlow<AppBuild?> = _update

  private val _lists = MutableStateFlow(Lists())
  val lists: StateFlow<Lists> = _lists
  private var showLists = false

  private val _recent = MutableStateFlow(prefs.getString("projects", "").orEmpty().split("\n").filter { it.isNotEmpty() })
  /** The projects used last on this phone ([ALL], or a space's ID), the latest first: that one shows. */
  val recent: StateFlow<List<String>> = _recent

  private val links = mutableMapOf<String, Link>()
  private val spaces = linkedMapOf<String, JsonObject>()
  private var spacesOrder: List<String> = emptyList()
  private var spacesDefaults: JsonObject? = null
  private val conversations = mutableMapOf<SessionRef, Conversation>()
  private val kept = LinkedHashMap<SessionRef, Conversation>() // the last ones left, so that they show at once; synchronized
  private var wanted = false

  /** One server: it stays connected while the app wants that. */
  private inner class Link(val id: String, val to: List<String>) {
    var k: Connection? = null
    val kick = Channel<Unit>(Channel.CONFLATED)
    val job = scope.launch {
      var pause = 1000L
      while (isActive) {
        val c = _computer.value ?: return@launch
        try {
          val (k, _) = Connection.open(c, to)
          this@Link.k = k
          pause = 1000L
          val start = scope.launch { runCatching { greeted(k) } }
          try {
            k.run { news(it) }
          } finally {
            start.cancel()
            k.close()
          }
          lost(null)
        } catch (e: ServerError) {
          lost(e.message)
          pause = 30_000L // it won't be different in a second
        } catch (e: java.io.IOException) {
          lost(e.message)
        } catch (e: kotlinx.serialization.SerializationException) {
          lost("The answer of ${c.name} was not understood")
        }
        withTimeoutOrNull(pause) { kick.receive() }
        pause = (pause * 2).coerceAtMost(30_000L)
      }
    }

    private fun lost(why: String?) {
      k = null
      _home.update { h ->
        if (id == "") h.copy(connected = false, trouble = why) else h.copy(sessions = h.sessions - id)
      }
      if (id != "") _notices.update { it - id }
      conversations.filterKeys { it.computer == id }.values.forEach { it.offline() }
    }

    private suspend fun greeted(k: Connection) {
      k.call(Call("follow"))
      if (id == "") {
        k.call(Call("spaces"))
        _home.update { it.copy(connected = true, trouble = null) }
        runCatching { k.call(Call("notices")) }
        checkUpdate()
        if (showLists) scope.launch { watchList() }
        runCatching { k.call(Call("computers")).computers.orEmpty() }.getOrNull()?.let { behind(it) }
      } else {
        runCatching { k.call(Call("notices")) }
      }
      conversations.filterKeys { it.computer == id }.values.forEach { watch(it) }
    }

    private suspend fun news(r: Reply) = withContext(one) {
      r.update?.let { u -> conversations[SessionRef(id, u.key)]?.take(u) }
      r.overview?.let { focused(it.sessions) }
      r.overview?.let { o -> _home.update { it.copy(sessions = it.sessions + (id to o.sessions.filter { s -> !s.check }), limits = if (o.limits == null) it.limits else it.limits + (id to o.limits)) } }
      r.notices?.let { n -> _notices.update { it + (id to n.all.orEmpty()) } }
      r.spaces?.let { if (id == "") take(it) }
      r.page?.let { p -> if (id == "") _lists.update { if (it.id == p.id) it.copy(page = p.page, error = null) else it } }
    }
  }

  private fun behind(all: List<Known>) {
    _home.update { it.copy(computers = all) }
    links.keys.filter { id -> id != "" && all.none { it.id == id } }.forEach { links.remove(it)?.end() }
    for (c in all) if (c.id !in links) links[c.id] = Link(c.id, c.way)
  }

  private fun Link.end() {
    job.cancel()
    k?.close()
  }

  private fun take(w: Workspace) {
    for (s in w.spaces.orEmpty()) s["id"]?.jsonPrimitive?.content?.let { spaces[it] = s }
    w.ids?.let { ids ->
      spaces.keys.retainAll(ids.toSet())
      spacesOrder = ids
    }
    w.defaults?.let { spacesDefaults = it }
    val list = spacesOrder.mapNotNull { spaces[it] } + spaces.filterKeys { it !in spacesOrder }.values
    _home.update { h -> h.copy(loaded = true, spaces = list.mapNotNull { runCatching { json.decodeFromJsonElement<Space>(it) }.getOrNull() }) }
    if (showLists) scope.launch { showList(_lists.value.id == null && _lists.value.all.isNotEmpty()) }
  }

  // --- being connected ---------------------------------------------------------------

  /** Connects, or finds out at once whether the connection is still good. */
  fun wake() = scope.launch {
    wanted = true
    if (_computer.value == null) return@launch
    if ("" !in links) links[""] = Link("", emptyList())
    for (l in links.values.toList()) {
      val k = l.k
      if (k == null) l.kick.trySend(Unit) else launch { k.check(4000) }
    }
    checkUpdate()
  }

  /** Lets go: nobody looks, and nobody wants notifications. */
  fun sleep() = scope.launch {
    wanted = false
    links.values.forEach { it.end() }
    links.clear()
    _home.update { it.copy(connected = false, trouble = null) }
    conversations.values.forEach { it.offline() }
  }

  init {
    // The network came back or changed: no need to wait for the next try.
    val net = context.getSystemService(ConnectivityManager::class.java)
    net.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
      override fun onAvailable(network: Network) {
        scope.launch { if (wanted) wake() }
      }
    })
    scope.launch {
      var n = 0
      while (true) { // a computer that sleeps, or left the network, says nothing of it
        delay(60_000)
        if (!wanted) continue
        links.values.toList().forEach { l -> l.k?.let { k -> launch { k.check(15_000) } } }
        if (++n % 5 == 0 || App.shown) checkUpdate()
      }
    }
  }

  suspend fun pair(l: PairLink) {
    val c = Computer(l.name, l.addrs, l.fingerprint)
    val (k, r) = Connection.open(c, pair = Auth(code = l.code, name = Build.MODEL))
    k.close()
    val p = r.paired ?: throw ServerError("${l.name} did not pair")
    withContext(one) {
      forget()
      val paired = c.copy(device = p.device, token = p.token)
      prefs.edit().putString("computer", json.encodeToString(paired)).commit()
      _computer.value = paired
      wake()
    }
  }

  /** Forgets the computer; it forgets the phone too, if it can be reached. */
  fun leave() = scope.launch {
    links[""]?.k?.let { k -> runCatching { k.call(Call("leave"), 3000) } }
    forget()
  }

  private fun forget() {
    links.values.forEach { it.end() }
    links.clear()
    conversations.clear()
    synchronized(kept) { kept.clear() }
    spaces.clear()
    prefs.edit().remove("computer").commit()
    _computer.value = null
    _home.value = Home()
    _notices.value = emptyMap()
    _update.value = null
    prefs.edit().remove("projects").apply()
    _recent.value = emptyList()
    _lists.value = Lists()
  }

  private fun link(computer: String): Connection = links[computer]?.k ?: throw Lost()

  suspend fun call(computer: String, c: Call, most: Long = 30_000): Reply =
    withContext(one) { link(computer) }.call(if (c.key != null) c.copy(from = me) else c, most)

  // --- sessions ----------------------------------------------------------------------

  /** Opens the session of a tab, if it isn't open. */
  suspend fun open(tab: Tab): SessionRef {
    val at = tab.computer.orEmpty()
    val id = tab.id ?: throw ServerError("This tab has no session yet")
    _home.value.sessions[at]?.firstOrNull { it.id == id || it.key == id }?.let { return SessionRef(at, it.key) }
    val r = call(at, Call("open", open = Open(id = id, resume = tab.fork == null, fork = tab.fork, at = tab.at, title = tab.title,
      mode = tab.mode, cwd = tab.cwd, account = tab.account, model = tab.model, effort = tab.effort, dirs = tab.dirs)))
    return SessionRef(at, r.key ?: throw ServerError("The session did not open"))
  }

  /** Starts a session in a project, and puts its tab there for the desktop app too. [at]: on another computer. */
  suspend fun create(space: Space?, folder: String, id: String = UUID.randomUUID().toString(), list: String? = null, at: String = ""): SessionRef {
    val default = { name: String -> spacesDefaults?.get(name)?.jsonPrimitive?.content?.ifEmpty { null } }
    var account = space?.project?.account?.ifEmpty { null } ?: default("account")
    if (at != "" && account != null && account !in call(at, Call("computer")).computer?.accounts.orEmpty()) account = null // it has other ones
    val mode = default("mode")
    val r = call(at, Call("open", open = Open(id = id, cwd = folder, account = account, mode = mode, list = list)))
    if (space != null) putTab(space, Tab(key = UUID.randomUUID().toString(), id = id, computer = at.ifEmpty { null }, cwd = folder, account = account, mode = mode))
    return SessionRef(at, r.key ?: throw ServerError("The session did not open"))
  }

  /** A folder of the paired computer, as it is called on another one. */
  suspend fun folderOn(at: String, folder: String): String {
    val here = call("", Call("computer")).computer?.home.orEmpty()
    return folderThere(folder, here, call(at, Call("computer")).computer?.home.orEmpty())
  }

  /** The sessions of all the computers that can be reached, the latest first. */
  suspend fun earlier(): List<Pair<String, Earlier>> = coroutineScope {
    withContext(one) { links.keys.toList() }
      .map { id -> async { runCatching { call(id, Call("earlier")) }.getOrNull()?.earlier.orEmpty().map { id to it } } }.awaitAll().flatten()
      .sortedByDescending { runCatching { java.time.OffsetDateTime.parse(it.second.time).toInstant() }.getOrDefault(java.time.Instant.EPOCH) }
  }

  /** Opens an earlier session, in the project [into], or else in that of its folder if there is one. */
  suspend fun resume(at: String, e: Earlier, into: Space? = null): SessionRef {
    val space = if (at == "") into ?: spaceOf(_home.value.spaces, e.cwd) else null
    val default = { name: String -> if (at == "") spacesDefaults?.get(name)?.jsonPrimitive?.content?.ifEmpty { null } else null }
    val account = space?.project?.account?.ifEmpty { null } ?: default("account")
    val mode = default("mode")
    val r = call(at, Call("open", open = Open(id = e.id, resume = true, title = e.title, cwd = e.cwd, account = account, mode = mode)))
    if (space != null) putTab(space, Tab(key = UUID.randomUUID().toString(), id = e.id, cwd = e.cwd, title = e.title, account = account, mode = mode))
    return SessionRef(at, r.key ?: throw ServerError("The session did not open"))
  }

  /** Adds a tab to a project, for the desktop app too. */
  private suspend fun putTab(space: Space, t: Tab) = change(space.id) { withTab(it, t) }

  /** Changes the tabs of a project, for the desktop app too. */
  private suspend fun change(space: String, how: (JsonObject) -> JsonObject) {
    for (again in 0 until 5) {
      val raw = withContext(one) { spaces[space] } ?: break
      try {
        call("", Call("space-put", space = how(raw)))
        break
      } catch (e: ServerError) { // the desktop app was first: again, with what it changed
        if (again == 4) throw e
        delay(400)
      }
    }
  }

  /** The tab of a session, and its project. */
  fun tabOf(at: String, id: String): Pair<Space, Tab>? = if (id.isEmpty()) null else
    _home.value.spaces.firstNotNullOfOrNull { s -> s.tabs.orEmpty().firstOrNull { it.id == id && it.computer.orEmpty() == at }?.let { s to it } }

  /** A session by its ID: an open one, one that has a tab, or one from before. */
  suspend fun find(at: String, id: String): SessionRef? {
    _home.value.sessions[at]?.firstOrNull { it.id == id || it.key == id }?.let { return SessionRef(at, it.key) }
    tabOf(at, id)?.let { return open(it.second) }
    return earlier().firstOrNull { it.second.id == id }?.let { resume(it.first, it.second) }
  }

  /** What a session that goes on from another one has of it. */
  private fun like(s: State, t: Tab?, id: String, title: String?, cwd: String = s.cwd) =
    Open(id = id, title = title, mode = s.mode, cwd = cwd, account = s.account?.ifEmpty { null }, model = t?.model, effort = t?.effort, dirs = t?.dirs)

  private fun tab(at: String, o: Open) = Tab(key = UUID.randomUUID().toString(), id = o.id, computer = at.ifEmpty { null }, cwd = o.cwd, account = o.account, model = o.model,
    mode = o.mode, title = o.title, effort = o.effort, dirs = o.dirs, fork = o.fork, at = o.at)

  /** Opens a copy of a session, in a tab of its own. */
  suspend fun copy(at: String, s: State, title: String?): SessionRef {
    val of = tabOf(at, s.id)
    val o = like(s, of?.second, UUID.randomUUID().toString(), title).copy(fork = s.id)
    val r = call(at, Call("open", open = o))
    if (of != null) change(of.first.id) { withTab(it, tab(at, o)) }
    return SessionRef(at, r.key ?: throw ServerError("The session did not open"))
  }

  /** A copy for a talk beside the main session, in one group with it. [question]: it goes on from that. */
  suspend fun side(at: String, s: State, question: String = "", answer: String = ""): SessionRef {
    val of = tabOf(at, s.id) ?: throw ServerError("Only a session with a tab in a project can have a side session")
    val o = like(s, of.second, UUID.randomUUID().toString(), if (question.isEmpty()) "Side session" else firstWords(question)).copy(fork = s.id)
    val r = call(at, Call("open", open = o))
    change(of.first.id) { withTab(it, tab(at, o).copy(side = Side(of.second.key, s.id, false, question.ifEmpty { null }, answer.ifEmpty { null })), of.second.key, UUID.randomUUID().toString()) }
    return SessionRef(at, r.key ?: throw ServerError("The session did not open"))
  }

  /** The main tab of the session's group, if it isn't the main one itself. */
  fun mainTabOf(at: String, id: String): Tab? = tabOf(at, id)?.let { (space, t) -> mainTab(space.tabs.orEmpty(), t) }?.takeIf { it.computer.orEmpty() == at }

  /** A session for a part of the work, in its own worktree if there can be one. What to tell of that comes with it.
   *  From a child, it is another one of its main session. */
  suspend fun child(at: String, s: State): Pair<SessionRef, String?> {
    val main = mainTabOf(at, s.id)
    var hint: String? = null
    var cwd = main?.cwd ?: s.cwd
    try {
      val t = call(at, Call("tree-new", key = main?.id ?: s.id, text = cwd), 90_000).tree
      if (t == null) hint = "No commit to branch from here: it shares the main session's folder" else {
        cwd = t.cwd
        if (t.mainDirty) hint = "The main session's uncommitted changes aren't here"
      }
    } catch (e: ServerError) {
      hint = "No worktree of its own, it shares the main session's folder: ${e.message}"
    }
    val of = tabOf(at, s.id)
    val o = like(s, main ?: of?.second, UUID.randomUUID().toString(), null, cwd)
    val r = call(at, Call("open", open = o))
    if (of != null) change(of.first.id) { withTab(it, tab(at, o), of.second.key, UUID.randomUUID().toString()) }
    return SessionRef(at, r.key ?: throw ServerError("The session did not open")) to hint
  }

  /** Goes on from before a message; the session it was goes, to the earlier ones. */
  suspend fun goBack(ref: SessionRef, s: State, before: String): SessionRef {
    val of = tabOf(ref.computer, s.id)
    val o = like(s, of?.second, UUID.randomUUID().toString(), s.title).copy(fork = s.id.takeIf { before.isNotEmpty() }, at = before.ifEmpty { null })
    val r = call(ref.computer, Call("open", open = o))
    if (of != null) change(of.first.id) { withoutTab(it, of.second.key, tab(ref.computer, o).copy(side = of.second.side)) }
    end(ref)
    return SessionRef(ref.computer, r.key ?: throw ServerError("The session did not open"))
  }

  private suspend fun end(ref: SessionRef) {
    call(ref.computer, Call("close", key = ref.key))
    synchronized(kept) { kept.remove(ref) }
  }

  /** Closes a session and its tab. A child's worktree goes too, if all of it is merged: what is said of that. */
  suspend fun closeSession(ref: SessionRef, s: State): String? {
    tabOf(ref.computer, s.id)?.let { (space, t) -> change(space.id) { withoutTab(it, t.key) } }
    end(ref)
    if (!childFolder(s.cwd)) return null
    for (wait in 0 until 6) { // until it has ended
      delay(700)
      val t = runCatching { call(ref.computer, Call("tree-end", text = s.cwd)).tree }.getOrNull() ?: continue
      if (t.gone) return null
      if (t.ahead > 0) return "Branch ${t.branch} stays: ${commits(t.ahead)} not merged"
      if (t.dirty) return "The child's worktree stays: it has uncommitted changes"
    }
    return null
  }

  /** The main session of a child or a side session. */
  suspend fun mainOf(ref: SessionRef, s: State, tree: Tree?): SessionRef? {
    val side = tabOf(ref.computer, s.id)?.second?.side
    val id = if (side == null) tree?.main.orEmpty() else
      _home.value.spaces.flatMap { it.tabs.orEmpty() }.firstOrNull { it.key == side.of }?.id ?: side.session
    return if (id.isEmpty()) null else find(ref.computer, id)
  }

  /** The side session has had its first prompt. */
  suspend fun sideTold(ref: SessionRef, id: String) {
    tabOf(ref.computer, id)?.let { (space, t) -> change(space.id) { changedTab(it, t.key, ::told) } }
  }

  /** A session's name: its tab has it too, for when it isn't open. */
  suspend fun rename(ref: SessionRef, id: String, title: String) {
    call(ref.computer, Call("rename", key = ref.key, text = title))
    tabOf(ref.computer, id)?.let { (space, t) -> change(space.id) { changedTab(it, t.key) { tab -> JsonObject(tab + ("title" to JsonPrimitive(title))) } } }
  }

  suspend fun setEffort(ref: SessionRef, id: String, level: String) {
    tabOf(ref.computer, id)?.let { (space, t) -> change(space.id) { changedTab(it, t.key) { tab -> JsonObject(if (level == "auto") tab - "effort" else tab + ("effort" to JsonPrimitive(level))) } } }
  }

  /** What was told lately, the latest first. */
  suspend fun told(): List<Notice> = call("", Call("notice-history")).told.orEmpty().sortedByDescending { n -> n.at?.let { runCatching { java.time.OffsetDateTime.parse(it).toInstant() }.getOrNull() } ?: java.time.Instant.EPOCH }

  /** Shows the to-do list with this ID: picks its project. */
  suspend fun showList(id: String) {
    val all = _lists.value.all.ifEmpty { call("", Call("lists")).lists.orEmpty() }
    val project = all.firstOrNull { it.id == id }?.project?.ifEmpty { null }
    if (listFor(all, picked())?.id == id) return
    pick(openProjects(_home.value).firstOrNull { project != null && it.project?.name == project }?.id ?: ALL).join()
  }

  // --- drafts -------------------------------------------------------------------------

  private val drafts = context.getSharedPreferences("drafts", Context.MODE_PRIVATE)

  /** Puts a text in a session's prompt, after what is there. */
  fun draft(ref: SessionRef, text: String) {
    val name = "${ref.computer}/${ref.key}"
    val was = drafts.getString(name, "").orEmpty().trim()
    drafts.edit().putString(name, if (was.isEmpty()) text else "$was\n\n$text").apply()
  }

  /** The conversation of a session, kept up to date until [close]. */
  fun conversation(ref: SessionRef): Conversation {
    val c = synchronized(kept) {
      (kept.remove(ref) ?: Conversation(this, ref)).also { c ->
        kept[ref] = c
        if (kept.size > KEPT) kept.remove(kept.keys.first())
      }
    }
    scope.launch {
      c.users++
      conversations[c.ref] = c
      if (links[c.ref.computer]?.k != null) {
        if (c.users == 1) c.online()
        watch(c)
      } else c.offline()
    }
    return c
  }

  fun close(c: Conversation) = scope.launch {
    if (--c.users > 0 || conversations[c.ref] !== c) return@launch
    conversations.remove(c.ref)
    runCatching { call(c.ref.computer, Call("unwatch", key = c.ref.key)) }
  }

  private fun watch(c: Conversation) = scope.launch {
    try {
      call(c.ref.computer, Call("watch", key = c.ref.key, epoch = c.epoch, seq = c.seq, light = true))
    } catch (e: ServerError) {
      // The server started again, and doesn't have it open: its ID finds it.
      val s = c.shown.value.state
      if (s == null || s.id.isEmpty()) {
        c.failed(e.message)
        return@launch
      }
      try {
        val r = call(c.ref.computer, Call("open", open = Open(id = s.id, resume = true, cwd = s.cwd, title = s.title)))
        if (r.key != null && r.key != c.ref.key) {
          conversations.remove(c.ref)
          c.ref = SessionRef(c.ref.computer, r.key)
          conversations[c.ref] = c
          synchronized(kept) {
            kept.values.remove(c)
            kept[c.ref] = c
          }
        }
        call(c.ref.computer, Call("watch", key = c.ref.key, epoch = c.epoch, seq = c.seq, light = true))
      } catch (e: ServerError) {
        c.failed(e.message)
      } catch (_: Lost) {
      }
    } catch (_: Lost) { // it is watched again with the next connection
    }
  }

  /** The session the user looks at: its notices go, on all devices. */
  fun looking(computer: String, session: String?) = scope.launch {
    for ((id, l) in links) {
      val k = l.k ?: continue
      launch { runCatching { k.call(Call("present", text = session?.takeIf { id == computer }.orEmpty())) } }
    }
  }

  // --- the to-do list and Inbox ------------------------------------------------------------

  /** The list is kept up to date while the app shows. */
  fun showLists(on: Boolean) = scope.launch {
    if (showLists == on) return@launch
    showLists = on
    if (on) watchList() else _lists.value.id?.let { id -> runCatching { call("", Call("unlist", key = id)) } }
  }

  /** The project that shows; null: all of them. */
  fun picked(): Space? = _recent.value.firstOrNull()?.let { id -> openProjects(_home.value).firstOrNull { it.id == id } }

  fun pick(id: String) = scope.launch {
    val recent = (listOf(id) + _recent.value.ifEmpty { listOf(ALL) }).distinct().take(50)
    prefs.edit().putString("projects", recent.joinToString("\n")).apply()
    _recent.value = recent
    showList(false)
  }

  private suspend fun watchList() = trying {
    val all = call("", Call("lists")).lists.orEmpty()
    _lists.update { it.copy(all = all, error = null) }
    showList(true)
  }

  /** Gets the list of the project that shows, if it isn't that one already, or [again]. */
  private suspend fun showList(again: Boolean) = trying {
    val was = _lists.value
    if (!showLists || !_home.value.loaded || was.all.isEmpty() && !again) return@trying // comes when they are there
    val l = listFor(was.all, picked())
    if (l == null) {
      _lists.update { it.copy(id = null, page = null, error = "${_computer.value?.name} keeps no to-do list for this yet") }
    } else if (again || l.id != was.id) {
      _lists.update { it.copy(id = l.id, page = it.page.takeIf { _ -> it.id == l.id }, error = null) }
      if (was.id != null && was.id != l.id) runCatching { call("", Call("unlist", key = was.id)) }
      if (_lists.value.id == l.id) call("", Call("list-page", key = l.id))
    }
  }

  private suspend fun trying(what: suspend () -> Unit) {
    try {
      what()
    } catch (e: ServerError) {
      val old = e.message.orEmpty().let { it.startsWith("Unknown call") || it == "The session is not open" } // what a server says to a call it doesn't know
      _lists.update { it.copy(error = if (old) "Terminus on ${_computer.value?.name} is older than this app. This shows once its server has restarted, which it does by itself when no session works" else e.message) }
    } catch (_: java.io.IOException) { // again with the next connection
    }
  }

  /** Does something to the list; what comes of it is there when this returns. */
  suspend fun list(what: String, vararg args: JsonElement) {
    val id = _lists.value.id ?: throw Lost()
    call("", Call("list-do", key = id, action = Action(what, args.toList())))
  }

  /** The user has looked at Inbox, and left it: what is there now isn't new any more. */
  fun seen() = scope.launch {
    if ((_lists.value.page?.feed?.unseen ?: 0) > 0) runCatching { list("SeeFeed") }
  }

  /** Opens the session that works on a task, or starts one and tells it what to do. */
  suspend fun work(task: String, details: String): SessionRef {
    val list = _lists.value
    val id = list.id ?: throw Lost()
    val was = list.page?.tasks?.get(task)?.session?.ifEmpty { null }
    if (was != null) {
      _home.value.sessions.forEach { (at, all) -> all.firstOrNull { it.id == was || it.key == was }?.let { return SessionRef(at, it.key) } }
    }
    val w = call("", Call("list-work", key = id, request = task, text = details)).work ?: throw ServerError("The task was not found")
    if (!w.session.isNullOrEmpty()) return resume("", Earlier(w.session, w.cwd, w.title.orEmpty()))
    if (was != null) earlier().firstOrNull { it.second.id == was }?.let { (at, e) -> return resume(at, e) } // on another computer
    val spaces = _home.value.spaces
    val project = list.all.firstOrNull { it.id == id }?.project?.ifEmpty { null }
    val space = picked() ?: spaces.firstOrNull { project != null && it.project?.name == project && it.closed == 0L } ?: spaceOf(spaces, w.cwd)
    val session = UUID.randomUUID().toString()
    val ref = create(space, w.cwd, session, id)
    list("LinkSession", JsonPrimitive(task), JsonPrimitive(session))
    call("", Call("prompt", key = ref.key, prompt = Prompt(UUID.randomUUID().toString(), w.text)))
    return ref
  }

  // --- this app's own updates ---------------------------------------------------------

  fun checkUpdate() = scope.launch {
    val k = links[""]?.k ?: return@launch
    val b = runCatching { k.call(Call("phone-app")).app }.getOrNull()
    val mine = context.packageManager.getPackageInfo(context.packageName, 0).longVersionCode
    _update.value = b?.takeIf { it.code > mine }
  }

  /** The bytes of the newest build from [at] on. */
  suspend fun updatePart(b: AppBuild, at: Long): ByteArray =
    Base64.decode(call("", Call("phone-app-part", key = b.sha256, past = at), 60_000).part?.data.orEmpty(), Base64.DEFAULT)

  // --- the sessions whose focus is here --------------------------------------------------

  /** This phone among the user's devices. */
  val me: String = prefs.getString("me", null) ?: "phone@${UUID.randomUUID()}".also { prefs.edit().putString("me", it).apply() }

  private val _used = MutableStateFlow(prefs.getString("used", "").orEmpty().split("\n").filter { it.isNotEmpty() })
  /** The sessions that the user last used on this phone, for after the server forgot it: it started again. */
  val used: StateFlow<List<String>> = _used

  @Synchronized private fun focused(all: List<State>) {
    val now = focused(_used.value, all, me)
    if (now == _used.value) return
    prefs.edit().putString("used", now.joinToString("\n")).apply()
    _used.value = now
  }

  // --- small settings -----------------------------------------------------------------

  private val _notify = MutableStateFlow(if (prefs.contains("notify")) prefs.getBoolean("notify", false) else null)
  /** Stay connected for notifications; null: the user wasn't asked yet. */
  val notify: StateFlow<Boolean?> = _notify

  private val _byNext = MutableStateFlow(prefs.getBoolean("byNext", false))
  /** The to-do list by what's next, not by area. */
  val byNext: StateFlow<Boolean> = _byNext

  fun setByNext(on: Boolean) {
    prefs.edit().putBoolean("byNext", on).apply()
    _byNext.value = on
  }

  private val _zoom = MutableStateFlow(prefs.getFloat("zoom", 1f))
  /** The size of a conversation's text, beside what is set in Android. */
  val zoom: StateFlow<Float> = _zoom

  fun setZoom(to: Float) {
    prefs.edit().putFloat("zoom", to).apply()
    _zoom.value = to
  }

  fun setNotify(on: Boolean) {
    prefs.edit().putBoolean("notify", on).apply()
    _notify.value = on
  }
}
