package pl.ninozaur.terminus

import android.app.Application
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

class App : Application() {
  lateinit var hub: Hub
    private set

  override fun onCreate() {
    super.onCreate()
    hub = Hub(this)
    Alerts.start(this, hub)
    ProcessLifecycleOwner.get().lifecycle.addObserver(object : DefaultLifecycleObserver {
      private var leaving: Job? = null

      override fun onStart(owner: LifecycleOwner) {
        shown = true
        leaving?.cancel()
        hub.wake()
        if (hub.notify.value == true && hub.computer.value != null) StayConnected.start(this@App)
      }

      override fun onStop(owner: LifecycleOwner) {
        shown = false
        leaving = hub.scope.launch { // not for a look at another app
          delay(60_000)
          if (hub.notify.value != true) hub.sleep()
        }
      }
    })
  }

  companion object {
    /** The app is on the screen. */
    @Volatile var shown = false
  }
}
