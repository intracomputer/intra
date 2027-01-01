/** The three things a person does: sign in, approve a device, look after devices and passkeys. */
import { listDevices } from "./api";
import { authFor } from "./auth";
import type { Env } from "./env";
import { refuse } from "./http";
import { SCRIPT, style } from "./static";
// Our name, and the look the phone's page shares (`npm run look`).
import { BRAND, SCENE, SIGN_INS } from "./look.gen";

const icon = (box: string, paths: string) =>
  `<svg viewBox="${box}" aria-hidden="true">${paths}</svg>`;
const PASSKEY = icon(
  "0 0 24 24",
  '<path d="M15.500 2a6.500 6.500 0 0 0-6.200 8.500L2.300 17.500a1 1 0 0 0-.3.700V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1.500h1.500a1 1 0 0 0 1-1V17H11a1 1 0 0 0 .7-.3l1.800-1.800A6.500 6.500 0 1 0 15.500 2zm1.500 6.500a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3z"/>',
);

const escape = (text: string) => text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

const html = (title: string, content: string, scripts = "") =>
  new Response(
    `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#ffc6b3" media="(prefers-color-scheme: dark)">
<meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)">
<title>${title} · Intra</title>
<link rel="stylesheet" href="/app.css">
${scripts}<script src="/app.js" defer></script>
${content}
</html>
`,
    { headers: { "Content-Type": "text/html; charset=utf-8" } },
  );

/** What is said and what there is to press, in front of our field (web/src/gate.css, web/src/scene.ts). */
const gate = (title: string, says: string, does = '<div class="does"></div>', shut = false) =>
  html(
    title,
    `<main class="gate"${shut ? " data-shut" : ""}>
<div class="brand">${BRAND}</div>
<div class="says">
<h1>${title}</h1>
${says}
<p id="message" role="alert"></p>
</div>
${does}
</main>`,
    '<script src="/scene.js" defer></script>\n',
  );

/** `used`: what the computer said in the code its person scanned that it is signed in with. It only sorts the buttons. */
const signIn = (env: Env, back: string, used: string | null) => {
  const ways: Record<string, string | undefined> = {
    github: env.GITHUB_CLIENT_ID,
    google: env.GOOGLE_CLIENT_ID,
  };
  const all = SIGN_INS.filter((it) => ways[it.id]);
  const known = all.find((it) => it.id === used);
  all.sort((a, b) => Number(b.id === used) - Number(a.id === used));
  return gate(
    "Sign in to Intra",
    back === "/web"
      ? `<p>${known ? `Intra on your computer uses ${known.name}.` : "Use the same account as Intra on your computer."}</p>`
      : "",
    `<div class="does" data-back="${escape(back)}">
${all.map((it) => `<button data-provider="${it.id}" data-name="${it.name}">${icon(it.box, it.paths)}Continue with ${it.name}</button>`).join("\n")}
<button class="quiet" data-do="passkey-sign-in">${PASSKEY}Use a passkey</button>
</div>`,
  );
};

const approve = (code: string, status: string, email: string) => {
  if (status !== "pending")
    return gate("This code was already used", "<p>Start again on the device.</p>", undefined, true);
  return gate(
    "Approve this device?",
    `<p>Check that it shows this code:</p>
<p class="code">${[...escape(code)].map((one) => `<span>${one}</span>`).join("")}</p>
<p>This adds a computer to your account, ${escape(email)}. Your phone can then open it. <b>If somebody sent you this link, deny it.</b></p>`,
    `<div class="does" data-code="${escape(code)}">
<button data-do="approve">Approve</button>
<button class="quiet" data-do="deny">Deny</button>
</div>`,
  );
};

const enterCode = (wrong: boolean) =>
  gate(
    "Approve a device",
    wrong
      ? "<p>That code is wrong or has expired. Check it on your device.</p>"
      : "<p>Type the code your device shows.</p>",
    `<form class="does" method="get" action="/device">
<input id="user_code" name="user_code" aria-label="Code shown on your device" placeholder="Code" required autofocus autocomplete="off" autocapitalize="characters" spellcheck="false">
<button>Continue</button>
</form>`,
  );

const CODE = /^[A-Za-z0-9-]{1,16}$/;
/** Where a sign-in may lead: one of these pages, and to a device's with its code alone. */
export const isBack = (to: unknown) =>
  typeof to === "string" &&
  (["/", "/web", "/device"].includes(to) ||
    (to.startsWith("/device?user_code=") && CODE.test(to.slice("/device?user_code=".length))));

const day = (ms: number | string | Date) => new Date(ms).toISOString().slice(0, 10);

export async function page(request: Request, env: Env, path: string): Promise<Response> {
  const files: Record<string, () => [text: string, type: string]> = {
    "/app.js": () => [SCRIPT, "text/javascript"],
    "/scene.js": () => [SCENE, "text/javascript"],
    "/app.css": () => [style(env.WEB_URL), "text/css"],
  };
  if (Object.hasOwn(files, path)) {
    const [text, type] = files[path]!();
    return new Response(text, {
      headers: { "Content-Type": `${type}; charset=utf-8`, "Cache-Control": "max-age=300" },
    });
  }
  if (path !== "/" && path !== "/device" && path !== "/web") return refuse(404, "not_found");

  const auth = authFor(env);
  const url = new URL(request.url);
  const session = await auth.api.getSession({ headers: request.headers });
  if (!session) {
    const code = path === "/device" ? (url.searchParams.get("user_code") ?? "") : "";
    return signIn(
      env,
      CODE.test(code) ? `${path}?user_code=${code}` : path,
      path === "/web" ? url.searchParams.get("with") : null,
    );
  }
  // The phone's page sends its person here to sign in, and gets them back: to that one address, whatever was asked.
  if (path === "/web")
    return new Response(null, { status: 302, headers: { Location: `${env.WEB_URL}/` } });

  if (path === "/device") {
    const code = url.searchParams.get("user_code");
    if (!code) return enterCode(false);
    // Through the handler, not auth.api: the limit on tries holds there. Looking also claims the code for this account.
    const headers = new Headers(request.headers);
    const found = await auth.handler(
      new Request(`${env.BASE_URL}/api/auth/device?user_code=${encodeURIComponent(code)}`, {
        headers,
      }),
    );
    if (found.status === 429)
      return gate("Too many tries", "<p>Wait a few minutes, then try again.</p>", undefined, true);
    if (!found.ok) return enterCode(true);
    const { status } = (await found.json()) as { status: string };
    return approve(code.toUpperCase(), status, session.user.email);
  }

  const devices = await listDevices(env, session.user.id);
  const passkeys = await auth.api.listPasskeys({ headers: request.headers });
  const item = (name: string, since: string, action: string, id: string) =>
    `<li><span>${escape(name)}<small>added ${since}</small></span><button data-do="${action}" data-id="${escape(id)}">Remove</button></li>`;
  return html(
    "Your devices",
    `<main class="list">
<div class="brand">${BRAND}</div>
<h1>Your devices</h1>
<p>Signed in as ${escape(session.user.email)}.</p>
<ul>${devices.map((d) => item(d.name, day(d.createdAt), "remove-device", d.id)).join("") || "<li>No devices yet.</li>"}</ul>
<p class="note">A removed device can no longer sign in. A connection it already has may last up to 15 minutes.</p>
<p class="note"><b>Lost your phone?</b> Remove it in Intra on your computer, under Settings, then Phone. If you can’t get to the computer, remove it above: no phone reaches it until you sign it in again. Then sign out everywhere here, end that phone’s sessions at GitHub and Google, and remove any passkey you don’t know. Otherwise it can sign in again.</p>
<div class="row"><a class="button" href="/device">Approve a device</a></div>
<h2>Passkeys</h2>
<ul>${passkeys.map((k) => item(k.name || "Passkey", day(k.createdAt), "remove-passkey", k.id)).join("") || "<li>No passkeys yet.</li>"}</ul>
<div class="row"><button data-do="passkey-add">Add a passkey</button><button data-do="sign-out">Sign out</button><button data-do="sign-out-everywhere">Sign out everywhere</button></div>
<p id="message" role="alert"></p>
</main>`,
  );
}
