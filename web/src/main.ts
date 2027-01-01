// The page a phone opens: who the person is, which computer is theirs, and the line to it. The screen itself is
// ui/webchat's wasm, the line ui/webline's, and ui/hub/road.js carries one over the other.
import { open } from "./boot.js";
import { forget, fromBase64url, Line, ownKey, pin, pinned, toBase64url } from "./line.js";
import { road } from "./road.js";

/** It was sent to sign in, and is not sent again by itself: who comes back signed out sees why. */
const SENT = "intra-sent";
/** The person wants to choose the computer, also when there is one alone. */
const CHOOSES = "intra-chooses";
const LOOK_AGAIN_MS = 5000;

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
  const to = kept ?? (await chosen(config));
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
    if (anew && kept) {
      await pin(anew);
      return location.reload();
    }
    go = () => location.assign(`${config.accounts}/`);
    show("account");
  };

  /** What the accounts service said of this phone's key as it gave the last token: with it the computer lets it in. */
  let grant = "";
  const token = async () => {
    const answer = await ask(`${config.accounts}/v1/sessions/${to.session}/join`, {
      method: "POST",
      body: JSON.stringify({ public_key: toBase64url(key.publicKey) }),
    });
    if (answer.status === 401 || answer.status === 404) {
      stopped = true;
      line.close();
      if (answer.status === 401) signIn(config);
      else await moved();
    }
    if (!answer.ok) throw new Error(`the accounts service answered ${answer.status}`);
    const said: { token: string; grant: string } = await answer.json();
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

  const changed = (now: string, why: string) => {
    if (stopped) return;
    const state = now === "lost" ? (served ? "service" : "offline") : now;
    later = undefined;
    clearTimeout(telling);
    if (state === "up") {
      carry?.up();
      // Pinned only now that it showed it holds the key.
      void pin(to);
      for (const it of [SENT, CHOOSES]) sessionStorage.removeItem(it);
      leaves = another;
      over = true;
      return show(null);
    }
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
    if (!document.hidden) line.wake();
    tell();
  };
  at("again").onclick = () => line.wake();
  document.addEventListener("visibilitychange", looked);
  for (const it of ["online", "pageshow"]) addEventListener(it, looked);

  const app = await open((deliver: (id: string, kind: number, text: string) => void) => {
    carry = road(line, deliver);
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
