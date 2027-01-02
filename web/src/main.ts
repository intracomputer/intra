// The page a phone opens: who the person is, which computer is theirs, and the lines to it and to their others. The screen itself is
// ui/webchat's wasm, the line ui/webline's, and ui/hub/road.js carries one over the other.
import { open } from "./boot.js";
import { forget, fromBase64url, Line, ownKey, pin, pinned, toBase64url } from "./line.js";
import { road } from "./road.js";

/** It was sent to sign in, and is not sent again by itself: who comes back signed out sees why. */
const SENT = "intra-sent";
/** The person wants to choose the computer, also when there is one alone. */
const CHOOSES = "intra-chooses";
/** The computer this load opens on, in place of the one picked, which is off. */
const INSTEAD = "intra-instead";
const LOOK_AGAIN_MS = 5000;
/** How often the account is asked which computers it has: one just signed in shows within this. */
const LOOK_OTHERS_MS = 60_000;

/** Every state that is not the chats: a title, what to do (in steps, if there are any), and at most one thing to press. */
const SAYS = {
  none: [
    "Connect your computer",
    [
      "Open Intra on your computer",
      "Go to Settings, then Phone",
      "Turn on “Use Intra from anywhere” and sign in with this account",
    ],
  ],
  signin: ["Sign in", "Use the same account as Intra on your computer.", "Sign in"],
  pick: ["Choose a computer", ""],
  full: [
    "Too many phones",
    "Your computer has as many phones as it takes. Remove one there, in Settings, then Phone.",
    "Try again",
  ],
  refused: [
    "This phone couldn't get in",
    "Check that the time is right on your computer, then try again.",
    "Try again",
  ],
  account: [
    "Computer not found",
    "This account no longer has this computer. Check Settings, then Phone, on the computer, or sign in with the account it uses.",
    "Change account",
  ],
  connecting: ["Connecting…", ""],
  offline: ["No connection", "Check your internet. This connects by itself.", "Try again"],
  service: [
    "Intra's servers don't answer",
    "This connects by itself once they do. If it lasts, try another network: some block Intra.",
    "Try again",
  ],
  away: [
    "Can't reach your computer",
    "Check that it's awake, with Intra open and “Use Intra from anywhere” on in Settings, then Phone. This connects by itself.",
  ],
  silent: ["Your computer doesn't answer", "If you set Intra up again there, choose it again."],
  spent: [
    "Limit reached for today",
    "Your phone and computer sent each other as much as they can in a day.",
    "Try again",
  ],
  removed: ["Removed on your computer", "Sign in again to use it.", "Sign in"],
  elsewhere: ["Open somewhere else", "The chats are open in another tab.", "Use here"],
  failed: [
    "Couldn't start",
    "Reload the page. If that doesn't help, update your browser.",
    "Reload",
  ],
  paired: [
    "Your computer",
    "You can remove this phone there, in Settings, then Phone.",
    "Back to chats",
  ],
} as const;

/** What the thin line over the chats says while they can't be reached. */
const OVER: Partial<Record<keyof typeof SAYS, string>> = {
  connecting: "Connecting again…",
  offline: "No connection. Check your internet.",
  service: "Can't reach Intra's servers.",
  away: "Can't reach your computer. Is Intra open?",
};

/** A line that is only made again says nothing: whoever comes back to the page has it before they could read that. */
const SAID_AFTER_MS = 4000;

/** Where there is somebody to open for, the flower behind the words is open. */
const OPEN = new Set(["signin", "pick", "account", "elsewhere", "paired"]);

const at = (id: string) => document.getElementById(id)!;
let go = () => {};
/** What the quiet button under the others does, where there is something to do: leave this computer, or this account. */
let leaves: { says: string; go: () => void } | undefined;
let drawn = 0;

/** What stands behind the words comes with the first of them that stay a while. */
function draw(after: number) {
  drawn ||= window.setTimeout(async () => {
    const { scene } = await import("./scene.js");
    scene(at("gate"), () => OPEN.has(document.documentElement.dataset.state!));
  }, after);
}

/** When the relay's next day begins, by this phone's clock. */
const tomorrow = () => {
  const time = new Date((Math.floor(Date.now() / 86_400_000) + 1) * 86_400_000);
  return `They can connect again at ${time.toLocaleTimeString([], { timeStyle: "short" })}.`;
};

/** Puts `state` in front of the chats, or takes it all away. `over`: the chats stay, with a line above them. */
function show(state: keyof typeof SAYS | null, over = false) {
  const banner = over && state !== null && OVER[state] !== undefined;
  at("banner").hidden = !banner;
  at("said").textContent = banner ? OVER[state!]! : "";
  at("again").hidden = state !== "offline" && state !== "service";
  at("gate").hidden = state === null || banner;
  document.documentElement.dataset.state = state ?? "up";
  if (state === null || banner) return;
  const [title, words, press] = SAYS[state] as readonly [string, string | string[], string?];
  at("title").textContent = title;
  const steps = typeof words !== "string";
  at("words").textContent = steps ? "" : state === "spent" ? `${words} ${tomorrow()}` : words;
  at("words").hidden = steps || !words;
  at("steps").hidden = !steps;
  at("steps").replaceChildren(
    ...(steps ? words : []).map((step) => {
      const line = document.createElement("li");
      line.textContent = step;
      return line;
    }),
  );
  at("get").hidden = state !== "none";
  at("go").hidden = !press;
  at("go").textContent = press ?? "";
  at("picks").hidden = state !== "pick";
  at("leave").hidden = !leaves || state === "connecting" || state === "removed";
  at("leave").textContent = leaves?.says ?? "";
  draw(state === "connecting" ? 600 : 0);
}

/** What the computer lists this browser as. */
function ownName() {
  const agent = navigator.userAgent;
  const found = (names: Record<string, RegExp>) =>
    Object.entries(names).find(([, it]) => it.test(agent))?.[0];
  const browser = found({
    Edge: /Edg/,
    Firefox: /Firefox|FxiOS/,
    "Samsung Internet": /SamsungBrowser/,
    Opera: /OPR/,
    Chrome: /Chrome|CriOS/,
    Safari: /Safari/,
  });
  const system = found({
    iPhone: /iPhone/,
    iPad: /iPad/,
    Android: /Android/,
    Mac: /Macintosh/,
    Windows: /Windows/,
    Linux: /Linux/,
  });
  return `${browser ?? "A browser"}${system ? ` on ${system}` : ""}`;
}

/** Whether the accounts service answered the last time it was asked, whatever it said: then there is a network. */
let served = false;
async function ask(url: string, init: RequestInit) {
  served = false;
  const answer = await fetch(url, {
    credentials: "include",
    signal: AbortSignal.timeout(10_000),
    ...init,
  });
  served = true;
  return answer;
}

type Config = { accounts: string; relay: string };
type Computer = { session: string; hub: Uint8Array; name: string };

/** The computers of who is signed in here, or null when nobody is. */
async function computers({ accounts }: Config): Promise<Computer[] | null> {
  const answer = await ask(`${accounts}/v1/computers`, {});
  if (answer.status === 401) return null;
  if (!answer.ok) throw new Error(`the accounts service answered ${answer.status}`);
  const found: { computers: { session: string; name: string; key: string }[] } =
    await answer.json();
  return found.computers.map((it) => ({ ...it, hub: fromBase64url(it.key) }));
}

/** A relay token for `session`, and what the computer lets this browser in by; or the status that said no. */
async function admission(
  { accounts }: Config,
  session: string,
  key: Uint8Array,
): Promise<{ token: string; grant: string } | number> {
  const answer = await ask(`${accounts}/v1/sessions/${session}/join`, {
    method: "POST",
    body: JSON.stringify({ public_key: toBase64url(key) }),
  });
  if (answer.status === 401 || answer.status === 404) return answer.status;
  if (!answer.ok) throw new Error(`the accounts service answered ${answer.status}`);
  return answer.json();
}

/**
 * The account's other computers, each reached by a line of its own, so that their chats stand in the one list beside those of
 * `here`. A computer is known by its key, as the hubs know each other. `changed` hears each state of each line.
 */
function elsewhere(
  config: Config,
  key: Awaited<ReturnType<typeof ownKey>>,
  here: { hub: Uint8Array },
  on: () => boolean,
  changed: () => void,
) {
  const mine = toBase64url(here.hub);
  const lines = new Map<string, Computer & { line: Line }>();
  let listed: Computer[] | undefined;
  let looked = 0;

  const open = (it: Computer) => {
    let grant = "";
    const line: Line = new Line({
      relay: config.relay,
      session: it.session,
      hub: it.hub,
      key,
      name: ownName(),
      grant: () => grant,
      token: async () => {
        const said = await admission(config, it.session, key.publicKey);
        // Signed out, or no longer there: this computer's own line says the one, the next look finds the other.
        if (typeof said === "number") {
          line.close();
          throw new Error(`the accounts service answered ${said}`);
        }
        grant = said.grant;
        return said.token;
      },
      changed: changed as () => void,
    });
    return line;
  };

  const look = async () => {
    if (Date.now() - looked < LOOK_OTHERS_MS) return;
    looked = Date.now();
    const all = await computers(config).catch(() => undefined);
    if (!all) return;
    listed = all;
    const there = new Map(all.map((it) => [toBase64url(it.hub), it]));
    there.delete(mine);
    for (const [id, was] of lines)
      if (there.get(id)?.session !== was.session) {
        was.line.close();
        lines.delete(id);
      }
    for (const [id, it] of there) if (!lines.has(id)) lines.set(id, { ...it, line: open(it) });
  };

  return {
    line: (id: string) => lines.get(id)?.line,
    /** What `computers.list` answers, as the computer's own hub would. */
    async list() {
      await look();
      if (!listed) throw new Error("the accounts service did not answer");
      // One just reached for is waited for a moment: the screen asks again only after a while.
      for (
        let n = 0;
        n < 12 && [...lines.values()].some((it) => it.line.state === "connecting");
        n++
      )
        await new Promise((done) => setTimeout(done, 250));
      const name = listed.find((it) => toBase64url(it.hub) === mine)?.name ?? "";
      const others = [...lines].map(([id, it]) => ({
        id,
        name: it.name,
        on: it.line.state === "up",
        here: false,
      }));
      return { computers: [{ id: mine, name, on: on(), here: true }, ...others] };
    },
    /** One that is there now. */
    up: () => [...lines.values()].find((it) => it.line.state === "up"),
    wake: () => lines.forEach((it) => it.line.wake()),
  };
}

/** To where a person signs in: once by itself, then when they press. */
function signIn({ accounts }: Config) {
  // The code on the computer's screen says which of the ways in it uses (`#google`): that one is offered first.
  const used = /^#(github|google)$/.exec(location.hash)?.[1];
  go = () => location.assign(`${accounts}/web${used ? `?with=${used}` : ""}`);
  if (sessionStorage.getItem(SENT)) return show("signin");
  sessionStorage.setItem(SENT, "1");
  go();
}

const another = {
  says: "Choose another computer",
  go: async () => {
    await forget();
    sessionStorage.setItem(CHOOSES, "1");
    location.reload();
  },
};

/** The computer to reach: the only one there is, or the one the person presses. It waits for one to be there. */
async function chosen(config: Config): Promise<Computer | undefined> {
  const change = { says: "Change account", go: () => location.assign(`${config.accounts}/`) };
  let missed = 0;
  let again = () => {};
  const rest = () => new Promise<void>((done) => setTimeout((again = done), LOOK_AGAIN_MS));
  for (; ; await rest()) {
    if (document.hidden) continue;
    const all = await computers(config).catch(() => undefined);
    if (all === null) return void signIn(config);
    // No network, or no answer: it looks again.
    if (!all) {
      go = () => {
        missed = 0;
        show("connecting");
        again();
      };
      show(missed++ ? (served ? "service" : "offline") : "connecting");
      continue;
    }
    missed = 0;
    leaves = change;
    if (!all.length) {
      show("none");
      continue;
    }
    if (all.length === 1 && !sessionStorage.getItem(CHOOSES)) return all[0]!;
    const picked = await new Promise<Computer>((done) => {
      at("picks").replaceChildren(
        ...all.map((it) => {
          const one = document.createElement("button");
          one.type = "button";
          one.textContent = it.name;
          one.onclick = () => done(it);
          return one;
        }),
      );
      show("pick");
    });
    leaves = another;
    return picked;
  }
}

async function start() {
  const config: Config = await (await fetch("config.json")).json();
  at("go").onclick = () => go();
  at("leave").onclick = () => leaves?.go();
  const kept: { session: string; hub: Uint8Array } | undefined = await pinned();
  if (kept) leaves = another;
  const instead = sessionStorage.getItem(INSTEAD);
  sessionStorage.removeItem(INSTEAD);
  const other: { session: string; hub: string } | null = instead ? JSON.parse(instead) : null;
  const to = other
    ? { session: other.session, hub: fromBase64url(other.hub) }
    : (kept ?? (await chosen(config)));
  if (!to) return;

  const key = await ownKey();
  /** The chats were reached: a break from here on leaves them on screen. A pinned computer's page shows them from the start. */
  let over = !!kept;
  /** The token was refused, which no retry mends. */
  let stopped = false;
  let carry: ReturnType<typeof road> | undefined;

  /** The computer signed in anew, and is there by another session: the same key, so the same computer. */
  const moved = async () => {
    const all = await computers(config).catch(() => null);
    const anew = all?.find((it) => it.hub.join() === to.hub.join() && it.session !== to.session);
    if (anew && kept && !other) {
      await pin(anew);
      return location.reload();
    }
    go = () => location.assign(`${config.accounts}/`);
    show("account");
  };

  /** What the accounts service said of this phone's key as it gave the last token: with it the computer lets it in. */
  let grant = "";
  const token = async () => {
    const said = await admission(config, to.session, key.publicKey);
    if (typeof said === "number") {
      stopped = true;
      line.close();
      if (said === 401) signIn(config);
      else await moved();
      throw new Error(`the accounts service answered ${said}`);
    }
    grant = said.grant;
    return said.token;
  };

  /** What the banner is about to say, once it has been so for a while that somebody looked. */
  let later: keyof typeof SAYS | undefined;
  let telling = 0;
  const tell = () => {
    clearTimeout(telling);
    if (later && !document.hidden)
      telling = window.setTimeout(() => later && show(later, true), SAID_AFTER_MS);
  };

  /** This computer was reached since the page was opened. */
  let reached = false;
  /**
   * The computer the page was to open on is off and was never reached, and another is there: this load opens on that one. The
   * pick stays, as what the person arranged is kept there.
   */
  const moveOn = () => {
    const there = others.up();
    if (reached || !there || (line.state !== "away" && line.state !== "silent")) return;
    reached = true;
    const { session, hub } = there;
    sessionStorage.setItem(INSTEAD, JSON.stringify({ session, hub: toBase64url(hub) }));
    location.reload();
  };

  const changed = (now: string, why: string) => {
    if (stopped) return;
    const state = now === "lost" ? (served ? "service" : "offline") : now;
    later = undefined;
    clearTimeout(telling);
    if (state === "up") {
      reached = true;
      carry?.up();
      // Pinned only now that it showed it holds the key.
      if (!other) void pin(to);
      for (const it of [SENT, CHOOSES]) sessionStorage.removeItem(it);
      leaves = another;
      over = true;
      return show(null);
    }
    moveOn();
    // It goes on by itself; what the computer didn't answer stands until it does.
    if (state === "connecting" && document.documentElement.dataset.state === "silent") return;
    go = () => line.wake();
    if (
      state === "connecting" ||
      state === "offline" ||
      state === "service" ||
      state === "away" ||
      state === "silent"
    ) {
      if (!over || !OVER[state] || !at("banner").hidden) return show(state, over);
      later = state;
      return tell();
    }
    if (state === "closed") return;
    go = () => location.reload();
    if (state === "spent") return show("spent");
    if (why.includes("removed")) {
      // The computer knows this sign-in, and wants another.
      go = async () => {
        await fetch(`${config.accounts}/v1/sign-out`, { method: "POST", credentials: "include" });
        location.assign(`${config.accounts}/web`);
      };
      return show("removed");
    }
    if (state === "refused") return show(why.includes("too many phones") ? "full" : "refused");
    show("elsewhere");
  };

  const others = elsewhere(
    config,
    key,
    to,
    () => line.state === "up",
    () => moveOn(),
  );
  if (over) {
    show(null);
    later = "connecting";
    tell();
  } else show("connecting");
  const line = new Line({
    relay: config.relay,
    session: to.session,
    hub: to.hub,
    key,
    token,
    name: ownName(),
    grant: () => grant,
    changed: changed as () => void,
  });

  const looked = () => {
    if (!document.hidden) {
      line.wake();
      others.wake();
    }
    tell();
  };
  at("again").onclick = () => line.wake();
  document.addEventListener("visibilitychange", looked);
  for (const it of ["online", "pageshow"]) addEventListener(it, looked);

  const app = await open((deliver: (id: string, kind: number, text: string) => void) => {
    carry = road(line, deliver, others);
    if (line.state === "up") carry.up();
    return carry;
  });
  (app as { onSettings?: () => void }).onSettings = () => {
    go = () => show(null);
    show("paired");
  };
}

start().catch((error) => {
  console.error(error);
  go = () => location.reload();
  show("failed");
});
