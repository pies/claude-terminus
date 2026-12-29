package pl.ninozaur.terminus

import android.annotation.SuppressLint
import android.net.Uri
import android.util.Base64
import java.io.BufferedReader
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509TrustManager
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.encodeToString

/** What the QR code says: where the computer is, how it is known, and a code that is good once. */
data class PairLink(val addrs: List<String>, val fingerprint: String, val code: String, val name: String) {
  companion object {
    fun parse(s: String): PairLink? {
      val u = Uri.parse(s.trim())
      if (u.scheme != "terminus" || u.host != "pair") return null
      val l = PairLink(u.getQueryParameters("a"), u.getQueryParameter("f") ?: "", u.getQueryParameter("c") ?: "", u.getQueryParameter("n") ?: "")
      return l.takeIf { it.addrs.isNotEmpty() && it.fingerprint.isNotEmpty() && it.code.isNotEmpty() }
    }
  }
}

/** The computer this phone was paired with. */
@Serializable
data class Computer(val name: String, val addrs: List<String>, val fingerprint: String, val device: String = "", val token: String = "")

/** What the server answered, as it says it to people. */
class ServerError(message: String) : IOException(message)

class Lost : IOException("The connection to the computer was lost")

/** Knows a server by its certificate's fingerprint: nobody signed it, and its name says nothing. */
@SuppressLint("CustomX509TrustManager")
private class Pinned(private val fingerprint: String) : X509TrustManager {
  override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = throw CertificateException()

  override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
    val hash = MessageDigest.getInstance("SHA-256").digest(chain[0].encoded)
    val want = runCatching { Base64.decode(fingerprint, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP) }.getOrNull()
    if (want == null || !MessageDigest.isEqual(hash, want)) {
      throw CertificateException("Another server answers there: it is not the one this phone was paired with")
    }
  }

  override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** A connection to a server: calls and their answers, and news in between. JSON, one message a line. */
class Connection private constructor(private val socket: Socket, private val input: BufferedReader) {
  private val nextId = AtomicLong()
  private val waiting = ConcurrentHashMap<Long, CompletableDeferred<Reply>>()
  private val out = Channel<ByteArray>(Channel.UNLIMITED)
  @Volatile private var lost = false

  /** Runs the connection until it is lost: onNews gets what comes unasked, in order. */
  suspend fun run(onNews: suspend (Reply) -> Unit) = withContext(Dispatchers.IO) {
    try {
      coroutineScope {
        val writer = launch {
          try {
            val o = socket.getOutputStream()
            for (line in out) o.write(line)
          } catch (_: IOException) {
            close()
          }
        }
        try {
          while (true) {
            val line = input.readLine() ?: break
            val r = json.decodeFromString<Reply>(line)
            if (r.id != 0L) waiting.remove(r.id)?.complete(r) else onNews(r)
          }
        } catch (_: IOException) {
        } catch (_: SerializationException) { // not a server we know
        } finally {
          writer.cancel()
        }
      }
    } finally {
      close()
      waiting.values.forEach { it.completeExceptionally(Lost()) }
      waiting.clear()
    }
  }

  suspend fun call(c: Call, most: Long = 30_000): Reply {
    val id = nextId.incrementAndGet()
    val answer = CompletableDeferred<Reply>()
    waiting[id] = answer
    if (lost) throw Lost()
    out.trySend((json.encodeToString(c.copy(id = id)) + "\n").toByteArray())
    val r = try {
      withTimeoutOrNull(most) { answer.await() } ?: throw Lost()
    } finally {
      waiting.remove(id)
    }
    r.error?.let { throw ServerError(it) }
    return r
  }

  /** Whether the server still answers; if not, the connection ends. */
  suspend fun check(most: Long) {
    try {
      call(Call("ping"), most)
    } catch (_: ServerError) {
    } catch (_: Lost) {
      close()
    }
  }

  fun close() {
    lost = true
    out.close()
    // A TLS socket says goodbye as it closes, which may take a while: not on the caller's thread.
    Thread { runCatching { socket.close() } }.start()
  }

  companion object {
    /** Connects, to a computer behind this one with [to]. With a code it pairs: the reply has Paired. */
    suspend fun open(c: Computer, to: List<String> = emptyList(), pair: Auth? = null): Pair<Connection, Reply> = withContext(Dispatchers.IO) {
      val socket = dial(c)
      try {
        socket.soTimeout = 15_000
        val hello = Call("hello", id = 1, protocol = PROTOCOL, to = to.ifEmpty { null }, auth = pair ?: Auth(device = c.device, token = c.token))
        socket.outputStream.write((json.encodeToString(hello) + "\n").toByteArray())
        val input = socket.inputStream.bufferedReader()
        val r = json.decodeFromString<Reply>(input.readLine() ?: throw Lost())
        r.error?.let { throw ServerError(it) }
        if (r.hops != to.size) throw ServerError("Update Terminus on ${c.name}: it can't lead to other computers yet")
        socket.soTimeout = 0
        val k = Connection(socket, input)
        k.nextId.set(1)
        k to r
      } catch (e: Exception) {
        runCatching { socket.close() }
        throw e
      }
    }

    /** The first of the computer's addresses that answers with its certificate. */
    private suspend fun dial(c: Computer): SSLSocket {
      val tls = SSLContext.getInstance("TLSv1.3").apply { init(null, arrayOf(Pinned(c.fingerprint)), null) }
      val results = Channel<Pair<Int, Result<SSLSocket>>>(Channel.UNLIMITED)
      val sockets = c.addrs.mapIndexed { i, addr ->
        val plain = Socket()
        Thread {
          results.trySend(i to runCatching {
            val port = addr.substringAfterLast(':').toInt()
            val host = addr.substringBeforeLast(':').removeSurrounding("[", "]")
            plain.connect(InetSocketAddress(host, port), 8000)
            plain.tcpNoDelay = true
            plain.soTimeout = 8000
            val s = tls.socketFactory.createSocket(plain, host, port, true) as SSLSocket
            s.enabledProtocols = arrayOf("TLSv1.3")
            s.startHandshake()
            s
          })
        }.start()
        plain
      }
      var error: Throwable? = null
      var found: SSLSocket? = null
      var taken = -1
      try {
        withTimeout(12_000) {
          repeat(c.addrs.size) {
            val (which, r) = results.receive()
            r.getOrNull()?.let { found = it; taken = which; return@withTimeout }
            // "Another server answers" says more than "not found".
            if (error == null || r.exceptionOrNull() is javax.net.ssl.SSLException) error = r.exceptionOrNull()
          }
        }
      } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
        error = error ?: e
      } finally {
        sockets.forEachIndexed { i, s -> if (i != taken) runCatching { s.close() } }
      }
      return found ?: throw IOException(explain(error, c.name), error)
    }

    private fun explain(e: Throwable?, name: String): String {
      var cause = e
      while (cause != null) {
        if (cause is CertificateException) return cause.message ?: "Another server answers there"
        cause = cause.cause
      }
      return "Can't reach ${name.ifEmpty { "the computer" }}. Is it on, and on the same network?"
    }
  }
}
