// Loads the web app. Without it, or after it stopped, the page says so in words.
"use strict";

function tell(text) {
  const page = document.createElement("div");
  page.id = "stopped";
  page.setAttribute("role", "alert");
  const again = document.createElement("button");
  again.textContent = "Try again";
  again.onclick = () => location.reload();
  page.append(text, again);
  document.body.replaceChildren(page);
}

// An installed app starts with the address in its manifest, so each screen has its own.
const screen = new URLSearchParams(location.search).get("screen");
if (screen) document.querySelector("link[rel=manifest]").href += `?screen=${encodeURIComponent(screen)}`;

async function start() {
  if (typeof WebAssembly !== "object" || !WebAssembly.instantiateStreaming || !AbortSignal.timeout) {
    tell("This browser is too old for Hearth.");
    return;
  }
  const go = new Go();
  let app;
  try {
    const file = await fetch(`/hearth.wasm?v=${document.documentElement.dataset.build}`);
    if (!file.ok) throw new Error(`the server answered ${file.status}`);
    app = await WebAssembly.instantiateStreaming(file, go.importObject);
  } catch (error) {
    console.error("loading Hearth:", error);
    tell("Hearth could not be loaded. Is there a connection?");
    return;
  }
  await go.run(app.instance);
  tell("Hearth stopped.");
}

start();
navigator.serviceWorker?.register("/sw.js").catch((error) => console.error("keeping Hearth for later:", error));
