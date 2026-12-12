// @license http://www.gnu.org/licenses/agpl-3.0.html AGPL-3.0
// SPDX-License-Identifier: AGPL-3.0-only

function getLoadMore(doc) {
  return doc.querySelector(".show-more:not(.timeline-item)");
}

// Replaces the "Load more" link with the footer a server-rendered page
// shows at the end of a timeline.
function showTimelineEnd(loadMore, masonry) {
  const footer = document.createElement("div");
  footer.className = masonry ? "timeline-footer masonry-visible" : "timeline-footer";
  const end = document.createElement("h2");
  end.className = "timeline-end";
  end.textContent = "No more items";
  footer.append(end);
  loadMore.replaceWith(footer);
}

function getHrefs(selector) {
  return new Set([...document.querySelectorAll(selector)].map(el => el.getAttribute("href")));
}

function getTweetId(item) {
  return item.querySelector(".tweet-link")?.getAttribute("href")?.match(/\/status\/(\d+)/)?.[1] || "";
}

function isDuplicate(item, hrefs) {
  return hrefs.has(item.querySelector(".tweet-link")?.getAttribute("href"));
}

const GAP = 10;

class Masonry {
  constructor(container) {
    this.container = container;
    const colSizes = {
      small:  w => Math.max(130, w * 0.11),
      medium: w => Math.max(190, Math.min(350, w * 0.22)),
      large:  w => Math.max(350, Math.min(480, w * 0.22)),
    };
    const size = container.dataset.colSize || "medium";
    this._targetWidth = colSizes[size] || colSizes.medium;
    this._items = [...container.querySelectorAll(".timeline-item")];
    this.container.classList.add("masonry-active");

    let resizeTimer;
    window.addEventListener("resize", () => {
      clearTimeout(resizeTimer);
      resizeTimer = setTimeout(() => this._rebuild(), 50);
    });

    // Re-sync positions whenever images finish loading and items grow taller.
    // Must be set up before _rebuild() so initial items get observed on first pass.
    let syncTimer;
    this._observer = window.ResizeObserver ? new ResizeObserver(() => {
      clearTimeout(syncTimer);
      syncTimer = setTimeout(() => this.syncHeights(), 100);
    }) : null;

    this._rebuild();
  }

  // Reveal all items and gallery siblings (show-more, top-ref). Idempotent.
  _revealAll() {
    clearTimeout(this._revealTimer);
    for (const item of this._items) item.classList.add("masonry-visible");
    for (const el of this.container.parentElement.querySelectorAll(":scope > .show-more, :scope > .top-ref, :scope > .timeline-footer"))
      el.classList.add("masonry-visible");
  }

  // Height-primary, count-as-tiebreaker: handles both tall tweets and unloaded images.
  _pickCol() {
    return this.colHeights.reduce((min, h, i) => {
      const m = this.colHeights[min];
      return (h < m || (h === m && this.colCounts[i] < this.colCounts[min])) ? i : min;
    }, 0);
  }

  // Measure the whole batch before writing positions to avoid layout thrashing.
  _position(items) {
    const heights = items.map(item => item.offsetHeight);
    for (let i = 0; i < items.length; i++) {
      const col = this._pickCol();
      items[i].style.left = `${col * (this.colWidth + GAP)}px`;
      items[i].style.top = `${this.colHeights[col]}px`;
      this.colHeights[col] += heights[i] + GAP;
      this.colCounts[col]++;
    }
    this.container.style.height = `${Math.max(0, ...this.colHeights)}px`;
  }

  _place() {
    this.colHeights = new Array(this.colCount).fill(0);
    this.colCounts = new Array(this.colCount).fill(0);
    this._position(this._items);
  }

  _rebuild() {
    const w = this.container.clientWidth;
    if (w === this.lastWidth) return;
    const isFirst = this.lastWidth === undefined;
    this.lastWidth = w;
    this.colCount = Math.max(1, Math.floor(w / this._targetWidth(w)));
    this.colWidth = Math.floor((w - GAP * (this.colCount - 1)) / this.colCount);

    // Snowflake IDs exceed Number precision, so compare decimal strings.
    this._items.sort((a, b) => {
      const idA = getTweetId(a), idB = getTweetId(b);
      if (idA.length !== idB.length) return idB.length - idA.length;
      return idB < idA ? -1 : idB > idA ? 1 : 0;
    });

    for (const item of this._items) item.style.width = `${this.colWidth}px`;
    this._place();

    if (isFirst) {
      if (this._observer) this._items.forEach(item => this._observer.observe(item));
      // Reveal immediately if all images are cached, else wait for syncHeights.
      const hasUnloaded = this._items.some(item =>
        [...item.querySelectorAll("img")].some(img => !img.complete));
      if (hasUnloaded) {
        this._revealTimer = setTimeout(() => this._revealAll(), 1000);
      } else {
        this._revealAll();
      }
    }
  }

  // Re-read actual heights and re-place all items. Fixes drift after images load.
  syncHeights() {
    this._place();
    this._revealAll();
  }

  addAll(newItems) {
    if (!newItems.length) return;
    for (const item of newItems) {
      item.style.width = `${this.colWidth}px`;
      this.container.appendChild(item);
      this._observer?.observe(item);
    }
    this._position(newItems);
    this._items.push(...newItems);
  }
}

document.addEventListener("DOMContentLoaded", function () {
  const repliesContainer = document.querySelector(".replies");
  const isTweet = !!repliesContainer;
  const containerClass = isTweet ? ".replies" : ".timeline";
  const itemClass = containerClass + " > div:not(.top-ref):not(.show-more):not(.timeline-header):not(.timeline-footer)";
  const html = document.documentElement;
  const container = repliesContainer || document.querySelector(containerClass);
  if (!container) return;
  const masonryEl = container.querySelector(".gallery-masonry");
  const masonry = masonryEl ? new Masonry(masonryEl) : null;
  const loadedPages = new Set();
  let loading = false;
  let autoLoadFailed = false;
  let autoFollows = 0;

  function scrollURL(href) {
    const url = new URL(href, location.href);
    url.searchParams.set("scroll", "true");
    url.hash = "";
    return url.href;
  }

  function handleScroll() {
    if (html.scrollTop + html.clientHeight >= html.scrollHeight - 3000) loadPage();
  }

  function fillViewport() {
    if (html.scrollHeight <= html.clientHeight + 1) handleScroll();
  }

  function append(...items) {
    const top = !isTweet && container.querySelector(":scope > .top-ref");
    if (top) top.before(...items);
    else container.append(...items);
  }

  async function loadPage(failed = 0) {
    if (autoLoadFailed || (loading && !failed)) return;
    const loadMore = getLoadMore(document);
    if (!loadMore) return;
    loading = true;
    const link = loadMore.children[0];
    link.text = "Loading...";
    const url = scrollURL(link.href);
    try {
      const response = await fetch(url);
      if (response.status > 299) throw new Error(`HTTP ${response.status}`);
      const body = await response.text();
      if (!body.trim()) {
        isTweet ? loadMore.remove() : showTimelineEnd(loadMore, masonry);
        loading = false;
        return;
      }

      const doc = new DOMParser().parseFromString(body, "text/html");
      loadedPages.add(url);
      loadMore.remove();
      const selector = masonry ? ".gallery-masonry .timeline-item" : itemClass;
      const hrefs = getHrefs(masonry ? ".gallery-masonry .tweet-link" : `${itemClass} .tweet-link`);
      const items = [...doc.querySelectorAll(selector)].filter(item => !isDuplicate(item, hrefs));
      if (masonry) {
        masonry.syncHeights();
        masonry.addAll(items);
      } else {
        append(...items);
      }
      if (items.length) container.querySelector(".timeline-none")?.remove();

      loading = false;
      const next = getLoadMore(doc);
      const pagination = next || (!isTweet && doc.querySelector(".timeline > .timeline-footer"));
      if (!pagination) return;
      append(pagination);
      if (masonry) pagination.classList.add("masonry-visible");
      if (!next) return;
      if (loadedPages.has(scrollURL(next.children[0].href))) {
        isTweet ? next.remove() : showTimelineEnd(next, masonry);
        return;
      }

      if (items.length >= 5) autoFollows = 0;
      else if (autoFollows < 2) {
        autoFollows++;
        setTimeout(loadPage, 300);
        return;
      }
      requestAnimationFrame(fillViewport);
    } catch (err) {
      console.warn("Something went wrong.", err);
      if (failed < 10) {
        setTimeout(() => loadPage(failed + 1), Math.min(2000, 250 * (failed + 1)));
      } else {
        autoLoadFailed = true;
        loading = false;
        link.text = "Load more";
      }
    }
  }

  window.addEventListener("scroll", handleScroll);
  window.addEventListener("load", () => {
    if (!getLoadMore(document)) return;
    if (document.querySelectorAll(itemClass).length < 5 || document.querySelector(".timeline-none")) {
      setTimeout(loadPage, 300);
    } else {
      fillViewport();
    }
  });
});
// @license-end
