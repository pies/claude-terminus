package pl.ninozaur.terminus

import java.util.UUID
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

/** A row with a name that stays while the conversation shows. */
data class Item(val id: String, val row: Row)

/** What a session's screen shows. */
data class Shown(
  val items: List<Item> = emptyList(), // the latest last
  val state: State? = null,
  val past: Long = 0, // there are earlier messages
  val reading: Boolean = false, // and they are being read
  val online: Boolean = false,
  val error: String? = null,
  val commands: List<Command> = emptyList(), // Claude Code's
  val models: List<Model> = emptyList(),
)

/** A session as the server has it: what changed since the number that came last comes as an update. */
class Conversation(private val hub: Hub, var ref: SessionRef) {
  private val _shown = MutableStateFlow(Shown())
  val shown: StateFlow<Shown> = _shown
  var epoch = 0L
    private set
  var seq = 0L
    private set
  private val rows = sortedMapOf<Int, Item>()
  private var earlier = listOf<Item>()
  private var past = 0L

  /** On the hub's thread, as offline and failed. */
  fun take(u: Update) {
    if (u.epoch != epoch) { // another conversation, or the server started again
      rows.clear()
      earlier = emptyList()
      past = 0
      epoch = u.epoch
    }
    seq = u.seq
    for (r in u.rows.orEmpty()) {
      if (r.note != null && r.note.past > 0) {
        if (r.n !in rows && earlier.isEmpty()) past = r.note.past
        continue
      }
      rows[r.n] = Item("$epoch/${r.n}", r)
    }
    _shown.update { it.copy(items = earlier + rows.values, state = u.state ?: it.state, past = past, online = true, error = null,
      commands = if (u.choices != null) u.choices.commands.orEmpty() else it.commands, models = if (u.choices != null) u.choices.models.orEmpty() else it.models) }
  }

  fun offline() = _shown.update { it.copy(online = false, reading = false) }

  fun failed(why: String?) = _shown.update { it.copy(error = why) }

  fun more() = hub.scope.launch {
    val from = past
    val of = epoch
    if (from == 0L || _shown.value.reading) return@launch
    _shown.update { it.copy(reading = true) }
    val p = runCatching { hub.call(ref.computer, Call("history", key = ref.key, past = from)).past }.getOrNull()
    if (p != null && of == epoch) {
      earlier = p.rows.orEmpty().mapIndexed { i, r -> Item("$epoch/past$from/$i", r) } + earlier
      past = p.past
    }
    _shown.update { it.copy(items = earlier + rows.values, past = past, reading = false) }
  }

  private fun use() = hub.use(ref.key, _shown.value.state?.id)

  /** Sends a prompt: twice with the same key is still one prompt. */
  suspend fun send(text: String, images: List<String>) {
    use()
    val prompt = Prompt(UUID.randomUUID().toString(), text, images.ifEmpty { null })
    val c = Call("prompt", key = ref.key, prompt = prompt, media = images.map { "image/jpeg" }.ifEmpty { null })
    try {
      hub.call(ref.computer, c, 20_000)
    } catch (_: Lost) { // once more, over a new connection
      hub.wake()
      kotlinx.coroutines.delay(2500)
      hub.call(ref.computer, c.copy(key = ref.key), 20_000)
    }
  }

  /** Asks Claude Code for something. */
  suspend fun query(what: String, fields: JsonObject? = null): JsonObject? =
    hub.call(ref.computer, Call("query", key = ref.key, text = what, fields = fields), 90_000).result as? JsonObject

  suspend fun does(what: String, request: String? = null, always: Boolean? = null, text: String? = null, answers: Map<String, String>? = null) {
    if (what != "start" && what != "reload") use()
    hub.call(ref.computer, Call(what, key = ref.key, request = request, always = always, text = text, answers = answers))
  }
}
