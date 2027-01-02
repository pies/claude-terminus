package pl.ninozaur.terminus

import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonElement

// What the server sends and gets: internal/server/wire.go has all of it, with what it means. Only
// what this app uses is here.

const val PROTOCOL = 1

val json = Json {
  ignoreUnknownKeys = true
  explicitNulls = false
  coerceInputValues = true
}

@Serializable
data class Row(
  val n: Int = 0,
  val seq: Long = 0,
  val prompt: Prompt? = null,
  val text: Text? = null,
  val tool: Tool? = null,
  val shell: Shell? = null,
  val request: Request? = null,
  val note: Note? = null,
  val cut: Cut? = null,
)

/** What a row was sent without: [Conversation.whole] gets it. */
@Serializable data class Cut(val images: Int = 0, val added: Int = 0, val removed: Int = 0)

@Serializable data class Prompt(val key: String? = null, val text: String = "", val images: List<String>? = null, val side: SideNote? = null)

/** What a side session goes on from, with its first prompt: claude.Side. */
@Serializable data class SideNote(val question: String? = null, val answer: String? = null)
@Serializable data class Text(val text: String = "", val time: String? = null, val whole: Boolean = false)
@Serializable data class Shell(val command: String = "", val out: String? = null, val err: String? = null, val running: Boolean = false, val hidden: Boolean = false)
@Serializable data class Note(val text: String = "", val error: Boolean = false, val past: Long = 0)

@Serializable
data class Tool(
  val id: String = "",
  val name: String = "",
  val input: JsonObject? = null,
  val time: String? = null,
  val done: Boolean = false,
  val error: Boolean = false,
  val text: String? = null,
  val images: List<String>? = null,
  val changes: List<Change>? = null,
)

@Serializable data class Change(val path: String = "", val hunks: List<Hunk>? = null, val created: Boolean = false)
@Serializable data class Hunk(val lines: List<String>? = null)

@Serializable
data class Request(
  val id: String = "",
  val tool: String = "",
  val name: String = "",
  val about: String? = null,
  val input: JsonObject? = null,
  val open: Boolean = false,
  val verdict: String? = null,
  val suggestions: List<JsonElement>? = null,
)

@Serializable data class Todo(val id: String = "", val subject: String = "", val active: String? = null, val status: String = "")
@Serializable data class Task(val id: String = "", val kind: String = "", val text: String = "")
@Serializable data class Icon(val icon: String? = null)

@Serializable
data class State(
  val key: String = "",
  val id: String = "",
  val cwd: String = "",
  val account: String? = null,
  val title: String? = null,
  val state: String = "", // waiting, working, error, idle; "": claude doesn't run
  val waiting: String? = null,
  val busy: Boolean = false,
  val interrupted: Boolean = false,
  val starting: Boolean = false,
  val compacting: Boolean = false,
  val retry: String? = null,
  val error: String? = null,
  val mode: String? = null,
  val model: String? = null,
  val context: Int = 0,
  val contextSize: Int = 0,
  val background: List<Task>? = null,
  val agents: List<Task>? = null,
  val todos: Map<String, List<Todo>>? = null,
  val icon: Icon? = null,
  val ended: Int = 0,
  val check: Boolean = false,
  val focus: String? = null, // the device its notices come on
)

@Serializable
data class Update(
  val key: String = "",
  val epoch: Long = 0,
  val seq: Long = 0,
  val rows: List<Row>? = null,
  val state: State? = null,
  val choices: Choices? = null,
)

/** What can be picked from. */
@Serializable data class Choices(val commands: List<Command>? = null, val models: List<Model>? = null)
@Serializable data class Command(val name: String = "", val description: String = "", val argumentHint: String = "")
@Serializable data class Model(val value: String = "", val resolvedModel: String = "", val displayName: String = "", val description: String = "")

/** A session of the computer, open or not. */
@Serializable data class Earlier(val id: String = "", val cwd: String = "", val title: String = "", val time: String = "")

@Serializable data class Overview(val sessions: List<State> = emptyList(), val limits: Map<String, List<Limit>>? = null)

/** One of an account's usage limits, as claude.Limit. */
@Serializable
data class Limit(val key: String = "", val percent: Double = 0.0, val resets: String? = null) {
  private val session get() = key.startsWith("session") || key.startsWith("five_hour")
  val name get() = (if (session) "Session (5 h)" else "Weekly") + key.substringAfter(":", "").let { if (it.isEmpty()) "" else " · $it" }

  private fun left(now: Instant): Duration? = resets?.let { runCatching { Duration.between(now, OffsetDateTime.parse(it).toInstant()) }.getOrNull() }

  /** How much of its time has passed, from 0 to 1: where even use would be now. */
  fun elapsed(now: Instant): Float? {
    val length = if (session) Duration.ofHours(5) else Duration.ofDays(7)
    return left(now)?.let { 1 - (it.toMinutes().toFloat() / length.toMinutes()).coerceIn(0f, 1f) }
  }

  fun resetText(now: Instant): String? = left(now)?.let { if (it.isNegative) "Has reset since" else "Resets in " + duration(it) }
}

/** "3d 4h", "2h 10m" or "5m". */
fun duration(d: Duration): String {
  val m = (d.seconds + 30) / 60
  return listOfNotNull(
    "${m / 1440}d".takeIf { m >= 1440 }, "${m / 60 % 24}h".takeIf { m / 60 % 24 > 0 }, "${m % 60}m".takeIf { m < 1440 && m % 60 > 0 },
  ).joinToString(" ").ifEmpty { "0m" }
}
@Serializable data class Past(val rows: List<Row>? = null, val past: Long = 0)
@Serializable data class Paired(val device: String = "", val token: String = "")
@Serializable data class Known(val id: String = "", val name: String = "", val way: List<String> = emptyList())

@Serializable
data class Notice(
  val id: String = "",
  val kind: String = "",
  val title: String = "",
  val body: String? = null,
  val urgent: Boolean = false,
  val session: String? = null,
  val key: String? = null,
  val request: String? = null,
  val computer: String? = null, // another one, which says it itself too
  val focus: String? = null, // the device that is to show it
  val list: String? = null, // the to-do list and the task it is about
  val task: String? = null,
  val at: String? = null,
  val over: Boolean = false, // in the history: it no longer holds
)

@Serializable data class Notices(val all: List<Notice>? = null)

/** The projects. A space is kept as it came too: to change it, all of it goes back. */
@Serializable
data class Workspace(
  val epoch: String = "",
  val seq: Long = 0,
  val defaults: JsonObject? = null,
  val spaces: List<JsonObject>? = null,
  val ids: List<String>? = null,
)

@Serializable data class Project(val name: String = "", val icon: String? = null, val folder: String? = null, val account: String? = null, val sessions: List<String>? = null)

/** Of a side session's tab: project.Side. */
@Serializable data class Side(val of: String = "", val session: String = "", val told: Boolean = false, val question: String? = null, val answer: String? = null)
@Serializable data class TabGroup(val id: String = "", val color: String? = null, val folded: Boolean = false)

/** A child session's worktree: server.Tree. */
@Serializable
data class Tree(
  val cwd: String = "",
  val main: String = "", // the main session's ID
  val branch: String = "",
  val ahead: Int = 0,
  val dirty: Boolean = false,
  val mainDirty: Boolean = false,
  val asked: Boolean = false,
  val gone: Boolean = false,
)

@Serializable
data class Tab(
  val key: String = "",
  val group: String? = null,
  val side: Side? = null,
  val icon: String? = null,
  val id: String? = null,
  val computer: String? = null,
  val file: String? = null,
  val cwd: String = "",
  val account: String? = null,
  val model: String? = null,
  val mode: String? = null,
  val title: String? = null,
  val effort: String? = null,
  val fork: String? = null,
  val at: String? = null,
  val dirs: List<String>? = null,
  val todo: Boolean = false,
)

@Serializable
data class Space(
  val id: String = "",
  val seq: Long = 0,
  val project: Project? = null,
  val closed: Long = 0,
  val tabs: List<Tab>? = null,
  val groups: List<TabGroup>? = null,
)

// --- the to-do list and Inbox: internal/todo/page.go ---

@Serializable data class ListInfo(val id: String = "", val project: String? = null, val open: Int = 0)
@Serializable data class ListPage(val id: String = "", val page: Page = Page())
@Serializable data class ListWork(val text: String = "", val cwd: String = "", val session: String? = null, val title: String? = null)
@Serializable data class Action(val `do`: String, val args: List<JsonElement> = emptyList())

@Serializable
data class Page(
  val open: Int = 0,
  val error: String? = null,
  val areas: List<PagePart> = emptyList(),
  val next: List<PagePart> = emptyList(),
  val tasks: Map<String, PageTask> = emptyMap(),
  val feed: Feed = Feed(),
  val asks: List<Asked>? = null,
  val checks: List<Check>? = null,
  val closed: List<Closed>? = null,
  val places: List<String>? = null, // where a task can be moved to
)

/** What Claude needs to know for the list, or leave to look into. */
@Serializable data class Asked(val id: String = "", val kind: String = "", val about: String? = null, val text: String = "", val options: List<String>? = null, val label: String? = null, val told: String? = null)
/** What a session looks into for the list. */
@Serializable data class Check(val id: String = "", val session: String = "", val about: String? = null, val text: String = "", val state: String = "", val result: String? = null, val asks: Boolean = false)
/** A task that was finished; it goes back as it came. */
@Serializable data class Closed(val text: String = "", val theme: String? = null, val at: Double = 0.0, val under: String? = null, val how: String? = null)
/** What a task waits for. */
@Serializable data class Wait(val `when`: String? = null, val what: String? = null, val after: String? = null, val email: String? = null)

@Serializable data class PagePart(val key: String = "", val name: String = "", val depth: Int = 0, val tasks: List<String> = emptyList())

@Serializable
data class PageTask(
  val text: String = "",
  val title: String = "",
  val details: String? = null,
  val place: String? = null,
  val priority: Int = 0,
  val kind: String? = null,
  val from: String? = null,
  val fromLink: String? = null,
  val links: List<TaskLink>? = null,
  val waits: String? = null,
  val wait: Wait? = null,
  val ready: Boolean = false,
  val note: String? = null,
  val notDone: String? = null,
  val checking: Boolean = false,
  val back: Boolean = false,
  val session: String? = null,
  val steps: List<TaskStep>? = null,
)

@Serializable data class TaskLink(val name: String = "", val url: String? = null, val about: String? = null, val state: String? = null)
@Serializable data class TaskStep(val id: String = "", val title: String = "", val done: Boolean = false, val depth: Int = 0)

@Serializable
data class Feed(
  val at: String? = null,
  val looking: Boolean = false,
  val failed: String? = null,
  val unseen: Int = 0,
  val loose: List<FeedItem> = emptyList(),
  val topics: List<Topic> = emptyList(),
)

@Serializable data class Topic(val name: String = "", val summary: String? = null, val needs: Boolean = false, val parts: List<Lines> = emptyList()) {
  val items get() = parts.flatMap { it.items }
}
@Serializable data class Lines(val title: String? = null, val items: List<FeedItem> = emptyList())
@Serializable
data class FeedItem(
  val key: String = "",
  val source: String = "",
  val title: String = "",
  val detail: String = "",
  val who: String = "",
  val link: String = "",
  val at: String? = null,
  val star: Boolean = false,
  val new: Boolean = false,
)

@Serializable data class Auth(val device: String? = null, val token: String? = null, val code: String? = null, val name: String? = null)

@Serializable
data class Open(
  val id: String,
  val resume: Boolean = false,
  val fork: String? = null,
  val at: String? = null,
  val title: String? = null,
  val mode: String? = null,
  val cwd: String,
  val account: String? = null,
  val model: String? = null,
  val effort: String? = null,
  val dirs: List<String>? = null,
  val list: String? = null, // whose tools it gets
)

@Serializable
data class Call(
  val `do`: String,
  val id: Long = 0,
  val protocol: Int? = null,
  val auth: Auth? = null,
  val to: List<String>? = null,
  val key: String? = null,
  val epoch: Long? = null,
  val seq: Long? = null,
  val past: Long? = null,
  val light: Boolean? = null,
  val row: Int? = null,
  val open: Open? = null,
  val prompt: Prompt? = null,
  val media: List<String>? = null,
  val request: String? = null,
  val always: Boolean? = null,
  val text: String? = null,
  val answers: Map<String, String>? = null,
  val space: JsonObject? = null,
  val fields: JsonObject? = null,
  val from: String? = null,
  val action: Action? = null,
)

@Serializable
data class Reply(
  val id: Long = 0,
  val error: String? = null,
  val hops: Int = 0,
  val paired: Paired? = null,
  val key: String? = null,
  val overview: Overview? = null,
  val spaces: Workspace? = null,
  val notices: Notices? = null,
  val computers: List<Known>? = null,
  val past: Past? = null,
  val earlier: List<Earlier>? = null,
  val tree: Tree? = null,
  val text: String? = null,
  val told: List<Notice>? = null,
  val points: List<Point>? = null,
  val computer: ComputerInfo? = null,
  val result: JsonElement? = null,
  val update: Update? = null,
  val app: AppBuild? = null,
  val lists: List<ListInfo>? = null,
  val page: ListPage? = null,
  val work: ListWork? = null,
  val part: Part? = null,
)

/** A prompt to go back to. */
@Serializable data class Point(val id: String = "", val before: String = "", val text: String = "", val time: String? = null)
@Serializable data class ComputerInfo(val name: String = "", val home: String = "", val accounts: List<String>? = null)

/** The newest build of this app that the computer has. */
@Serializable data class AppBuild(val code: Long = 0, val version: String = "", val size: Long = 0, val sha256: String = "")
@Serializable data class Part(val data: String? = null)

/** Where Claude is in its list of steps, as claude.Session.StepOf. */
data class Step(val done: Int, val step: Int, val count: Int, val current: String)

fun stepOf(todos: List<Todo>?): Step? {
  if (todos.isNullOrEmpty()) return null
  val done = todos.count { it.status == "completed" }
  val now = todos.firstOrNull { it.status == "in_progress" }
  val step = (done + if (now != null) 1 else 0).coerceIn(1, todos.size)
  return Step(done, step, todos.size, now?.let { it.active?.ifEmpty { null } ?: it.subject } ?: "")
}
