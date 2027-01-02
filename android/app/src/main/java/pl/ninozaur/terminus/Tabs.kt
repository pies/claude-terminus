package pl.ninozaur.terminus

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.encodeToJsonElement

// Changes of a project's tabs. They are made to the space as it came, so that what this app
// doesn't know of it stays: internal/project/space.go.

/** The colours of groups, as project.GroupColors. */
val GROUP_COLORS = listOf("blue", "green", "yellow", "orange", "red", "purple", "pink", "grey")

private fun JsonObject.all(name: String): List<JsonObject> = (this[name] as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }
private fun JsonObject.with(vararg new: Pair<String, JsonElement>) = JsonObject(this + new)

/** Puts a tab at the end, or after the group of the tab [beside], in one group with it ([group] is the ID of a new one). */
fun withTab(space: JsonObject, tab: Tab, beside: String? = null, group: String = ""): JsonObject {
  var tabs = space.all("tabs")
  val raw = json.encodeToJsonElement(tab) as JsonObject
  val main = tabs.firstOrNull { beside != null && it.str("key") == beside } ?: return space.with("tabs" to JsonArray(tabs + raw))
  var groups = space.all("groups")
  val of = main.str("group").ifEmpty {
    val color = GROUP_COLORS.minBy { c -> groups.count { it.str("color") == c } }
    groups = groups + JsonObject(mapOf("id" to JsonPrimitive(group), "color" to JsonPrimitive(color)))
    tabs = tabs.map { if (it === main) it.with("group" to JsonPrimitive(group)) else it }
    group
  }
  val at = tabs.indexOfLast { it.str("group") == of } + 1
  return space.with("tabs" to JsonArray(tabs.take(at) + raw.with("group" to JsonPrimitive(of)) + tabs.drop(at)), "groups" to JsonArray(groups))
}

/** Takes a tab away; [by] gets its place and its group. */
fun withoutTab(space: JsonObject, key: String, by: Tab? = null): JsonObject {
  val tabs = space.all("tabs").mapNotNull { t ->
    val side = t["side"] as? JsonObject
    if (t.str("key") != key) if (by != null && side.str("of") == key) t.with("side" to side!!.with("of" to JsonPrimitive(by.key))) else t
    else by?.let { json.encodeToJsonElement(if (t.str("group").isEmpty()) it else it.copy(group = t.str("group"))) as JsonObject }
  }
  val used = tabs.map { it.str("group") }.toSet()
  return space.with("tabs" to JsonArray(tabs), "groups" to JsonArray(space.all("groups").filter { it.str("id") in used }))
}

/** Changes something of a tab. */
fun changedTab(space: JsonObject, key: String, change: (JsonObject) -> JsonObject): JsonObject =
  space.with("tabs" to JsonArray(space.all("tabs").map { if (it.str("key") == key) change(it) else it }))

/** The side session's first prompt went out. */
fun told(tab: JsonObject): JsonObject = (tab["side"] as? JsonObject)?.let { tab.with("side" to it.with("told" to JsonPrimitive(true))) } ?: tab

// --- child and side sessions -----------------------------------------------------------

private val CHILD = Regex("""/\.claude/worktrees/child-[^/]+(/|$)""")

/** Whether a folder is in the worktree of a child session, as server.ChildFolder. */
fun childFolder(cwd: String) = CHILD.containsMatchIn(cwd)

fun commits(n: Int) = if (n == 1) "1 commit" else "$n commits"

/** The main tab of a child's or a side session's group; null: it has none, or is the main one. */
fun mainTab(tabs: List<Tab>, t: Tab): Tab? =
  if (t.group.isNullOrEmpty()) null else tabs.firstOrNull { it.group == t.group }?.takeIf { it.key != t.key && it.id != null }

/** What is said of a child's branch, as treeText in the desktop app. */
fun treeText(t: Tree): String = t.branch.ifEmpty { "no branch" } + " · " + when {
  t.asked -> "the main session will be asked to merge it"
  t.dirty && t.ahead > 0 -> "${commits(t.ahead)} to merge, and uncommitted changes"
  t.dirty -> "uncommitted changes"
  t.ahead > 0 -> "${commits(t.ahead)} to merge"
  else -> "nothing to merge"
}

const val MERGE = "Commit your work on this branch, then ask the main session to merge it."

/** As forMain in internal/ui/side.go. */
const val FOR_MAIN = "The user wants to tell the main session what came of this side conversation. Write that message: what was found out or decided here, " +
  "and the facts, files and reasons the main session needs for it. It knows everything from before the side conversation, and nothing from it. " +
  "Be short. Write only the message itself, in the language of the conversation."

/** The start of a text, for a title. */
fun firstWords(text: String): String = text.trim().replace(Regex("\\s+"), " ").let { if (it.length > 50) it.take(50) + "…" else it }

/**
 * What a side session shows of its rows (the latest last): not what is its main one's, unless [main]. The quick
 * question it goes on from is where it starts. true: something before that is hidden.
 */
fun sideItems(items: List<Item>, side: Side?, main: Boolean): Pair<List<Item>, Boolean> {
  if (side == null) return items to false
  val start = items.indexOfLast { it.row.prompt?.side != null }
  if (side.told && start < 0) return items to false // its start isn't here yet
  val asked = if (side.question.isNullOrEmpty()) emptyList() else listOf(
    Item("side/question", Row(prompt = Prompt(text = "/btw ${side.question}"))), Item("side/answer", Row(text = Text(side.answer.orEmpty(), whole = true))))
  val before = if (start < 0) items else items.take(start)
  val own = asked + if (start < 0) emptyList() else items.drop(start)
  return if (main) before + own to false else own to before.isNotEmpty()
}

/** A project's folder on another computer: under the home folder there. */
fun folderThere(folder: String, home: String, there: String): String =
  if (home.isNotEmpty() && there.isNotEmpty() && (folder == home || folder.startsWith(home.trimEnd('/') + "/"))) there.trimEnd('/') + folder.removePrefix(home.trimEnd('/')) else folder

/** What the list of sessions shows of a project: the tabs of a group are under its first one, which folds them. */
fun lines(entries: List<Entry>, folded: (String) -> Boolean): List<Line> {
  val sizes = entries.groupingBy { it.tab?.group.orEmpty() }.eachCount()
  val out = mutableListOf<Line>()
  for (e in entries) {
    val g = e.tab?.group.orEmpty()
    val first = g.isNotEmpty() && sizes[g]!! > 1 && entries.first { it.tab?.group == g } === e
    val under = g.isNotEmpty() && sizes[g]!! > 1 && !first
    if (under && folded(g)) {
      if (e.state?.state != "waiting" && e.state?.busy != true) continue // these show in any case
    }
    out += Line(e, under, if (first) g else null, if (first) sizes[g]!! - 1 else 0)
  }
  return out
}

/** [group]: it is a group's first one, with [more] others. */
data class Line(val entry: Entry, val under: Boolean = false, val group: String? = null, val more: Int = 0)

/** A text that an element has, or "". */
fun JsonElement?.text(): String = (this as? JsonPrimitive)?.contentOrNull.orEmpty()
