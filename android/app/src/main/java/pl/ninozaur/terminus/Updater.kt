package pl.ninozaur.terminus

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import java.io.IOException
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.withContext

/**
 * Installs the newest build that the paired computer has. Android takes it only if it is signed
 * with the key of the one that is installed, and asks the user, at least the first time.
 */
object Updater {
  sealed interface Now
  data object Nothing : Now
  data class Loading(val part: Float) : Now
  data object Installing : Now
  data class Failed(val why: String) : Now

  val now = MutableStateFlow<Now>(Nothing)

  suspend fun update(context: Context, hub: Hub, b: AppBuild) = withContext(Dispatchers.IO) {
    if (now.value is Loading) return@withContext
    now.value = Loading(0f)
    val installer = context.packageManager.packageInstaller
    var id = -1
    try {
      val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
      params.setAppPackageName(context.packageName)
      params.setSize(b.size)
      if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
      id = installer.createSession(params)
      installer.openSession(id).use { s ->
        val hash = MessageDigest.getInstance("SHA-256")
        s.openWrite("terminus.apk", 0, b.size).use { out ->
          var at = 0L
          while (at < b.size) {
            val part = hub.updatePart(b, at)
            if (part.isEmpty()) throw IOException("The update ended too early")
            out.write(part)
            hash.update(part)
            at += part.size
            now.value = Loading(at.toFloat() / b.size)
          }
          s.fsync(out)
        }
        if (hash.digest().joinToString("") { "%02x".format(it) } != b.sha256) throw IOException("The update was damaged on its way")
        now.value = Installing
        val back = Intent(context, InstallReceiver::class.java)
        s.commit(PendingIntent.getBroadcast(context, id, back, PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT).intentSender)
      }
    } catch (e: Exception) {
      if (id >= 0) runCatching { installer.abandonSession(id) }
      now.value = Failed(e.message ?: "The update failed")
      if (e is kotlinx.coroutines.CancellationException) throw e
    }
  }
}

class InstallReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) {
    when (intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
      PackageInstaller.STATUS_PENDING_USER_ACTION -> {
        @Suppress("DEPRECATION")
        val ask = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
        context.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
      }
      PackageInstaller.STATUS_SUCCESS -> Updater.now.value = Updater.Nothing
      PackageInstaller.STATUS_FAILURE_ABORTED -> Updater.now.value = Updater.Nothing
      else -> Updater.now.value = Updater.Failed(intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: "Android did not install the update")
    }
  }
}
