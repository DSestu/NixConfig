// Alt+Shift+R: reload the extension from disk. The tabs are reloaded from
// onInstalled, which fires after the reload, so they get the new content script.
chrome.commands.onCommand.addListener((command) => {
  if (command === "reload-extension") chrome.runtime.reload();
});

chrome.runtime.onInstalled.addListener(async () => {
  const tabs = await chrome.tabs.query({ url: chrome.runtime.getManifest().content_scripts[0].matches });
  for (const tab of tabs) chrome.tabs.reload(tab.id);
});

// The page may not read the integrator's address itself (another origin).
importScripts("pet.js");
// The integrator runs on nixos-wsl. Other computers reach it through Tailscale,
// less often: its whole state is over 1 MB.
const SOURCES = [
  { page: "http://127.0.0.1:4780/", every: 0, timeout: 2500 },
  { page: "https://nixos-wsl.tail6c627.ts.net:4780/", every: 15000, timeout: 10000 },
];

// The first answer is waited for; later ones replace it when they arrive, so a
// slow or unreachable address does not hold up the other.
function ask(source) {
  if (source.asking || Date.now() - source.at < source.every) return source.briefs;
  source.asking = true;
  source.at = Date.now();
  const next = fetch(`${source.page}api/state`, { signal: AbortSignal.timeout(source.timeout) })
    .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
    .then((state) => PET.briefs(state).map((brief) => ({ ...brief, page: source.page })))
    .catch(() => []) // no integrator there: no pet
    .finally(() => {
      source.asking = false;
      source.briefs = next;
    });
  return (source.briefs ??= next);
}

chrome.runtime.onMessage.addListener((message, _sender, reply) => {
  if (message !== "integrators") return;
  Promise.all(SOURCES.map(ask)).then((lists) => reply(lists.flat()));
  return true; // the reply comes later
});
