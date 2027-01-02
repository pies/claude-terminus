package pl.ninozaur.terminus

import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
  private var link by mutableStateOf<PairLink?>(null)
  private var connection by mutableStateOf(false) // tell about the notification of the connection
  private var target by mutableStateOf<SessionRef?>(null)
  private var task by mutableStateOf<Pair<String, String>?>(null) // to show: its list, its ID

  override fun onCreate(savedInstanceState: Bundle?) {
    super.onCreate(savedInstanceState)
    enableEdgeToEdge()
    if (savedInstanceState == null) take(intent)
    val hub = (application as App).hub
    setContent {
      TerminusTheme {
        Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
          val computer by hub.computer.collectAsStateWithLifecycle()
          var at by rememberSaveable { mutableStateOf<List<String>?>(null) } // the session that shows: computer, key
          var other by rememberSaveable { mutableStateOf(false) } // choosing one to open
          var told by rememberSaveable { mutableStateOf(false) } // what was told lately
          var place by rememberSaveable { mutableStateOf(Place.SESSIONS) }
          val scope = rememberCoroutineScope()
          var busy by remember { mutableStateOf(false) }
          var error by remember { mutableStateOf<String?>(null) }
          // Android 17 asks the user before an app may reach the local network.
          val network = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { hub.wake() }
          val pairNow = { l: PairLink ->
            busy = true
            error = null
            scope.launch {
              try {
                hub.pair(l)
                at = null
              } catch (e: java.io.IOException) {
                error = e.message
              }
              busy = false
            }
          }
          var asked by remember { mutableStateOf<PairLink?>(null) }
          val networkThenPair = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
            if (ok) asked?.let { pairNow(it) } else error = "Terminus needs the local network to reach your computer. Allow it in Android's settings"
          }
          LaunchedEffect(computer?.fingerprint) {
            if (computer != null && Build.VERSION.SDK_INT >= 37) network.launch("android.permission.ACCESS_LOCAL_NETWORK")
          }
          LaunchedEffect(target) {
            target?.let { at = listOf(it.computer, it.key) }
            target = null
          }
          LaunchedEffect(task) {
            val (list, _) = task ?: return@LaunchedEffect
            at = null
            other = false
            told = false
            place = Place.TODO
            hub.home.first { it.connected && it.loaded }
            runCatching { hub.showList(list) }
          }
          val shown = at?.let { SessionRef(it[0], it[1]) }
          when {
            computer == null -> PairScreen(busy, error) { link = it }
            shown != null -> {
              BackHandler { at = null }
              androidx.compose.runtime.key(shown) { SessionScreen(hub, shown, { at = listOf(it.computer, it.key) }) { at = null } }
            }
            told -> HistoryScreen(hub, { told = false }, { task = it }) { ref -> at = listOf(ref.computer, ref.key) }
            other -> OpenScreen(hub, { other = false }) { ref ->
              other = false
              at = listOf(ref.computer, ref.key)
            }
            else -> {
              LifecycleStartEffect(Unit) {
                hub.showLists(true)
                onStopOrDispose { hub.showLists(false) }
              }
              val go = { to: Place ->
                if (place == Place.INBOX && to != Place.INBOX) hub.seen()
                place = to
              }
              BackHandler(place != Place.SESSIONS) { go(Place.SESSIONS) }
              val bar = @Composable { PlaceBar(hub, place, go) }
              val open = { ref: SessionRef -> at = listOf(ref.computer, ref.key) }
              when (place) {
                Place.SESSIONS -> HomeScreen(hub, bar, { told = true }, { other = true }, open)
                Place.TODO -> TodoScreen(hub, bar, task?.second, { task = null }, open)
                Place.INBOX -> InboxScreen(hub, bar)
              }
            }
          }
          if (connection) AlertDialog(
            onDismissRequest = { connection = false },
            title = { MText("Why this notification?") },
            text = { MText("$WHY\n\n$HIDE") },
            confirmButton = {
              TextButton(onClick = {
                connection = false
                startActivity(Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName).putExtra(Settings.EXTRA_CHANNEL_ID, Alerts.CONNECTED))
              }) { MText("Open Settings") }
            },
            dismissButton = { TextButton(onClick = { connection = false }) { MText("Close") } },
          )
          link?.let { l ->
            AlertDialog(
              onDismissRequest = { link = null },
              title = { MText("Connect to ${l.name.ifEmpty { "this computer" }}?") },
              text = { MText("This phone will show its Claude sessions, and can tell them what to do. Go on only if you have just made this code yourself." + if (computer != null) " It replaces ${computer?.name}." else "") },
              confirmButton = {
                TextButton(onClick = {
                  link = null
                  asked = l
                  if (Build.VERSION.SDK_INT >= 37) networkThenPair.launch("android.permission.ACCESS_LOCAL_NETWORK") else pairNow(l)
                }) { MText("Connect") }
              },
              dismissButton = { TextButton(onClick = { link = null }) { MText("Cancel") } },
            )
          }
        }
      }
    }
  }

  override fun onNewIntent(intent: Intent) {
    super.onNewIntent(intent)
    take(intent)
  }

  private fun take(i: Intent) {
    if (i.action == Intent.ACTION_VIEW) i.dataString?.let { PairLink.parse(it) }?.let { l ->
      // Android gives the app its first intent again when it comes back: a code is asked about once.
      val seen = getSharedPreferences("links", MODE_PRIVATE)
      if (seen.getString("last", "") != l.code) link = l
      seen.edit().putString("last", l.code).apply()
    }
    if (i.action == "connection" && i.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY == 0) connection = true
    val key = i.getStringExtra("key")
    val list = i.getStringExtra("list")
    if (i.action == "task" && list != null) task = list to i.getStringExtra("task").orEmpty()
    if (i.action == "session" && key != null) target = SessionRef(i.getStringExtra("computer").orEmpty(), key)
  }
}
