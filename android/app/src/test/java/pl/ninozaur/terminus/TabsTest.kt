package pl.ninozaur.terminus

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TabsTest {
  private val space = json.parseToJsonElement("""{"id":"s","seq":4,"new":{"x":1},"tabs":[{"key":"a","cwd":"/a","draft":"d"},{"key":"b","cwd":"/a","group":"g"},{"key":"c","cwd":"/a","group":"g"},{"key":"d","cwd":"/a"}],"groups":[{"id":"g","color":"blue","folded":true}]}""") as JsonObject
  private fun said(s: JsonObject) = json.decodeFromJsonElement<Space>(s).tabs.orEmpty().joinToString(" ") { it.key + it.group?.let { g -> ":$g" }.orEmpty() }

  @Test fun aTabBesideAnother() {
    assertEquals("a b:g c:g d n", said(withTab(space, Tab(key = "n"))))
    assertEquals("a b:g c:g n:g d", said(withTab(space, Tab(key = "n"), "b", "h")))
    val new = withTab(space, Tab(key = "n"), "a", "h")
    assertEquals("a:h n:h b:g c:g d", said(new))
    assertEquals(listOf(TabGroup("g", "blue", true), TabGroup("h", "green")), json.decodeFromJsonElement<Space>(new).groups)
    assertTrue("$new", new.toString().contains(""""draft":"d"""") && new["new"] == space["new"] && new["seq"] == space["seq"])
  }

  @Test fun aTabGoes() {
    assertEquals("a c:g d", said(withoutTab(space, "b")))
    assertEquals("a n:g c:g d", said(withoutTab(space, "b", Tab(key = "n"))))
    assertEquals(0, json.decodeFromJsonElement<Space>(withoutTab(withoutTab(space, "b"), "c")).groups!!.size)
  }

  @Test fun theMainTab() {
    val tabs = listOf(Tab(key = "a", id = "1"), Tab(key = "b", group = "g", id = "2"), Tab(key = "c", group = "g", id = "3"))
    assertEquals(listOf(null, null, "b"), tabs.map { mainTab(tabs, it)?.key })
  }

  @Test fun sideSessionTold() {
    val s = withTab(space, Tab(key = "n", side = Side("a", "id", question = "why")))
    assertEquals(Side("a", "id", true, "why"), json.decodeFromJsonElement<Space>(changedTab(s, "n", ::told)).tabs!!.last().side)
  }

  @Test fun aSideSessionFollowsItsMainOne() {
    val s = withoutTab(withTab(space, Tab(key = "n", side = Side("a", "id"))), "a", Tab(key = "new"))
    assertEquals("new", json.decodeFromJsonElement<Space>(s).tabs!!.last().side!!.of)
  }

  @Test fun aSideSessionsOwnPart() {
    fun item(id: String, side: SideNote? = null) = Item(id, Row(prompt = Prompt(text = id, side = side)))
    val all = listOf(item("1"), item("2"))
    fun said(items: List<Item>, s: Side?, main: Boolean = false) = sideItems(items, s, main).let { (i, cut) -> i.joinToString(" ") { it.id.removePrefix("side/") } + if (cut) " cut" else "" }
    assertEquals("1 2", said(all, null))
    assertEquals(" cut", said(all, Side("a")))
    assertEquals("question answer cut", said(all, Side("a", question = "why")))
    assertEquals("1 2", said(all, Side("a", told = true))) // where it starts isn't here yet
    val told = all + item("3", SideNote()) + item("4")
    assertEquals("3 4 cut", said(told, Side("a", told = true)))
    assertEquals("1 2 3 4", said(told, Side("a", told = true), true))
  }

  @Test fun groupsInTheList() {
    val e = listOf("a" to null, "b" to "g", "c" to "g", "d" to "h").map { (k, g) -> Entry(k, "", Tab(key = k, group = g), if (k == "x") State(busy = true) else null) }
    fun said(l: List<Line>) = l.joinToString(" ") { it.entry.id + (if (it.under) "-" else "") + (it.group?.let { g -> ":$g+${l.size.coerceAtMost(it.more)}" } ?: "") }
    assertEquals("a b:g+1 c- d", said(lines(e) { false }))
    assertEquals("a b:g+1 d", said(lines(e) { true }))
    val busy = e.map { if (it.id == "c") it.copy(state = State(state = "working", busy = true)) else it }
    assertEquals("a b:g+1 c- d", said(lines(busy) { true }))
  }

  @Test fun small() {
    assertEquals("/Users/me/Work/shop", folderThere("/home/me/Work/shop", "/home/me", "/Users/me"))
    assertEquals("/srv/shop", folderThere("/srv/shop", "/home/me", "/Users/me"))
    assertEquals("/home/meg", folderThere("/home/meg", "/home/me", "/Users/me"))
    assertTrue(childFolder("/w/shop/.claude/worktrees/child-12ab34/api"))
    assertFalse(childFolder("/w/shop/.claude/worktrees/other"))
    assertEquals("fix · 2 commits to merge, and uncommitted changes", treeText(Tree(branch = "fix", ahead = 2, dirty = true)))
    assertEquals("fix · nothing to merge", treeText(Tree(branch = "fix")))
    assertTrue(suggestions("/re", emptyList()).map { it.name }.containsAll(listOf("rename", "rewind", "resume")))
  }
}
