package pl.ninozaur.terminus

import java.util.UUID
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

/** A row with a name that stays while the conversation shows. */
data class Item(val id: String, val row: Row, val past: Long = 0, val place: Int = 0) // where the server has it: Call.row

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
class Conversation(val hub: Hub, var ref: SessionRef) {
  private val _shown = MutableStateFlow(Shown())
  val shown: StateFlow<Shown> = _shown
  var epoch = 0L
    private set
  var seq = 0L
    private set
  private val rows = sortedMapOf<Int, Item>()
  private var earlier = listOf<Item>()
  private var past = 0L
  var users = 0 // the screens it is on; on the hub's thread
  private val whole = object : LinkedHashMap<String, Row>(16, 0.75f, true) { // steps that were opened
    override fun removeEldestEntry(eldest: Map.Entry<String, Row>) = size > 8
  }

  /** All of a row that came without its long parts; null: it can't be got now. */
  suspend fun whole(i: Item): Row? {
    val key = "${i.id}/${i.row.seq}"
    synchronized(whole) { whole[key] }?.let { return it }
    val c = Call("row", key = ref.key, epoch = i.id.substringBefore('/').toLong(), past = i.past, row = i.place)
    return try {
      hub.call(ref.computer, c, 60_000).past?.rows?.firstOrNull()?.also { synchronized(whole) { whole[key] = it } }
    } catch (_: java.io.IOException) {
      null
    }
  }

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
      rows[r.n] = Item("$epoch/${r.n}", r, place = r.n)
    }
    _shown.update { it.copy(items = earlier + rows.values, state = u.state ?: it.state, past = past, online = true, error = null,
      commands = if (u.choices != null) u.choices.commands.orEmpty() else it.commands, models = if (u.choices != null) u.choices.models.orEmpty() else it.models) }
  }

  /** It shows again: what it had is good, until the server says what changed. */
  fun online() = _shown.update { it.copy(online = it.state != null, error = null) }

  fun offline() = _shown.update { it.copy(online = false, reading = false) }

  fun failed(why: String?) = _shown.update { it.copy(error = why) }

  fun more() = hub.scope.launch {
    val from = past
    val of = epoch
    if (from == 0L || _shown.value.reading) return@launch
    _shown.update { it.copy(reading = true) }
    val p = runCatching { hub.call(ref.computer, Call("history", key = ref.key, past = from, light = true)).past }.getOrNull()
    if (p != null && of == epoch) {
      earlier = p.rows.orEmpty().mapIndexed { i, r -> Item("$epoch/past$from/$i", r, from, i) } + earlier
      past = p.past
    }
    _shown.update { it.copy(items = earlier + rows.values, past = past, reading = false) }
  }

  /** Sends a prompt: twice with the same key is still one prompt. */
  suspend fun send(text: String, images: List<String> = emptyList(), side: SideNote? = null) {
    val prompt = Prompt(UUID.randomUUID().toString(), text, images.ifEmpty { null }, side)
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

  suspend fun ask(c: Call): Reply = hub.call(ref.computer, c.copy(key = ref.key))

  suspend fun does(what: String, request: String? = null, always: Boolean? = null, text: String? = null, answers: Map<String, String>? = null) {
    hub.call(ref.computer, Call(what, key = ref.key, request = request, always = always, text = text, answers = answers))
  }
}
