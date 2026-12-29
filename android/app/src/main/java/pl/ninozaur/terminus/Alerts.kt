package pl.ninozaur.terminus

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch

/** Shows what the server says the user should know, and takes away what no longer holds. */
object Alerts {
  const val CONNECTED = "connected"
  private const val UPDATE = "update"
  private const val ACCENT = 0xFFCC6A49.toInt()
  // Each its own channel, so that they can be silenced one by one in Android's settings.
  private val kinds = mapOf(
    "waiting" to "Claude needs you", "failed" to "A session stopped", "finished" to "Claude has finished", "other" to "Other news",
  )

  private fun channel(kind: String) = if (kind in kinds) kind else "other"

  fun start(app: App, hub: Hub) {
    val m = app.getSystemService(NotificationManager::class.java)
    for ((id, name) in kinds) {
      val how = if (id == "waiting" || id == "failed") NotificationManager.IMPORTANCE_HIGH else NotificationManager.IMPORTANCE_DEFAULT
      m.createNotificationChannel(NotificationChannel(id, name, how))
    }
    m.createNotificationChannel(NotificationChannel(UPDATE, "Updates of this app", NotificationManager.IMPORTANCE_LOW))
    m.createNotificationChannel(NotificationChannel(CONNECTED, "Connection", NotificationManager.IMPORTANCE_MIN).apply { setShowBadge(false) })
    hub.scope.launch {
      val here = mutableMapOf<String, Notice>()
      hub.notices.combine(hub.notify) { n, on -> if (on == true) n else emptyMap() }.collect { all ->
        // A server that can't be reached for a moment keeps what it said.
        val now = all.flatMap { (computer, list) -> list.map { "$computer/${it.id}" to (computer to it) } }.toMap()
        for (id in here.keys - now.keys) {
          here.remove(id)
          NotificationManagerCompat.from(app).cancel(id, 1)
        }
        for ((id, of) in now) {
          val (computer, n) = of
          if (here[id] == n) continue
          here[id] = n
          show(app, id, computer, n)
        }
      }
    }
    hub.scope.launch {
      hub.update.collect { b ->
        if (b == null) NotificationManagerCompat.from(app).cancel(UPDATE, 1)
        else if (hub.notify.value == true && !App.shown) post(app, UPDATE, 1, NotificationCompat.Builder(app, UPDATE)
          .setSmallIcon(R.drawable.ic_notification).setColor(ACCENT).setAutoCancel(true)
          .setContentTitle("An update of Terminus is ready").setContentText("Version ${b.version}")
          .setContentIntent(openApp(app, null, null)).build())
      }
    }
  }

  private fun show(app: App, id: String, computer: String, n: Notice) {
    val b = NotificationCompat.Builder(app, channel(n.kind))
      .setSmallIcon(R.drawable.ic_notification).setColor(ACCENT)
      .setContentTitle(n.title.ifEmpty { "Terminus" }).setContentText(n.body)
      .setStyle(NotificationCompat.BigTextStyle().bigText(n.body))
      .setAutoCancel(true).setContentIntent(openApp(app, computer, n.key))
    if (!n.request.isNullOrEmpty() && !n.key.isNullOrEmpty()) {
      val allow = Intent(app, AllowReceiver::class.java).setData(Uri.fromParts("allow", id, n.request))
        .putExtra("computer", computer).putExtra("key", n.key).putExtra("request", n.request)
      val pending = PendingIntent.getBroadcast(app, 0, allow, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
      b.addAction(NotificationCompat.Action.Builder(0, "Allow", pending).setAuthenticationRequired(true).build()) // not from a locked phone
    }
    post(app, id, 1, b.build())
  }

  private fun post(c: Context, tag: String, id: Int, n: Notification) {
    if (ContextCompat.checkSelfPermission(c, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED || Build.VERSION.SDK_INT < 33) {
      NotificationManagerCompat.from(c).notify(tag, id, n)
    }
  }

  fun openApp(c: Context, computer: String?, key: String?): PendingIntent {
    val i = Intent(c, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    if (key != null) i.setAction("session").setData(Uri.fromParts("session", "$computer/$key", null)).putExtra("computer", computer).putExtra("key", key)
    return PendingIntent.getActivity(c, 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
  }
}

/** The button Allow of a notification. */
class AllowReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    val hub = (context.applicationContext as App).hub
    val done = goAsync()
    hub.scope.launch {
      runCatching {
        hub.call(intent.getStringExtra("computer").orEmpty(), Call("allow", key = intent.getStringExtra("key"), request = intent.getStringExtra("request")), 8000)
      }
      done.finish() // the notice goes once the server says so
    }
  }
}

/** Keeps the app connected while it doesn't show, for its notifications. */
class StayConnected : Service() {
  private var job: Job? = null

  override fun onBind(intent: Intent?): IBinder? = null

  override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
    val hub = (application as App).hub
    ServiceCompat.startForeground(this, 1, notification(hub), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
    if (hub.notify.value != true || hub.computer.value == null) {
      stopSelf()
      return START_NOT_STICKY
    }
    hub.wake()
    if (job == null) job = hub.scope.launch {
      var was = ""
      hub.home.collect {
        val now = text(hub)
        if (now != was) {
          was = now
          getSystemService(NotificationManager::class.java).notify(1, notification(hub))
        }
      }
    }
    return START_STICKY
  }

  override fun onDestroy() {
    job?.cancel()
  }

  private fun text(hub: Hub): String {
    val h = hub.home.value
    if (!h.connected) return "Not connected"
    val all = h.sessions.values.flatten()
    val waiting = all.count { it.state == "waiting" }
    val working = all.count { it.state == "working" }
    return listOfNotNull(
      if (working > 0) "$working working" else null, if (waiting > 0) "$waiting waiting for you" else null,
    ).joinToString(", ").ifEmpty { "Nothing is running" }
  }

  private fun notification(hub: Hub): Notification = NotificationCompat.Builder(this, Alerts.CONNECTED)
    .setSmallIcon(R.drawable.ic_notification).setOngoing(true).setSilent(true).setShowWhen(false)
    .setContentTitle(hub.computer.value?.name ?: "Terminus").setContentText(text(hub))
    .setContentIntent(Alerts.openApp(this, null, null)).build()

  companion object {
    fun start(c: Context) = runCatching { ContextCompat.startForegroundService(c, Intent(c, StayConnected::class.java)) }
    fun stop(c: Context) = c.stopService(Intent(c, StayConnected::class.java))
  }
}

/** After the phone started, or the app was updated. */
class BootReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    val hub = (context.applicationContext as App).hub
    if (hub.notify.value == true && hub.computer.value != null) StayConnected.start(context)
  }
}
