package pl.ninozaur.terminus

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val light = lightColorScheme(
  primary = Color(0xFFB2512F), onPrimary = Color.White, primaryContainer = Color(0xFFFFDBCF), onPrimaryContainer = Color(0xFF3A0B00),
  secondary = Color(0xFF77574C), secondaryContainer = Color(0xFFF1E4DF), onSecondaryContainer = Color(0xFF2C160D),
  background = Color(0xFFFCFAF9), surface = Color(0xFFFCFAF9), onSurface = Color(0xFF211C1A), onSurfaceVariant = Color(0xFF6B625E),
  surfaceContainerLow = Color(0xFFF7F3F1), surfaceContainer = Color(0xFFF2EDEB), surfaceContainerHigh = Color(0xFFECE6E3), surfaceContainerHighest = Color(0xFFE6E0DD),
  outline = Color(0xFF8A807B), outlineVariant = Color(0xFFDDD5D1),
)
private val dark = darkColorScheme(
  primary = Color(0xFFF0A083), onPrimary = Color(0xFF5B1B02), primaryContainer = Color(0xFF7B3518), onPrimaryContainer = Color(0xFFFFDBCF),
  secondary = Color(0xFFE7BDAF), secondaryContainer = Color(0xFF3B302C), onSecondaryContainer = Color(0xFFFFDBCF),
  background = Color(0xFF1A171C), surface = Color(0xFF1A171C), onSurface = Color(0xFFECE6E3), onSurfaceVariant = Color(0xFFADA4A6),
  surfaceContainerLow = Color(0xFF211D23), surfaceContainer = Color(0xFF26222A), surfaceContainerHigh = Color(0xFF302B34), surfaceContainerHighest = Color(0xFF3B353F),
  outline = Color(0xFF958B8E), outlineVariant = Color(0xFF453E48),
)

@Composable
fun TerminusTheme(content: @Composable () -> Unit) =
  MaterialTheme(colorScheme = if (isSystemInDarkTheme()) dark else light, content = content)

object Shades {
  val waiting @Composable get() = if (isSystemInDarkTheme()) Color(0xFFFFC46B) else Color(0xFF9A6200)
  val good @Composable get() = if (isSystemInDarkTheme()) Color(0xFF8FD694) else Color(0xFF2E7D32)
}
