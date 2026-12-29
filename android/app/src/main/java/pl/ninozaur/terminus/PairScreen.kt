package pl.ninozaur.terminus

import android.util.Log
import com.google.mlkit.common.MlKitException
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon as MIcon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text as MText
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning

@Composable
fun PairScreen(busy: Boolean, error: String?, onLink: (PairLink) -> Unit) {
  val context = LocalContext.current
  var trouble by remember { mutableStateOf<String?>(null) }
  var typing by remember { mutableStateOf(false) }
  val take = { s: String ->
    val l = PairLink.parse(s)
    trouble = if (l == null) "This is not a Terminus code" else null
    if (l != null) onLink(l)
  }
  Column(
    Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState()).padding(32.dp),
    verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally,
  ) {
    Image(painterResource(R.drawable.ic_launcher_foreground), null, Modifier.size(180.dp))
    MText("Connect to your computer", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
    MText(
      "In Terminus on the computer, open Preferences > Server, let other devices connect, and choose to pair a device. Then scan the code it shows.",
      color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
    )
    if (busy) CircularProgressIndicator() else {
      Button(onClick = {
        val failed = { e: Exception ->
          Log.w("Terminus", "scanner", e)
          trouble = if (e is MlKitException && e.errorCode in setOf(MlKitException.UNAVAILABLE, MlKitException.CODE_SCANNER_UNAVAILABLE)) "The scanner is still being downloaded. Try again in a minute, or scan the code with the camera app"
          else "The scanner did not start. Scan the code with the camera app instead"
        }
        try {
          GmsBarcodeScanning.getClient(context, GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).enableAutoZoom().build())
            .startScan().addOnSuccessListener { take(it.rawValue.orEmpty()) }
            .addOnFailureListener { failed(it) }
        } catch (e: RuntimeException) { // Google's part of it, which can be missing or broken
          failed(e)
        }
      }) {
        MIcon(painterResource(R.drawable.ic_scan), null, Modifier.padding(end = 8.dp))
        MText("Scan the Code")
      }
      TextButton(onClick = { typing = true }) { MText("Paste a Link") }
    }
    (trouble ?: error)?.let { MText(it, color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center) }
  }
  if (typing) {
    var text by remember { mutableStateOf("") }
    AlertDialog(
      onDismissRequest = { typing = false },
      title = { MText("Pairing link") },
      text = { OutlinedTextField(text, { text = it }, placeholder = { MText("terminus://pair?…") }, maxLines = 5) },
      confirmButton = { TextButton(onClick = { typing = false; take(text) }) { MText("Connect") } },
      dismissButton = { TextButton(onClick = { typing = false }) { MText("Cancel") } },
    )
  }
}
