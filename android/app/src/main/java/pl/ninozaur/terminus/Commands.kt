package pl.ninozaur.terminus

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.decodeFromJsonElement

/** The permission modes to choose from. */
val MODES = listOf("auto" to "Auto", "plan" to "Plan", "default" to "Manual", "acceptEdits" to "Edits")

fun modeName(mode: String): String =
  when (mode) { "default" -> "Manual mode"; "acceptEdits" -> "Accept edits"; "plan" -> "Plan mode"; "auto" -> "Auto mode"; "" -> "Mode"; "bypassPermissions" -> "Bypass permissions"; "dontAsk" -> "Don't ask"; else -> mode }

/** Which of the models is in use. The default is in the list twice: by its name, if it can be. */
fun modelNow(models: List<Model>, now: String?): Model? =
  models.filter { it.resolvedModel.isNotEmpty() && it.resolvedModel == now }.let { all -> all.firstOrNull { it.value != "default" } ?: all.firstOrNull() }

/** The latest model of each tier, and the one in use; all of them if their names say nothing. */
fun latest(models: List<Model>, now: Model?): List<Model> {
  val version = { m: Model -> MODEL.find(m.resolvedModel)?.destructured?.let { (_, major, minor) -> major.toInt() * 100 + (minor.toIntOrNull() ?: 0) } ?: 0 }
  val best = models.filter { it.value != "default" }.groupBy { MODEL.find(it.resolvedModel)?.groupValues?.get(1) }.filterKeys { it != null }.values.map { tier -> tier.maxBy(version) }
  return if (best.isEmpty()) models else models.filter { it in best || it === now }
}

/** The commands that this app does itself, as the desktop app does: Claude Code has them for a terminal only. */
private val OWN = listOf(
  Command("background", "Go on in the background, where you can go on writing meanwhile"),
  Command("btw", "Ask something on the side, without interrupting the session", "<question>"),
  Command("diff", "Show the changes that are not committed yet"),
  Command("model", "Switch the model", "[name]"),
  Command("plan", "Plan mode", "[what]"),
  Command("rename", "Give this session a name", "<name>"),
  Command("restart", "Start Claude Code again, with the same conversation"),
  Command("status", "Version, account, model and setup"),
)

/** Those that only the desktop app has: internal/ui/commands.go. */
private val DESKTOP = ("add-dir branch cd color copy exit quit export fork help commands login logout mcp memory resume continue rewind checkpoint undo skills " +
  "subtask tasks bashes version artifacts feedback share bug hooks ide install-github-app install-slack-app keybindings mobile passes permissions allowed-tools " +
  "plugin plugins privacy-settings release-notes remote-env setup-bedrock setup-vertex teleport upgrade web-setup workflows desktop remote-control theme " +
  "statusline terminal-setup tui voice scroll-speed").split(" ").toSet()

/** What fits the command being typed: those that start with it, then those that have it further on. */
fun suggestions(text: String, theirs: List<Command>): List<Command> {
  if (!text.startsWith("/") || text.any { it.isWhitespace() }) return emptyList()
  val typed = text.drop(1)
  val all = (OWN + theirs.filter { t -> t.name !in DESKTOP && OWN.none { it.name == t.name } }).sortedBy { it.name }
  return all.filter { it.name.startsWith(typed, true) } + all.filter { !it.name.startsWith(typed, true) && it.name.contains(typed, true) }
}

/** The command of a prompt that starts with !, or null. */
fun shellCommand(text: String): String? = if (text.startsWith("!")) text.drop(1).trim() else null

/** What came of a command of the app's own. */
sealed interface Did {
  data object Done : Did
  data object PickModel : Did
  data class Hint(val text: String) : Did
  data class Answer(val title: String, val text: String, val changes: List<Change> = emptyList()) : Did
}

/** Does a command that is the app's; null: it is a prompt for Claude Code. */
suspend fun ownCommand(c: Conversation, text: String): Did? {
  if (!text.startsWith("/")) return null
  val name = text.drop(1).takeWhile { !it.isWhitespace() }
  val arg = text.drop(1 + name.length).trim()
  val shown = c.shown.value
  if (shown.state?.state == "" && (name in setOf("plan", "rename", "name", "btw", "status", "diff") || name == "model" && arg.isNotEmpty())) c.does("start")
  when (name) {
    "model" -> {
      if (arg.isEmpty()) return Did.PickModel
      val m = shown.models.firstOrNull { arg.equals(it.value, true) || arg.equals(it.displayName, true) }
        ?: shown.models.firstOrNull { it.displayName.contains(arg, true) || it.value.contains(arg, true) } ?: return Did.Hint("There is no model “$arg”")
      c.does("model", text = m.value)
    }
    "plan" -> {
      c.does("mode", text = "plan")
      if (arg.isNotEmpty()) c.send(arg, emptyList())
    }
    "background", "bg" -> {
      c.does("background")
      if (arg.isNotEmpty()) c.send(arg, emptyList())
    }
    "rename", "name" -> if (arg.isEmpty()) return Did.Hint("Which name? /rename <name>") else c.does("rename", text = arg)
    "restart" -> {
      c.does("reload")
      return Did.Hint("Claude Code starts again once it is idle")
    }
    "btw" -> {
      if (arg.isEmpty()) return Did.Hint("What do you want to know? /btw <question>")
      return Did.Answer(arg, c.query("side_question", JsonObject(mapOf("question" to JsonPrimitive(arg)))).str("response").ifEmpty { "No answer." })
    }
    "status" -> return Did.Answer("Status", statusText(c.query("get_status")))
    "diff" -> return diffAnswer(c.query("get_workspace_diff"))
    in DESKTOP -> return Did.Hint("/$name works only in Terminus on the computer")
    else -> return null
  }
  return Did.Done
}

private fun JsonObject.list(name: String): List<JsonObject> = (this[name] as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }

fun statusText(r: JsonObject?): String = r?.list("sections").orEmpty().flatMap { s ->
  s.list("rows").mapNotNull { row ->
    val v = row["value"]?.let { (it as? JsonPrimitive)?.contentOrNull ?: if (it is JsonPrimitive) null else it.toString() }?.trim()
    if (v.isNullOrEmpty()) null else "**${row.str("label").ifEmpty { s.str("title") }}:** $v"
  }
}.joinToString("\n\n").ifEmpty { "Claude Code said nothing." }

fun diffAnswer(r: JsonObject?): Did.Answer {
  val d = r?.get("diff") as? JsonObject
  val files = d?.list("perFileStats").orEmpty()
  if (d == null || files.isEmpty())
    return Did.Answer("Changes", if (r.str("noDiffReason") == "no-repository") "This folder is not in a git repository." else "Nothing has changed since the last commit.")
  val s = d["stats"] as? JsonObject
  val more = files.mapNotNull { f -> if (f.str("isUntracked") == "true") "- new: ${f.str("path")}" else if (f.str("isBinary") == "true") "- binary: ${f.str("path")}" else null }
  val head = (if (files.size == 1) files[0].str("path") else "${s.str("filesCount").ifEmpty { files.size.toString() }} files") + ", +${s.str("linesAdded")} −${s.str("linesRemoved")}"
  return Did.Answer("Changes", (listOf(head, "") + more).joinToString("\n").trim(), d.list("hunks").mapNotNull { runCatching { json.decodeFromJsonElement<Change>(it) }.getOrNull() })
}

// --- searching ----------------------------------------------------------------------------

/** The text of a row that a search looks in. */
fun Row.has(query: String): Boolean = listOf(prompt?.text, text?.text, tool?.name, tool?.text, shell?.command, shell?.out, note?.text, request?.about)
  .any { it?.contains(query, true) == true } || tool?.input?.values?.any { (it as? JsonPrimitive)?.contentOrNull?.contains(query, true) == true } == true

/** The rows with what the user asked, and its text, the latest first. */
fun prompts(items: List<Item>): List<Pair<String, String>> = items.mapNotNull { i ->
  (i.row.prompt?.text ?: i.row.shell?.let { "!" + it.command })?.trim()?.ifEmpty { null }?.let { i.id to it }
}.asReversed()

/** All the words are in one of the texts or another. */
fun fits(query: String, vararg texts: String?): Boolean =
  query.trim().split(Regex("\\s+")).all { w -> texts.any { it?.contains(w, true) == true } }
