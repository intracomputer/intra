"""web-screen-hub.py <repo> <out.json>: the made-up hub of the web screen. It is story code/97-chat-done's own, with one more
thread beside its one, long enough to scroll, so that a press in the sidebar has somewhere to go."""

import json
import sys

repo, out = sys.argv[1:3]
with open(f"{repo}/plugins/code/house/stories/97-chat-done.json") as file:
    hub = json.load(file)["given"]["hub"]

first = hub["threads.list"]["events"][0]["data"]["threads"][0]
second = dict(first, id="t2", title="Rate limit the login route", model="sonnet", updatedAt="2026-12-15T09:00:00.000Z",
              createdAt="2026-12-15T09:00:00.000Z", latestRunId="r9")
hub["threads.list"]["events"][0]["data"]["threads"].append(second)


def row(n, kind, text):
    at = f"2026-12-15T09:00:{n:02}.000Z"
    return {"id": f"y{n}", "threadId": "t2", "runId": "r9", "ordinal": n, "kind": kind, "status": "completed",
            "title": None, "text": text, "streaming": False, "createdAt": at, "updatedAt": at}


steps = "\n\n".join(
    f"## Step {n}\n\nCount failed attempts for each address in a window of {n} minutes, and answer `429` once the count "
    "is over the limit. Keep the counter beside the session store, so a restart does not forget it."
    for n in range(1, 9))
rows = [row(0, "user_message", "Rate limit the login route."), row(1, "assistant_message", steps)]
hub["threads.follow"] = {
    "cases": [{"args": {"threadId": "t2"}, "answer": {"events": [
        {"event": "snapshot", "data": {"sequence": 1, "thread": second, "rows": rows}}]}}],
    "default": hub["threads.follow"],
}
with open(out, "w") as file:
    json.dump(hub, file)
