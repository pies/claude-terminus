package pl.ninozaur.terminus

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row as LayoutRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** Under the title of a child or a side session: whose it is, and the way back. */
@Composable
fun FamilyBar(hub: Hub, c: Conversation, s: State, side: Side?, run: (suspend () -> Unit) -> Unit, hint: (String) -> Unit, onOpen: (SessionRef) -> Unit) {
  val child = side == null && childFolder(s.cwd)
  if (side == null && !child) return
  val scheme = MaterialTheme.colorScheme
  val home = hub.home.value
  var tree by remember(s.cwd) { mutableStateOf<Tree?>(null) }
  var look by remember { mutableIntStateOf(0) }
  var summing by remember { mutableStateOf(false) }
  if (child) LaunchedEffect(s.cwd, s.busy, s.ended, look) { runCatching { hub.call(c.ref.computer, Call("tree", text = s.cwd)).tree }.getOrNull()?.let { tree = it } }
  val main = home.spaces.flatMap { it.tabs.orEmpty() }.firstOrNull { t -> if (side != null) t.key == side.of else tree?.main?.let { it.isNotEmpty() && it == t.id } == true }
  val name = main?.let { t -> home.sessions[c.ref.computer]?.firstOrNull { it.id == t.id }?.title?.ifEmpty { null } ?: t.title?.ifEmpty { null } }
  val who = (if (side != null) "Side session" else if (name == null) "Child session" else "Child") + if (name == null) "" else " of “$name”"
  Column(Modifier.fillMaxWidth()) {
    MText(listOfNotNull(who, tree?.let { treeText(it) }).joinToString(" · "), Modifier.padding(horizontal = 16.dp), maxLines = 3, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
    LayoutRow(Modifier.padding(horizontal = 4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
      TextButton({ run { hub.mainOf(c.ref, s, tree)?.let(onOpen) ?: hint("Its main session is gone") } }) { MText("Go to Main") }
      if (side != null) TextButton({
        if (!side.told && side.question.isNullOrEmpty()) hint("Nothing was said here yet")
        else if (!side.told) run { giveMain(hub, c, s, "I asked on the side: ${side.question}\n\nThe answer was:\n${side.answer}", onOpen) }
        else {
          summing = true
          run {
            try {
              if (s.state.isEmpty()) c.does("start")
              val text = c.query("side_question", JsonObject(mapOf("question" to JsonPrimitive(FOR_MAIN)))).str("response").trim()
              if (text.isEmpty()) hint("Claude wrote no summary") else giveMain(hub, c, s, "From a side session, “${s.title.orEmpty()}”:\n\n$text", onOpen)
            } finally {
              summing = false
            }
          }
        }
      }, enabled = !summing) { MText(if (summing) "Summing Up…" else "Send to Main") }
      tree?.let { t ->
        TextButton({
          run {
            val now = hub.call(c.ref.computer, Call("tree", text = s.cwd)).tree ?: t
            if (now.dirty || s.busy) c.send(MERGE) else hub.call(c.ref.computer, Call("tree-ask", key = s.id)).text?.let(hint)
            look++
          }
        }, enabled = !t.asked && (t.dirty || t.ahead > 0)) { MText("Ask to Merge") }
      }
    }
    HorizontalDivider(color = scheme.outlineVariant)
  }
}

/** Puts a text in the main session's prompt, for the user to send. */
private suspend fun giveMain(hub: Hub, c: Conversation, s: State, text: String, onOpen: (SessionRef) -> Unit) {
  val m = hub.mainOf(c.ref, s, null) ?: throw ServerError("Its main session is gone")
  hub.draft(m, text)
  onOpen(m)
}

/** One of several things to pick, with a search if they are many. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChooseSheet(d: Did.Choose, onClose: () -> Unit, onPick: (Choice) -> Unit) {
  val scheme = MaterialTheme.colorScheme
  var q by remember(d) { mutableStateOf("") }
  ModalBottomSheet(onClose, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = d.all.size > 8)) {
    MText(d.title, Modifier.padding(horizontal = 20.dp, vertical = 4.dp), style = MaterialTheme.typography.titleMedium)
    if (d.all.size > 8) OutlinedTextField(q, { q = it }, Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 6.dp), singleLine = true, placeholder = { MText("Search") })
    val found = d.all.filter { q.isBlank() || fits(q, it.title, it.about) }
    LazyColumn(Modifier.fillMaxWidth(), contentPadding = PaddingValues(bottom = 24.dp)) {
      if (found.isEmpty()) item { MText(if (d.all.isEmpty()) d.none else "Nothing found", Modifier.padding(20.dp), color = scheme.onSurfaceVariant) }
      items(found) { k ->
        Column(Modifier.fillMaxWidth().clickable { onPick(k) }.padding(horizontal = 20.dp, vertical = 9.dp)) {
          MText(k.title, maxLines = 2, overflow = TextOverflow.Ellipsis)
          if (k.about.isNotEmpty()) MText(k.about, maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
        }
      }
    }
  }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun AskDialog(d: Did.Ask, onClose: () -> Unit, onPick: (Choice) -> Unit) = AlertDialog(
  onDismissRequest = onClose,
  title = { MText(d.title) },
  text = { Column(Modifier.verticalScroll(rememberScrollState())) { MText(d.text) } },
  confirmButton = {
    FlowRow(horizontalArrangement = Arrangement.End, verticalArrangement = Arrangement.Center, itemVerticalAlignment = Alignment.CenterVertically) {
      TextButton(onClose) { MText("Cancel") }
      for (b in d.buttons) TextButton({ onPick(b) }) { MText(b.title) }
    }
  },
)
