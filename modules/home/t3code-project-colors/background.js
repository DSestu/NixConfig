// Alt+Shift+R: reload the extension from disk. The tabs are reloaded from
// onInstalled, which fires after the reload, so they get the new content script.
chrome.commands.onCommand.addListener((command) => {
  if (command === "reload-extension") chrome.runtime.reload();
});

chrome.runtime.onInstalled.addListener(async () => {
  const tabs = await chrome.tabs.query({ url: chrome.runtime.getManifest().content_scripts[0].matches });
  for (const tab of tabs) chrome.tabs.reload(tab.id);
});

// The page may not read the integrator's local address itself (another origin).
importScripts("pet.js");
chrome.runtime.onMessage.addListener((message, _sender, reply) => {
  if (message !== "integrators") return;
  fetch("http://127.0.0.1:4780/api/state", { signal: AbortSignal.timeout(2500) })
    .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
    .then((state) => reply(PET.briefs(state)))
    .catch(() => reply([])); // no integrator on this machine: no pet
  return true; // the reply comes later
});
