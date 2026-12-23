// Keeps the web app, so that it opens at once and without a network. It never keeps anything about the home.
"use strict";

const build = "__BUILD__";
const mine = `hearth-${build}`;
const files = ["/", `/start.js?v=${build}`, `/wasm_exec.js?v=${build}`, `/hearth.wasm?v=${build}`, "/icon-192.png"];
const patience = 2000; // for the page itself, before the kept one opens

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(mine).then((cache) => cache.addAll(files)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    for (const name of await caches.keys()) if (name !== mine) await caches.delete(name);
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== location.origin) return;
  if (url.searchParams.has("mood")) return; // the server has to see where the link came from
  if (url.pathname === "/") event.respondWith(page(event.request));
  else if (files.includes(url.pathname + url.search)) event.respondWith(kept(event.request));
});

async function kept(request) {
  return (await caches.match(request)) ?? fetch(request);
}

// page prefers the server's, which may be of a newer build.
async function page(request) {
  try {
    const answer = await fetch(request, { signal: AbortSignal.timeout(patience) });
    if (answer.ok) return answer;
    return (await caches.match("/")) ?? answer;
  } catch (error) {
    const old = await caches.match("/");
    if (old) return old;
    throw error;
  }
}
