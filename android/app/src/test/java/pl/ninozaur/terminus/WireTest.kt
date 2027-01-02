package pl.ninozaur.terminus

import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class WireTest {
  @Test fun onlyWhatIsSaidIsSent() {
    assertEquals("""{"do":"watch","id":3,"key":"k","epoch":0,"seq":0}""", json.encodeToString(Call("watch", id = 3, key = "k", epoch = 0, seq = 0)))
    assertEquals("""{"do":"open","open":{"id":"a","cwd":"/w"}}""", json.encodeToString(Call("open", open = Open("a", cwd = "/w"))))
  }

  @Test fun anUpdateWithWhatIsNotKnownHere() {
    val r = json.decodeFromString<Reply>("""{"update":{"key":"k","epoch":5,"seq":9,"new":1,"rows":[{"n":0,"seq":2,"prompt":{"text":"Hi"}},
      {"n":1,"seq":3,"tool":{"id":"t","name":"Bash","input":{"command":"ls\n-l"},"done":true,"text":"a","changes":null}}],
      "state":{"key":"k","id":"i","cwd":"/w","state":"working","busy":true,"todos":{"":[{"id":"1","subject":"One","status":"completed"},{"id":"2","subject":"Two","active":"Doing two","status":"in_progress"},{"id":"3","subject":"Three","status":"pending"}]}}}}""")
    val u = r.update!!
    assertEquals("ls", summary(u.rows!![1].tool!!, "/w"))
    assertEquals(Step(1, 2, 3, "Doing two"), stepOf(u.state!!.todos!![""]))
    assertEquals("Doing two", progress(u.state))
  }

  @Test fun sessionsAreInTheirProjects() {
    val h = Home(
      spaces = listOf(
        Space("s1", project = Project("Shop", icon = "🛒"), tabs = listOf(Tab("t1", id = "a", cwd = "/w"), Tab("t2", file = "x"), Tab("t3", id = "b", computer = "pc", cwd = "/w"))),
        Space("s2", tabs = emptyList()),
      ),
      sessions = mapOf("" to listOf(State(key = "a0", id = "a", title = "Cart"), State(key = "c", id = "c")), "pc" to listOf(State(key = "b", id = "b"))),
    )
    val g = groups(h)
    assertEquals(listOf("🛒 Shop", "Other sessions"), g.map { it.title })
    assertEquals(listOf("a0", "b"), g[0].entries.map { it.state?.key })
    assertEquals("Cart", g[0].entries[0].title)
    assertEquals(listOf("c"), g[1].entries.map { it.state?.key })
  }

  @Test fun aPageOfTheList() {
    val p = json.decodeFromString<Reply>("""{"page":{"id":"l","page":{"open":2,"areas":[{"key":"a","name":"Shop","tasks":["x"]},{"key":"b","name":"Web","depth":1,"tasks":["y"]}],"next":[{"key":"first","name":"First","tasks":["y"]}],
      "tasks":{"x":{"text":"Fix it","title":"Fix it","place":"Shop","kind":"judge","steps":[{"id":"s","title":"One","done":true},{"id":"t","title":"Two"}]},"y":{"text":"Ask Ann","title":"Ask Ann","place":"Shop: Web","links":[{"name":"SHOP-1","url":"https://x.test"}]}},
      "feed":{"unseen":1,"loose":[{"key":"1","source":"Email","title":"Hello","at":"2026-12-30T09:05:00Z","new":true}],"topics":[{"name":"Prices","summary":"Ann asks","needs":true,"parts":[{"items":[{"key":"2","title":"Prices?","who":"Ann","source":"Slack"}]}]}]}}}}""").page!!.page
    assertEquals(listOf("Shop", "Web"), parts(p, false, "").map { it.name })
    assertEquals(listOf("Web"), parts(p, false, "ann").map { it.name })
    assertEquals("To judge · 1/2 steps", taskMeta(p.tasks["x"]!!, false))
    assertEquals("Shop › Web · SHOP-1", taskMeta(p.tasks["y"]!!, true))
    assertEquals("Ann · Slack", feedMeta(p.feed.topics[0].items))
    assertEquals(0, found(p.feed, "", setOf("2")).topics.size)
    assertEquals(1, found(p.feed, "prices", emptySet()).topics.size)
    assertEquals(0, found(p.feed, "prices", emptySet()).loose.size)
  }

  @Test fun projectsAndTheirLists() {
    val three = listOf(50, 50, 50)
    assertEquals(setOf(0, 1, 2), fitting(three, listOf(2, 0, 1), 10, 60, 170))
    assertEquals(setOf(2), fitting(three, listOf(2, 0, 1), 10, 60, 169))
    assertEquals(setOf(0, 2), fitting(three, listOf(2, 0, 1), 10, 40, 169))
    assertEquals(setOf(0), fitting(listOf(500, 50), listOf(0, 1), 10, 60, 169)) // the one that shows, always
    assertEquals(setOf(0, 2), fitting(listOf(50, 90, 20), listOf(0, 1, 2), 10, 60, 150)) // no room is left unused
    val shop = Space("s", project = Project("Shop", "🛒"))
    assertEquals("🛒 Shop", projectName(shop))
    assertEquals(listOf(shop), openProjects(Home(spaces = listOf(shop, Space("t"), Space("u", project = Project("Old"), closed = 5)))))
    val lists = listOf(ListInfo("a"), ListInfo("b", "Shop"))
    assertEquals("b", listFor(lists, shop)?.id)
    assertEquals("a", listFor(lists, null)?.id)
    assertEquals("a", listFor(lists, Space("v", project = Project("Garden")))?.id)
    assertNull(listFor(lists.drop(1), Space("v", project = Project("Garden"))))
  }

  @Test fun shortTimes() {
    val day = java.time.LocalDate.of(2026, 12, 30)
    val utc = java.time.ZoneId.of("UTC")
    assertEquals("09:05", shortTime("2026-12-30T09:05:00Z", day, utc))
    assertEquals("28 Nov", shortTime("2026-11-28T09:05:00Z", day, utc).replace("lis", "Nov"))
    assertEquals("", shortTime(null, day, utc))
    assertEquals("", shortTime("0001-01-01T00:00:00Z", day, utc))
  }

  @Test fun answersNeedOneForEachQuestion() {
    val input = json.decodeFromString<JsonObject>("""{"questions":[{"question":"Which?","options":[{"label":"A","description":"x"},{"label":"B"}],"multiSelect":true},{"question":"When?","options":[{"label":"Now"}]}]}""")
    val q = questions(input)
    assertNull(answers(q, mapOf(0 to setOf("A")), emptyMap()))
    assertEquals(mapOf("Which?" to "A, B, C", "When?" to "Later"), answers(q, mapOf(0 to setOf("B", "A"), 1 to setOf("Now")), mapOf(0 to "C ", 1 to "Later")))
  }

  @Test fun names() {
    assertEquals("Opus 5.6", modelName("claude-opus-5-6[1m]"))
    assertEquals("Haiku 4.5", modelName("claude-haiku-4-5-20251001"))
    assertEquals("Sonnet 5", modelName("claude-sonnet-5"))
    assertEquals("shop: find_all", toolName("mcp__shop__find_all"))
  }

  @Test fun diffs() {
    val edit = json.decodeFromString<JsonObject>("""{"old_string":"a\nb","new_string":"c"}""")
    assertEquals(listOf(listOf("-a", "-b", "+c")), proposed("Edit", edit))
  }

  @Test fun commandsThatFit() {
    val theirs = listOf(Command("compact"), Command("status", "theirs"), Command("export"), Command("shop:compare"))
    assertEquals(listOf("compact", "shop:compare"), suggestions("/com", theirs).map { it.name })
    assertEquals(listOf("status"), suggestions("/STAT", theirs).map { it.name })
    assertEquals(emptyList<Command>(), suggestions("/export", theirs) + suggestions("/compact now", theirs) + suggestions("a /com", theirs))
    assertEquals("ls -l", shellCommand("! ls -l"))
    assertNull(shellCommand("ls!"))
  }

  @Test fun searches() {
    val row = json.decodeFromString<Row>("""{"n":1,"tool":{"name":"Bash","input":{"command":"go Test ./..."},"text":"ok"}}""")
    assertEquals(listOf(true, true, false), listOf("go test", "OK", "fail").map { row.has(it) })
    assertEquals(listOf(true, false), listOf("cart shop", "cart bank").map { fits(it, "Fix the cart", "/w/shop", null) })
    val spaces = listOf(Space("a", project = Project("A"), tabs = listOf(Tab("t", cwd = "/w/b"))), Space("b", project = Project("B", folder = "/w/b/")), Space("c", project = Project("C", folder = "/w/c"), closed = 5))
    assertEquals(listOf("b", null), listOf("/w/b", "/w/c").map { spaceOf(spaces, it)?.id })
  }

  @Test fun closedOnes() {
    val shop = Project("Shop", folder = "/w/shop", sessions = listOf("moved"))
    val h = Home(
      spaces = listOf(Space("a", project = shop, tabs = listOf(Tab("t", id = "tab"))), Space("b", closed = 5, tabs = listOf(Tab("u", id = "put away", cwd = "/w/shop")))),
      sessions = mapOf("" to listOf(State(key = "r", id = "running"))),
    )
    val earlier = listOf("tab" to "/w/shop", "running" to "/w/shop", "put away" to "/w/shop", "sub" to "/w/shop/web", "beside" to "/w/shop2", "moved" to "/w/else").map { (id, cwd) -> "" to Earlier(id, cwd, "Fix $id") }
    fun ids(p: Project?, q: String = "") = closedSessions(h, earlier, p, q).map { it.second.id }
    assertEquals(listOf("put away", "sub", "moved"), ids(shop))
    assertEquals(listOf("put away", "sub", "beside", "moved"), ids(null))
    assertEquals(listOf("beside"), ids(shop, "beside")) // a search finds the others too
    assertEquals(listOf("a/t"), openSessions(h, "shop").map { it.id })
  }

  @Test fun changesNotCommitted() {
    val a = diffAnswer(json.decodeFromString<JsonObject>("""{"diff":{"stats":{"filesCount":2,"linesAdded":3,"linesRemoved":1},"perFileStats":[{"path":"a.go"},{"path":"b.go","isUntracked":true}],"hunks":[{"path":"a.go","hunks":[{"lines":["+x"]}]}]}}"""))
    assertEquals("2 files, +3 −1\n\n- new: b.go", a.text)
    assertEquals("a.go", a.changes.single().path)
    assertEquals("This folder is not in a git repository.", diffAnswer(json.decodeFromString<JsonObject>("""{"noDiffReason":"no-repository"}""")).text)
  }

  @Test fun usageLimits() {
    val o = json.decodeFromString<Overview>("""{"sessions":[],"limits":{"":[{"key":"session","percent":42.4,"resets":"2026-12-29T14:00:00+01:00"},{"key":"weekly_scoped:Opus","percent":7}]}}""")
    val (a, b) = o.limits!![""]!!
    val now = java.time.Instant.parse("2026-12-29T10:30:00Z")
    assertEquals(listOf("Session (5 h)", "Weekly · Opus"), listOf(a.name, b.name))
    assertEquals(0.5f, a.elapsed(now)!!, 0.001f)
    assertEquals("Resets in 2h 30m", a.resetText(now))
    assertEquals("Has reset since", a.resetText(now.plusSeconds(20_000)))
    assertNull(b.elapsed(now))
    assertEquals(listOf("3d 4h", "5m", "0m"), listOf(4560L, 5L, 0L).map { duration(java.time.Duration.ofMinutes(it)) })
  }

  @Test fun previousPrompts() {
    val rows = listOf(Row(prompt = Prompt(text = "One ")), Row(text = Text("Yes")), Row(shell = Shell("ls")), Row(prompt = Prompt(text = "", images = listOf("x"))))
    assertEquals(listOf("2" to "!ls", "0" to "One"), prompts(rows.mapIndexed { i, r -> Item("$i", r) }))
  }

  @Test fun latestModels() {
    fun m(value: String, id: String = value) = Model(value, id)
    val all = listOf(m("default", "claude-opus-5-6"), m("opus", "claude-opus-5-6"), m("fable", "claude-fable-5-2"), m("haiku", "claude-haiku-5-5"), m("claude-opus-5-5"), m("claude-haiku-4-5-20251001"), m("claude-opus-5"), m("claude-opus-4-8"))
    assertEquals("opus", modelNow(all, "claude-opus-5-6")?.value)
    assertEquals(listOf("opus", "fable", "haiku"), latest(all, modelNow(all, "claude-opus-5-6")).map { it.value })
    assertEquals(listOf("opus", "fable", "haiku", "claude-opus-5"), latest(all, modelNow(all, "claude-opus-5")).map { it.value })
    val odd = listOf(m("default", "x"), m("y"))
    assertEquals(odd, latest(odd, null))
  }

  @Test fun noticesComeOnTheFocusDevice() {
    val all = listOf(Notice("here", session = "1", focus = "me"), Notice("desk", session = "2", focus = "desktop"), Notice("before", session = "3"), Notice("nobody", session = "4"), Notice("vault"), Notice("far", computer = "attic"))
    assertEquals(listOf("here", "before", "vault"), all.filter { Alerts.concerns(it, "me", listOf("2", "3")) }.map { it.id })
    val now = listOf(State(id = "1", focus = "me"), State(id = "2", focus = "desktop"), State(id = "3"))
    assertEquals(listOf("3", "9", "1"), focused(listOf("2", "3", "9"), now, "me"))
  }

  @Test fun lightRows() {
    val r = json.decodeFromString<Row>("""{"n":4,"seq":9,"tool":{"id":"t","name":"Edit","text":"ok"},"cut":{"added":3,"removed":1}}""")
    assertEquals(Cut(0, 3, 1), r.cut)
    assertEquals("""{"do":"row","key":"k","epoch":7,"past":0,"row":4}""", json.encodeToString(Call("row", key = "k", epoch = 7, past = 0, row = 4)))
  }
}
