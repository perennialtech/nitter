// Drop-in widgets.js for Twitter blockquotes and the twttr embed API.
(function () {
  "use strict";

  if (window.__nitterWidgets) return;
  window.__nitterWidgets = true;

  const origin = new URL(document.currentScript.src).origin;
  const selector = "blockquote.twitter-tweet, blockquote.twitter-video";
  const events = new Map();
  let ready = [];

  function notify(callbacks, arg) {
    callbacks.forEach(cb => {
      // A host page's callback must not prevent the others from running.
      try { cb(arg); } catch (e) {}
    });
  }

  function createIframe(id, user, opts) {
    let url = origin;
    if (opts.videoOnly) {
      url += `/i/videos/tweet/${id}`;
    } else {
      url += `/${user || "i"}/status/${id}/embed`;
      if (opts.theme) {
        const theme = opts.theme === "dark" ? "nitter" : opts.theme === "light" ? "twitter" : opts.theme;
        url += "?theme=" + encodeURIComponent(theme);
      }
    }

    const iframe = document.createElement("iframe");
    iframe.src = url;
    iframe.className = "nitter-embed-frame";
    iframe.loading = "lazy";
    iframe.setAttribute("allowtransparency", "true");
    iframe.setAttribute("frameborder", "0");
    iframe.setAttribute("scrolling", "no");
    if (opts.videoOnly) iframe.setAttribute("allowfullscreen", "true");

    const margin = opts.align === "center" ? "10px auto" : opts.align === "right" ? "10px 0 10px auto" : "10px 0";
    iframe.style.cssText = `width:100%;max-width:${opts.width || 550}px;height:300px;border:none;display:block;margin:${margin}`;
    iframe.addEventListener("load", () => notify(events.get("rendered") || [], { target: iframe }));
    return iframe;
  }

  function processBlockquote(bq) {
    const d = bq.dataset;
    if (d.nitterProcessed) return;
    d.nitterProcessed = "true";
    for (const link of bq.querySelectorAll("a[href]")) {
      const match = link.href.match(/(?:twitter\.com|x\.com)\/([^/]+)\/status\/(\d+)/i);
      const fallback = !match && link.href.match(/\d{15,}/);
      if (!match && !fallback) continue;

      const iframe = createIframe(match ? match[2] : fallback[0], match && match[1], {
        width: d.mediaMaxWidth || d.width,
        align: d.align,
        theme: d.theme,
        videoOnly: d.mediaMaxWidth !== undefined,
      });
      bq.style.display = "none";
      bq.after(iframe);
      return;
    }
  }

  function processEmbeds(root) {
    (root || document).querySelectorAll(selector).forEach(processBlockquote);
  }

  function handleResize(e) {
    if (!Array.isArray(e.data) || e.data[0] !== "resizeIframe") return;
    const h = e.data[1] && e.data[1].h;
    if (!h || h <= 0 || h > 10000) return;
    for (const frame of document.querySelectorAll("iframe.nitter-embed-frame")) {
      if (frame.contentWindow === e.source) {
        frame.style.height = h + "px";
        return;
      }
    }
  }

  function embedTweet(id, container, opts) {
    if (!container) return Promise.reject("No container");
    const iframe = createIframe(id, null, opts || {});
    container.appendChild(iframe);
    return Promise.resolve(iframe);
  }

  const previous = window.twttr;
  window.twttr = {
    widgets: {
      load: processEmbeds,
      createTweet: embedTweet,
      createTweetEmbed: embedTweet,
      createVideo: embedTweet,
      loaded: true,
    },
    events: {
      bind(name, cb) {
        if (typeof cb !== "function") return;
        if (!events.has(name)) events.set(name, []);
        events.get(name).push(cb);
      },
      unbind(name, cb) {
        if (!cb) events.delete(name);
        else if (events.has(name)) events.set(name, events.get(name).filter(f => f !== cb));
      },
    },
    ready(cb) {
      if (typeof cb !== "function") return;
      if (ready) ready.push(cb);
      else cb(window.twttr);
    },
    _e: [],
  };

  if (previous && previous._e) notify(previous._e);
  document.querySelectorAll('script[src*="platform.twitter.com"], script[src*="platform.x.com"]')
    .forEach(script => script.remove());

  function init() {
    window.addEventListener("message", handleResize);
    processEmbeds();
    if (window.MutationObserver && document.body) {
      new MutationObserver(records => {
        for (const record of records) {
          for (const node of record.addedNodes) {
            if (node.nodeType !== 1 || !node.isConnected) continue;
            if (node.matches(selector)) processBlockquote(node);
            if (node.childElementCount) processEmbeds(node);
          }
        }
      }).observe(document.body, { childList: true, subtree: true });
    }
    const queued = ready;
    ready = null;
    notify(queued, window.twttr);
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
})();
