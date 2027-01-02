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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.io.IOException

/** What the computer told lately, here or there; a tap opens what it is about. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HistoryScreen(hub: Hub, onBack: () -> Unit, onTask: (Pair<String, String>) -> Unit, onOpen: (SessionRef) -> Unit) {
  val home by hub.home.collectAsStateWithLifecycle()
  val now by hub.notices.collectAsStateWithLifecycle()
  val snack = remember { SnackbarHostState() }
  val scope = rememberCoroutineScope()
  val opener = remember { Opener(scope, snack, onOpen) }
  var all by remember { mutableStateOf<List<Notice>?>(null) }
  var error by remember { mutableStateOf<String?>(null) }
  LaunchedEffect(home.connected, now) {
    if (home.connected) try {
      all = hub.told()
      error = null
    } catch (e: IOException) {
      error = e.message
    }
  }
  BackHandler(onBack = onBack)
  Scaffold(
    snackbarHost = { SnackbarHost(snack) },
    topBar = { TopAppBar({ MText("Notifications") }, navigationIcon = { IconButton(onClick = onBack) { MIcon(painterResource(R.drawable.ic_back), "Back") } }) },
  ) { pad ->
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = pad.calculateTopPadding(), bottom = pad.calculateBottomPadding() + 24.dp)) {
      val list = all
      if (error != null) item("error") { Banner(error!!) {} }
      if (list == null) item("loading") { if (error == null) Box(Modifier.fillMaxWidth().padding(48.dp), Alignment.Center) { CircularProgressIndicator() } }
      else if (list.isEmpty()) item("none") { Quiet("Nothing yet") }
      else items(list.withIndex().toList(), { it.index }) { (i, n) ->
        val scheme = MaterialTheme.colorScheme
        val session = n.session?.ifEmpty { null }
        val task = n.list?.ifEmpty { null }
        LayoutRow(
          Modifier.fillMaxWidth().clickable(session != null || task != null) {
            if (session != null) opener.go("$i") { hub.find("", session) ?: throw ServerError("That session is gone") } else onTask(task!! to n.task.orEmpty())
          }.padding(horizontal = 16.dp, vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
          Column(Modifier.weight(1f)) {
            MText(n.title, fontWeight = if (n.over) null else FontWeight.SemiBold, color = if (n.over) scheme.onSurfaceVariant else scheme.onSurface)
            if (!n.body.isNullOrEmpty()) MText(n.body, maxLines = 4, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            MText(listOfNotNull(n.at?.let { ago(it) }, n.computer?.ifEmpty { null }?.let { "on $it" }).joinToString(" · "), style = MaterialTheme.typography.labelMedium, color = scheme.outline)
          }
          if (opener.now == "$i") CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
        }
      }
    }
  }
}
