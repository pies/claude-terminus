# Writes a made-up conversation for screenshots of the app (on GitHub's Mac), and the app's
# state that opens it in a tab. No Claude runs: a stand-in claude only waits.
import json, os, uuid

home = os.path.expanduser("~")
cwd = os.path.join(home, "Projects", "bakery")
os.makedirs(os.path.join(cwd, "src"), exist_ok=True)
open(os.path.join(cwd, "src", "oven.go"), "w").write("package oven\n\nfunc Bake() {}\n")
sid = "11111111-2222-4333-8444-555555555555"
rows, prev = [], None

def add(kind, msg, **extra):
    global prev
    u = str(uuid.uuid4())
    rows.append(dict(type=kind, uuid=u, parentUuid=prev, sessionId=sid, cwd=cwd,
                     timestamp="2026-12-06T10:00:00.000Z", version="2.1.0", isSidechain=False,
                     userType="external", message=msg, **extra))
    prev = u

def text(s):
    add("assistant", dict(role="assistant", id="m%d" % len(rows), type="message", model="claude-opus-5-5",
                          content=[dict(type="text", text=s)], usage=dict(input_tokens=1, output_tokens=1)))

def tool(name, inp, res, **extra):
    i = "toolu_%d" % len(rows)
    add("assistant", dict(role="assistant", id="m%d" % len(rows), type="message", model="claude-opus-5-5",
                          content=[dict(type="tool_use", id=i, name=name, input=inp)], usage=dict(input_tokens=1, output_tokens=1)))
    add("user", dict(role="user", content=[dict(type="tool_result", tool_use_id=i, content=res)]), **extra)

add("user", dict(role="user", content="Why does the oven never stop baking?"))
text("I'll look at the oven code first.")
tool("Bash", dict(command="go test ./...", description="Run the tests"), "--- FAIL: TestStop (0.00s)\n    oven_test.go:9: still baking\nFAIL")
tool("Edit", dict(file_path=cwd + "/src/oven.go", old_string="func Bake() {}", new_string="func Bake() { stop() }"), "ok",
     toolUseResult=dict(filePath=cwd + "/src/oven.go", structuredPatch=[dict(oldStart=3, oldLines=1, newStart=3, newLines=1,
                                                                                lines=["-func Bake() {}", "+func Bake() { stop() }"])]))
text("""## Found it

`Bake` in src/oven.go never called **stop**, so the timer ran on. Now it does, and the tests pass.

| Test | Before | After |
|---|---|---|
| TestBake | ok | ok |
| TestStop | FAIL | ok |

To check it on your machine, run `! go test ./...` — a click puts it into the prompt.

```go
func Bake() { stop() }
```""")
d = os.path.join(home, ".claude", "projects", cwd.replace("/", "-").replace(".", "-"))
os.makedirs(d, exist_ok=True)
open(os.path.join(d, sid + ".jsonl"), "w").write("".join(json.dumps(r) + "\n" for r in rows))
state = os.path.join(home, ".local", "state", "claude-terminus")
os.makedirs(state, exist_ok=True)
json.dump({"checked": True, "imported": True, "windows": [{"id": "a", "width": 1100, "height": 760, "layout": {
    "tabs": [{"id": sid, "cwd": cwd, "model": "opus", "mode": "default", "title": "Oven never stops", "color": "orange"}],
    "selected": 0, "active": True}}]}, open(os.path.join(state, "state.json"), "w"))
