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
  Command("branch", "Open a copy of this session, to try something else", "[title]"),
  Command("btw", "Ask something on the side; without a question: open a side session", "[question]"),
  Command("copy", "Copy Claude's last answer"),
  Command("diff", "Show the changes that are not committed yet"),
  Command("effort", "How much it thinks", "[level]"),
  Command("exit", "Close this session"),
  Command("fork", "Send a prompt in a copy of this session", "<prompt>"),
  Command("mcp", "The MCP servers of this session"),
  Command("model", "Switch the model", "[name]"),
  Command("plan", "Plan mode", "[what]"),
  Command("rename", "Give this session a name", "<name>"),
  Command("restart", "Start Claude Code again, with the same conversation"),
  Command("resume", "Open a session from before"),
  Command("rewind", "Go back to a prompt, with or without the files"),
  Command("skills", "The skills there are"),
  Command("status", "Version, account, model and setup"),
  Command("subtask", "Give a task to a subagent that knows this conversation", "<task>"),
  Command("tasks", "What runs in the background"),
  Command("version", "Show the versions"),
)

/** Other names of these. */
private val ALSO = mapOf("bg" to "background", "name" to "rename", "checkpoint" to "rewind", "undo" to "rewind", "quit" to "exit", "continue" to "resume", "bashes" to "tasks")

private val LEVELS = listOf("low", "medium", "high", "xhigh", "max", "auto")

/** Those that only the desktop app has: internal/ui/commands.go. */
private val DESKTOP = ("add-dir cd color export help commands login logout memory " +
  "artifacts feedback share bug hooks ide install-github-app install-slack-app keybindings mobile passes permissions allowed-tools " +
  "plugin plugins privacy-settings release-notes remote-env setup-bedrock setup-vertex teleport upgrade web-setup workflows desktop remote-control theme " +
  "statusline terminal-setup tui voice scroll-speed").split(" ").toSet()

/** What fits the command being typed: those that start with it, then those that have it further on. */
fun suggestions(text: String, theirs: List<Command>): List<Command> {
  if (!text.startsWith("/") || text.any { it.isWhitespace() }) return emptyList()
  val typed = text.drop(1)
  val all = (OWN + theirs.filter { t -> t.name !in DESKTOP && t.name !in ALSO && OWN.none { it.name == t.name } }).sortedBy { it.name }
  return all.filter { it.name.startsWith(typed, true) } + all.filter { !it.name.startsWith(typed, true) && it.name.contains(typed, true) }
}

/** The command of a prompt that starts with !, or null. */
fun shellCommand(text: String): String? = if (text.startsWith("!")) text.drop(1).trim() else null

/** What came of a command of the app's own. */
sealed interface Did {
  data object Done : Did
  data object PickModel : Did
  data object Close : Did
  data class Hint(val text: String) : Did
  /** [question]: it was asked with /btw, and a side session can go on from it. */
  data class Answer(val title: String, val text: String, val changes: List<Change> = emptyList(), val question: String? = null) : Did
  /** One of these is picked. */
  data class Choose(val title: String, val all: List<Choice>, val none: String = "There are none") : Did
  /** [text], with buttons. */
  data class Ask(val title: String, val text: String, val buttons: List<Choice>) : Did
  data class Opened(val ref: SessionRef, val hint: String? = null) : Did
  data class Put(val text: String) : Did // in the prompt
  data class Copy(val text: String) : Did // to the clipboard
}

data class Choice(val title: String, val about: String = "", val does: suspend () -> Did)

/** Does a command that is the app's; null: it is a prompt for Claude Code. */
suspend fun ownCommand(c: Conversation, text: String): Did? {
  if (!text.startsWith("/")) return null
  val typed = text.drop(1).takeWhile { !it.isWhitespace() }
  val name = ALSO[typed] ?: typed
  val arg = text.drop(1 + typed.length).trim()
  val shown = c.shown.value
  val s = shown.state
  val empty = shown.items.none { it.row.prompt != null }
  if (s?.state == "" && (name in setOf("plan", "rename", "status", "diff", "mcp", "skills", "version", "rewind") || name in setOf("model", "btw") && arg.isNotEmpty())) c.does("start")
  when (name) {
    "model" -> {
      if (arg.isEmpty()) return Did.PickModel
      val m = shown.models.firstOrNull { arg.equals(it.value, true) || arg.equals(it.displayName, true) }
        ?: shown.models.firstOrNull { it.displayName.contains(arg, true) || it.value.contains(arg, true) } ?: return Did.Hint("There is no model “$arg”")
      c.does("model", text = m.value)
    }
    "plan" -> {
      c.does("mode", text = "plan")
      if (arg.isNotEmpty()) c.send(arg)
    }
    "background" -> {
      c.does("background")
      if (arg.isNotEmpty()) c.send(arg)
    }
    "rename" -> if (arg.isEmpty()) return Did.Hint("Which name? /rename <name>") else c.hub.rename(c.ref, s?.id.orEmpty(), arg)
    "restart" -> {
      c.does("reload")
      return Did.Hint("Claude Code starts again once it is idle")
    }
    "btw" -> {
      if (arg.isEmpty()) return if (s == null || empty) Did.Hint("There is no conversation yet") else Did.Opened(c.hub.side(c.ref.computer, s))
      return Did.Answer(arg, c.query("side_question", JsonObject(mapOf("question" to JsonPrimitive(arg)))).str("response").ifEmpty { "No answer." }, question = arg)
    }
    "status" -> return Did.Answer("Status", statusText(c.query("get_status")))
    "diff" -> return diffAnswer(c.query("get_workspace_diff"))
    "branch", "fork" -> {
      if (name == "fork" && arg.isEmpty()) return Did.Hint("What should the copy do? /fork <prompt>")
      if (s == null || empty) return Did.Hint("There is no conversation yet")
      val ref = c.hub.copy(c.ref.computer, s, if (name == "branch" && arg.isNotEmpty()) arg else if (name == "fork") firstWords(arg) else "${s.title.orEmpty().ifEmpty { "Session" }} (branch)")
      if (name == "fork") c.hub.call(ref.computer, Call("prompt", key = ref.key, prompt = Prompt(java.util.UUID.randomUUID().toString(), arg)))
      return Did.Opened(ref)
    }
    "copy" -> return shown.items.lastOrNull { it.row.text != null }?.row?.text?.let { Did.Copy(it.text) } ?: Did.Hint("Claude has said nothing yet")
    "effort" -> {
      val set: suspend (String) -> Did = { l ->
        c.send("/effort $l")
        s?.let { c.hub.setEffort(c.ref, it.id, l) }
        Did.Done
      }
      return if (arg.isNotEmpty()) set(arg) else Did.Choose("How much it thinks", LEVELS.map { Choice(if (it == "xhigh") "Extra high" else it.replaceFirstChar(Char::uppercase)) { set(it) } })
    }
    "exit" -> return Did.Close
    "subtask" -> if (arg.isEmpty()) return Did.Hint("What should it do? /subtask <task>") else
      c.send("Give this to a subagent (one with this conversation's context if you can, else tell it all that it needs), and tell me what comes of it: $arg")
    "tasks" -> return Did.Choose("In the background", (s?.agents.orEmpty() + s?.background.orEmpty()).map { t ->
      Choice(t.text.lineSequence().first(), t.kind.ifEmpty { "agent" }) {
        Did.Ask("Stop it?", t.text, listOf(Choice("Stop") { c.does("stop-task", text = t.id); Did.Done }))
      }
    }, "Nothing runs in the background")
    "version" -> return Did.Answer("Version", "Claude Code " + c.query("get_binary_version").str("version"))
    "skills" -> return Did.Choose("Skills", c.query("get_skills_dialog")?.list("skills").orEmpty().map { k ->
      Choice(k.str("display_name", "name"), listOf(k.str("source"), k.str("description")).filter { it.isNotEmpty() }.joinToString(": ")) { Did.Put("/${k.str("name")} ") }
    }, "There are no skills")
    "mcp" -> return Did.Choose("MCP servers", c.query("mcp_status")?.list("mcpServers").orEmpty().map { m -> Choice(m.str("name"), mcpAbout(m)) { mcpAsk(c, m) } }, "There are no MCP servers")
    "resume" -> return Did.Choose("Earlier sessions", closedSessions(c.hub.home.value, c.hub.earlier(), null, "").take(200).map { (at, e) ->
      Choice(e.title.ifEmpty { "Without a name" }, listOfNotNull(e.cwd.trimEnd('/').substringAfterLast('/'), ago(e.time)).joinToString(" · ")) { Did.Opened(c.hub.resume(at, e)) }
    }, "There are no earlier sessions")
    "rewind" -> {
      if (s == null || s.busy) return Did.Hint("The session is still working")
      return Did.Choose("Go back to a prompt", c.ask(Call("points")).points.orEmpty().asReversed().map { p -> Choice(p.text.lineSequence().first(), p.time?.let { ago(it) }.orEmpty()) { rewindAsk(c, s, p) } }, "There is nothing to go back to")
    }
    in DESKTOP -> return Did.Hint("/$name works only in Terminus on the computer")
    else -> return null
  }
  return Did.Done
}

private fun fields(vararg all: Pair<String, String>) = JsonObject(all.associate { it.first to JsonPrimitive(it.second) })

fun mcpAbout(m: JsonObject): String = when (val s = m.str("status")) {
  "connected" -> "Connected" + (m["tools"] as? JsonArray)?.size?.let { ", $it tools" }.orEmpty()
  "needs-auth" -> "Needs a login"
  "failed" -> "Failed" + m.str("error").let { if (it.isEmpty()) "" else ": $it" }
  "pending" -> "Connecting…"
  "disabled" -> "Turned off"
  else -> s
}

private fun mcpAsk(c: Conversation, m: JsonObject): Did {
  val name = m.str("name")
  val turn = { on: Boolean ->
    Choice(if (on) "Turn On" else "Turn Off") {
      c.query("mcp_toggle", JsonObject(mapOf("serverName" to JsonPrimitive(name), "enabled" to JsonPrimitive(on))))
      Did.Hint("$name is turned ${if (on) "on" else "off"}")
    }
  }
  val login = m.str("status") == "needs-auth"
  return Did.Ask(name, listOf(mcpAbout(m), m.str("urlHost"), if (login) "Log in with /mcp in Terminus on the computer: the page where you do that answers to the computer." else "").filter { it.isNotEmpty() }.joinToString("\n\n"), when {
    m.str("status") == "disabled" -> listOf(turn(true))
    login -> listOf(turn(false))
    else -> listOf(turn(false), Choice("Connect Again") { c.query("mcp_reconnect", fields("serverName" to name)); Did.Hint("$name is connected again") })
  })
}

/** What going back to a prompt would do, as rewindTo in the desktop app. */
private suspend fun rewindAsk(c: Conversation, s: State, p: Point): Did {
  val dry = runCatching { c.query("rewind_files", JsonObject(mapOf("user_message_id" to JsonPrimitive(p.id), "dry_run" to JsonPrimitive(true)))) }.getOrNull()
  val files = (dry?.get("filesChanged") as? JsonArray).orEmpty().map { it.text() }.takeIf { dry?.get("canRewind").text() == "true" }.orEmpty()
  val talk: suspend () -> Did = {
    val ref = c.hub.goBack(c.ref, c.shown.value.state ?: s, p.before)
    c.hub.draft(ref, p.text)
    Did.Opened(ref)
  }
  val back: suspend () -> Unit = {
    val r = c.query("rewind_files", fields("user_message_id" to p.id))
    if (r?.get("canRewind").text() != "true") throw ServerError("The files were not changed back: " + r.str("error").ifEmpty { "not possible" })
  }
  var text = "The conversation goes on from before “${firstWords(p.text)}”. This one stays in the list of earlier sessions."
  if (files.isNotEmpty()) text += "\n\nClaude's edits since then: " + files.take(6).joinToString(", ") { short(it, s.cwd) } + (if (files.size > 6) " and ${files.size - 6} more" else "") + ". What commands changed cannot be taken back."
  return Did.Ask("Go back?", text, listOfNotNull(
    Choice("Conversation") { talk() },
    Choice("Conversation and Files") { back(); talk() }.takeIf { files.isNotEmpty() },
    Choice("Files Only") { back(); Did.Hint("The files are as they were before “${firstWords(p.text)}”") }.takeIf { files.isNotEmpty() },
  ))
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
