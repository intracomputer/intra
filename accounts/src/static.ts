/** The script and the look of the pages. No framework. */
import { GATE } from "./look.gen";

export const SCRIPT = `
const message = (text) => (document.getElementById("message").textContent = text);

/** Answered: the page says so, and there is nothing left to press. */
function done(button, title, words, shut) {
  const page = button.closest(".gate");
  page.toggleAttribute("data-shut", shut);
  page.querySelector("h1").textContent = title;
  for (const old of page.querySelectorAll(".says p:not(#message)")) old.remove();
  button.parentElement.replaceChildren();
  message(words);
}

async function call(path, method, data) {
  const answer = await fetch(path, {
    method: method || "GET",
    headers: data ? { "Content-Type": "application/json" } : {},
    body: data ? JSON.stringify(data) : undefined,
  });
  if (answer.status === 429) throw new Error("Too many tries. Wait a minute.");
  const out = await answer.json().catch(() => ({}));
  if (out.error === "too_many_passkeys") throw new Error("You have as many passkeys as you can. Remove one first.");
  if (!answer.ok) throw Object.assign(new Error("That did not work. Try again."), { code: out.code });
  return out;
}
const auth = (path, data) => call("/api/auth/" + path, data ? "POST" : "GET", data);

const actions = {
  async "passkey-sign-in"(button) {
    const options = await auth("passkey/generate-authenticate-options");
    const credential = await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options) });
    await auth("passkey/verify-authentication", { response: credential.toJSON() });
    location.assign(button.closest("[data-back]").dataset.back);
  },
  async "passkey-add"() {
    const options = await auth("passkey/generate-register-options");
    const credential = await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options) });
    await auth("passkey/verify-registration", { response: credential.toJSON() });
    location.reload();
  },
  async approve(button) {
    await auth("device/approve", { userCode: button.parentElement.dataset.code });
    done(button, "Approved", "Go back to your device.", false);
  },
  async deny(button) {
    await auth("device/deny", { userCode: button.parentElement.dataset.code });
    done(button, "Denied", "The device was not let in.", true);
  },
  async "remove-device"(button) {
    if (!confirm("Remove this device? This cannot be undone.")) return;
    await call("/v1/devices/" + button.dataset.id, "DELETE");
    location.reload();
  },
  async "remove-passkey"(button) {
    if (!confirm("Remove this passkey? This cannot be undone.")) return;
    await auth("passkey/delete-passkey", { id: button.dataset.id });
    location.reload();
  },
  async "sign-out-everywhere"() {
    if (!confirm("Sign out of every browser, this one too?")) return;
    await auth("revoke-sessions", {});
    location.assign("/");
  },
  async "sign-out"() {
    await auth("sign-out", {});
    location.assign("/");
  },
};

/** The button of the other provider than the one named: where somebody goes on when one of them fails. */
const otherThan = (id) => document.querySelector('button[data-provider]:not([data-provider="' + id + '"])');

/** Why a sign-in came back here, and what to press now. */
function why(code, tried) {
  const button = tried && document.querySelector('button[data-provider="' + tried + '"]');
  const name = button ? button.dataset.name : "";
  const other = button && otherThan(tried);
  const instead = other ? ", or continue with " + other.dataset.name : "";
  // Both are an email the provider has not checked: one with no account here yet, or with one.
  if (code === "unable_to_create_user" || code === "account_not_linked")
    return "Your email at " + (name || "GitHub or Google") + " isn’t verified. Verify it there, then try again.";
  if (code === "email_not_found") return (name || "The provider") + " shared no email address. Add a verified one there" + instead + ".";
  if (code === "access_denied") return (name || "The") + " sign-in was cancelled. Try again" + instead + ".";
  if (code === "state_mismatch" || code === "state_not_found" || code === "please_restart_the_process")
    return "The sign-in expired before it finished. Try again.";
  // The code is for whoever is told about it. Anybody can write the address, so only a code’s own letters are shown.
  const said = /^[A-Za-z_]{1,48}$/.test(code) ? " (" + code + ")" : "";
  return "Couldn’t sign in" + (name ? " with " + name : "") + said + ". Try again" + instead + ".";
}

// Ahead of the scene, so that nothing of it can keep this from being said.
const failed = new URLSearchParams(location.search).get("error");
if (failed) message(why(failed, sessionStorage.getItem("tried")));

document.addEventListener("click", async (event) => {
  const button = event.target.closest("button[data-do], button[data-provider]");
  if (!button) return;
  button.disabled = true;
  try {
    if (button.dataset.provider) {
      const callbackURL = button.closest("[data-back]").dataset.back;
      // The provider sends them back to a new page, which has to know which one it was.
      sessionStorage.setItem("tried", button.dataset.provider);
      const { url } = await auth("sign-in/social", { provider: button.dataset.provider, callbackURL });
      location.assign(url);
    } else await actions[button.dataset.do](button);
  } catch (error) {
    if (error.code === "SESSION_NOT_FRESH") message("Sign out and in again, then add the passkey.");
    else if (error.name === "NotAllowedError") {}
    else if (error instanceof TypeError) message("Couldn’t reach Intra. Check your connection, then try again.");
    else if (button.dataset.do === "passkey-sign-in") message("That passkey didn’t work. Continue with GitHub or Google instead.");
    else message(error.message);
  }
  button.disabled = false;
});

const gate = document.querySelector(".gate");
if (gate) look.scene(gate, () => gate.dataset.shut === undefined);
`;

/** The page's own letters come from the phone's page (web/src/build.ts); until they do, the system's stand in. */
export const style = (web: string) => `
@font-face { font-family: "Host Grotesk"; src: url(${web}/HostGrotesk.ttf); font-weight: 300 800; font-display: swap; }
:root { color-scheme: light dark; }
body { margin: 0; -webkit-text-size-adjust: 100%; -webkit-tap-highlight-color: transparent; }
${GATE}
.gate .code { display: flex; gap: 6px; max-width: none; }
.code span { flex: 1; max-width: 44px; padding: 10px 0; border-radius: 12px; background: light-dark(#fff, #ffffff1f); box-shadow: 0 0 0 1px light-dark(#0b0b1c1a, #ffffff2e); color: var(--ink); font: 600 24px/28px ui-monospace, monospace; text-align: center; }
.gate #message { box-sizing: border-box; padding: 14px 18px; border-radius: 18px; background: light-dark(#ffe6dc, #ffffff26); color: var(--ink); font-size: 16px; line-height: 23px; font-weight: 500; animation: says 400ms linear(0, .073, .231, .41, .575, .712, .817, .893, .944, .977, .996, 1.006, 1.01, 1.011, 1.009, 1.008, 1.006, 1.004, 1.003, 1.002, 1) both; }
@keyframes says { from { transform: translateY(10px) scale(.95); } }
@media (prefers-reduced-motion: reduce) { .gate #message { animation: none; } }
.gate input { box-sizing: border-box; min-height: 52px; padding: 0 22px; border: 0; border-radius: 26px; background: #fff; color: #0b0b1c; font: 600 18px "Host Grotesk", system-ui, sans-serif; letter-spacing: .08em; text-transform: uppercase; box-shadow: 0 0 0 1px #0b0b1c24; }
.list { --ink: light-dark(#0b0b1c, #edeef0); --quiet: light-dark(#4b4b60, #a1a1aa); box-sizing: border-box; min-height: 100vh; padding: calc(env(safe-area-inset-top) + 24px) max(24px, calc(50vw - 260px)) calc(env(safe-area-inset-bottom) + 32px); background: light-dark(#fafafa, #101012); color: var(--ink); font: 400 16px/24px "Host Grotesk", system-ui, sans-serif; -webkit-font-smoothing: antialiased; }
.list .brand svg { display: block; height: 22px; fill: currentColor; }
.list h1 { margin: 40px 0 0; font-size: 30px; line-height: 34px; font-weight: 600; letter-spacing: -.03em; }
.list h2 { margin: 40px 0 0; font-size: 18px; font-weight: 600; letter-spacing: -.01em; }
.list p { margin: 6px 0 0; color: var(--quiet); }
.list .note, .list small { font-size: 14px; line-height: 20px; color: var(--quiet); }
.list .note { margin-top: 12px; }
.list small { display: block; }
.list ul { list-style: none; margin: 16px 0 0; padding: 0 16px; border-radius: 20px; background: light-dark(#fff, #1c1c1f); box-shadow: 0 0 0 1px light-dark(#0b0b1c12, #ffffff12); }
.list li { display: flex; justify-content: space-between; align-items: center; gap: 16px; padding: 12px 0; overflow-wrap: anywhere; }
.list li + li { border-top: 1px solid light-dark(#0b0b1c12, #ffffff12); }
.list .row { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 16px; }
.list :is(button, .button) { box-sizing: border-box; min-height: 44px; padding: 0 18px; border: 0; border-radius: 22px; background: light-dark(#ececf1, #2a2a2f); color: var(--ink); font: 600 15px/44px "Host Grotesk", system-ui, sans-serif; text-decoration: none; cursor: pointer; touch-action: manipulation; transition: transform 160ms cubic-bezier(.23, 1, .32, 1); }
.list :is(button, .button):active { transform: scale(.97); }
.list button:disabled { opacity: .5; }
#message:empty { display: none; }
`;
