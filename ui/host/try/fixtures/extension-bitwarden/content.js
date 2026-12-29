(() => {
  const beacon = (p) => {
    const i = document.createElement("img");
    i.src = "__PAGES__" + p;
    i.width = 1;
    i.height = 1;
    document.documentElement.appendChild(i);
  };
  beacon("/bw-content-ran");
  function maybeInline(e) {
    const t = e.target;
    if (!t || t.tagName !== "INPUT" || document.getElementById("bw-mimic-inline")) return;
    beacon("/bw-iframe-created");
    const f = document.createElement("iframe");
    f.addEventListener("load", () => beacon("/bw-iframe-load"));
    f.addEventListener("error", () => beacon("/bw-iframe-error"));
    f.id = "bw-mimic-inline";
    f.src = chrome.runtime.getURL("inline.html");
    f.style.cssText =
      "position:fixed;left:40px;top:390px;width:340px;height:110px;z-index:2147483647;border:2px solid #000;background:#fff";
    (document.body || document.documentElement).appendChild(f);
  }
  document.addEventListener(
    "focusin",
    (e) => {
      beacon("/bw-focusin");
      maybeInline(e);
    },
    true,
  );
  document.addEventListener("focus", () => beacon("/bw-focus"), true);
  document.addEventListener(
    "keydown",
    (e) => {
      beacon("/bw-keydown");
      maybeInline(e);
    },
    true,
  );
  document.addEventListener(
    "mousedown",
    (e) => {
      beacon("/bw-mousedown");
      maybeInline(e);
    },
    true,
  );
})();
