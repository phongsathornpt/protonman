// Minimal JS island for Wails v3.1 + HTMX v4 (no framework, zero client store).
(function () {
  "use strict";

  var lastPopoverTrigger = null;
  var lastModalTrigger = null;
  var modalWasOpen = false;
  var pendingSidebarFocus = false;
  var pendingSearchToggleFocus = false;
  var pendingMenuFocus = false;
  var lastSessionID = "";
  var tlWasAtBottom = true;
  var lastTermID = "";
  var termWasAtBottom = true;
  var termSendQueue = [];
  var termSending = false;
  var termComposing = false;
  var termResizeTimer = null;
  var lastTermResizeKey = "";
  var lastTermMetrics = null;
  var copyLiveTimer = null;
  var copyResetTimers = new WeakMap();
  var activeDragCleanup = null;
  var lastNativeRectKey = "";
  var nativeRectRAF = 0;
  var openToolIDs = new Set();
  var dirtyFormsSelector = "#providerDetailForm, #mcpDetailForm, #agentDetailForm, #remoteDetailForm, #projectForm, #profilesForm";
  var escapeDiscardTimer = null;
  var escapeDiscardArmed = false;
  var suggestTimer = null;
  var suggestAbort = null;
  var suggestStart = -1;
  var suggestEnd = -1;
  var suggestIndex = 0;
  var suggestLastKey = "";

  function getSuggestHost() {
    return document.getElementById("composer-suggest");
  }

  function isSuggestOpen() {
    var host = getSuggestHost();
    return !!(host && !host.hidden && host.querySelector("[data-suggest-open='true']"));
  }

  function getSuggestOptions() {
    var host = getSuggestHost();
    if (!host) return [];
    return Array.prototype.slice.call(host.querySelectorAll("[role='option']"));
  }

  function closeSuggest() {
    if (suggestTimer) {
      clearTimeout(suggestTimer);
      suggestTimer = null;
    }
    if (suggestAbort) {
      suggestAbort.abort();
      suggestAbort = null;
    }
    suggestStart = -1;
    suggestEnd = -1;
    suggestIndex = 0;
    suggestLastKey = "";
    var host = getSuggestHost();
    if (host) {
      host.hidden = true;
      host.innerHTML = "";
    }
    var ta = document.getElementById("composerInput");
    if (ta) {
      ta.removeAttribute("aria-activedescendant");
      ta.setAttribute("aria-expanded", "false");
    }
  }

  function detectComposerTrigger(ta) {
    if (!ta || typeof ta.value !== "string") return null;
    if (typeof ta.selectionStart === "number" && typeof ta.selectionEnd === "number" && ta.selectionStart !== ta.selectionEnd) {
      return null;
    }
    var caret = typeof ta.selectionStart === "number" ? ta.selectionStart : ta.value.length;
    var before = ta.value.slice(0, caret);
    var slashMatch = /^\s*\/(skills?\s+[^\s]*|[^\s]*)$/.exec(before);
    if (slashMatch) {
      return {
        trigger: "slash",
        query: slashMatch[1],
        start: before.indexOf("/"),
        end: caret
      };
    }
    var mentionMatch = /(?:^|\s)@([^\s"'`;()[\]{}]*)$/.exec(before);
    if (mentionMatch) {
      return {
        trigger: "mention",
        query: mentionMatch[1],
        start: caret - mentionMatch[1].length - 1,
        end: caret
      };
    }
    return null;
  }

  function setSuggestIndex(idx) {
    var opts = getSuggestOptions();
    var ta = document.getElementById("composerInput");
    if (opts.length === 0) {
      suggestIndex = 0;
      if (ta) ta.removeAttribute("aria-activedescendant");
      return;
    }
    suggestIndex = ((idx % opts.length) + opts.length) % opts.length;
    opts.forEach(function (opt, i) {
      var active = i === suggestIndex;
      opt.classList.toggle("selected", active);
      opt.setAttribute("aria-selected", active ? "true" : "false");
    });
    var activeOpt = opts[suggestIndex];
    if (ta && activeOpt && activeOpt.id) {
      ta.setAttribute("aria-activedescendant", activeOpt.id);
    }
    if (activeOpt && typeof activeOpt.scrollIntoView === "function") {
      activeOpt.scrollIntoView({ block: "nearest" });
    }
  }

  function fetchSuggest(match) {
    suggestStart = match.start;
    suggestEnd = match.end;
    var key = match.trigger + ":" + match.query;
    if (key === suggestLastKey && isSuggestOpen()) return;
    if (suggestTimer) clearTimeout(suggestTimer);
    if (suggestAbort) {
      suggestAbort.abort();
      suggestAbort = null;
    }
    suggestTimer = setTimeout(function () {
      suggestTimer = null;
      var ta = document.getElementById("composerInput");
      if (!ta || document.activeElement !== ta) return;
      var controller = typeof AbortController === "function" ? new AbortController() : null;
      suggestAbort = controller;
      var url = "/partials/composer/suggest?trigger=" + encodeURIComponent(match.trigger) + "&q=" + encodeURIComponent(match.query);
      fetch(url, {
        credentials: "same-origin",
        signal: controller ? controller.signal : undefined
      }).then(function (res) {
        if (!res.ok) return null;
        return res.text();
      }).then(function (html) {
        if (html === null || controller !== suggestAbort) return;
        suggestAbort = null;
        var curTa = document.getElementById("composerInput");
        var host = getSuggestHost();
        if (!curTa || !host || document.activeElement !== curTa) return;
        var curMatch = detectComposerTrigger(curTa);
        if (!curMatch || (curMatch.trigger + ":" + curMatch.query) !== key) return;
        suggestStart = curMatch.start;
        suggestEnd = curMatch.end;
        suggestLastKey = key;
        host.innerHTML = html;
        host.hidden = false;
        getSuggestOptions().forEach(function (opt, i) {
          opt.id = "composer-suggest-opt-" + i;
        });
        curTa.setAttribute("aria-expanded", "true");
        setSuggestIndex(0);
      }).catch(function () {
        if (controller === suggestAbort) suggestAbort = null;
      });
    }, 90);
  }

  function updateSuggestFromComposer(ta) {
    var match = detectComposerTrigger(ta);
    if (!match) {
      closeSuggest();
      return;
    }
    fetchSuggest(match);
  }

  function applySuggestItem(el) {
    var ta = document.getElementById("composerInput");
    var insert = el ? (el.getAttribute("data-suggest-insert") || "") : "";
    if (!ta || !insert || suggestStart < 0 || suggestEnd < suggestStart) {
      closeSuggest();
      return;
    }
    ta.value = ta.value.slice(0, suggestStart) + insert + ta.value.slice(suggestEnd);
    var nextCaret = suggestStart + insert.length;
    ta.focus();
    if (typeof ta.setSelectionRange === "function") {
      ta.setSelectionRange(nextCaret, nextCaret);
    }
    ta.style.height = "auto";
    ta.style.height = Math.min(160, ta.scrollHeight) + "px";
    if (insert.slice(-1) === "/") {
      suggestLastKey = "";
      updateSuggestFromComposer(ta);
    } else {
      closeSuggest();
    }
  }

  function syncNativeTermRect(force) {
    if (!force && lastNativeRectKey === "" && !document.getElementById("term-native-slot")) return;
    if (nativeRectRAF) return;
    nativeRectRAF = window.requestAnimationFrame(function () {
      nativeRectRAF = 0;
      var slot = document.getElementById("term-native-slot");
      if (!slot) {
        if (lastNativeRectKey !== "") {
          lastNativeRectKey = "";
          var hideBody = new URLSearchParams({ x: "0", y: "0", w: "0", h: "0" });
          fetch("/actions/terminal/native-rect", { method: "POST", body: hideBody, credentials: "same-origin" }).catch(function () {});
        }
        return;
      }
      var r = slot.getBoundingClientRect();
      var x = Math.round(r.left);
      var y = Math.round(r.top);
      var w = Math.max(0, Math.round(r.width));
      var h = Math.max(0, Math.round(r.height));
      var key = x + "," + y + "," + w + "," + h;
      if (!force && key === lastNativeRectKey) return;
      lastNativeRectKey = key;
      var body = new URLSearchParams({ x: String(x), y: String(y), w: String(w), h: String(h) });
      fetch("/actions/terminal/native-rect", { method: "POST", body: body, credentials: "same-origin" }).catch(function () {});
    });
  }

  function enqueueTermInput(termId, data) {
    if (!termId || !data) return;
    termSendQueue.push({ id: termId, data: data });
    if (termSending) return;
    termSending = true;
    (function flush() {
      var next = termSendQueue.shift();
      if (!next) {
        termSending = false;
        return;
      }
      var merged = next.data;
      while (termSendQueue.length > 0 && termSendQueue[0].id === next.id) {
        merged += termSendQueue.shift().data;
      }
      var body = new URLSearchParams({ id: next.id, raw: "true", data: merged });
      fetch("/actions/terminal/input", { method: "POST", body: body, credentials: "same-origin" })
        .catch(function () {})
        .finally(flush);
    })();
  }

  function measureTermCell(el) {
    if (!el) return lastTermMetrics || { w: 6.6, h: 16.28 };
    var probe = document.createElement("span");
    probe.textContent = "MMMMMMMMMM";
    probe.style.cssText = "position:absolute;visibility:hidden;pointer-events:none;white-space:pre;font:inherit;line-height:inherit;";
    el.appendChild(probe);
    var rect = probe.getBoundingClientRect();
    probe.remove();
    if (rect.width > 0 && rect.height > 0) {
      lastTermMetrics = { w: rect.width / 10, h: rect.height };
    }
    return lastTermMetrics || { w: 6.6, h: 16.28 };
  }

  function scheduleTermResize(force) {
    if (termResizeTimer) clearTimeout(termResizeTimer);
    termResizeTimer = setTimeout(function () {
      termResizeTimer = null;
      var term = document.querySelector(".term-screen-full");
      if (!term || term.getAttribute("data-term-running") !== "true") return;
      var termId = term.getAttribute("data-term-id");
      if (!termId || term.clientWidth <= 20 || term.clientHeight <= 16) return;
      var m = measureTermCell(term);
      var cols = Math.max(20, Math.min(400, Math.floor((term.clientWidth - 20) / m.w)));
      var rows = Math.max(4, Math.min(160, Math.floor((term.clientHeight - 16) / m.h)));
      var key = termId + ":" + cols + "x" + rows;
      if (!force && key === lastTermResizeKey) return;
      lastTermResizeKey = key;
      var body = new URLSearchParams({ id: termId, cols: String(cols), rows: String(rows) });
      fetch("/actions/terminal/resize", { method: "POST", body: body, credentials: "same-origin" }).catch(function () {});
    }, 120);
  }

  function mapTerminalKey(e) {
    if (e.ctrlKey && !e.metaKey && !e.altKey && e.key.length === 1) {
      var code = e.key.toUpperCase().charCodeAt(0);
      if (code >= 65 && code <= 90) {
        return String.fromCharCode(code - 64);
      }
      if (e.key === "[") return "\x1b";
      if (e.key === "\\") return "\x1c";
      if (e.key === "]") return "\x1d";
    }
    switch (e.key) {
      case "Enter": return "\r";
      case "Backspace": return "\x7f";
      case "Tab": return "\t";
      case "Escape": return "\x1b";
      case "ArrowUp": return "\x1b[A";
      case "ArrowDown": return "\x1b[B";
      case "ArrowRight": return "\x1b[C";
      case "ArrowLeft": return "\x1b[D";
      case "Home": return "\x1b[H";
      case "End": return "\x1b[F";
      case "Delete": return "\x1b[3~";
      case "PageUp": return "\x1b[5~";
      case "PageDown": return "\x1b[6~";
      default:
        if (!e.ctrlKey && !e.metaKey && !e.altKey && e.key.length === 1) {
          return e.key;
        }
        return "";
    }
  }
  var loadEarlierState = null;
  var systemSchemeQuery = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  var selectedTheme = document.documentElement.getAttribute("data-theme") || "mocha";

  function applyTheme(theme) {
    selectedTheme = String(theme || "mocha");
    if (selectedTheme === "system") {
      var isDark = !systemSchemeQuery || systemSchemeQuery.matches;
      document.documentElement.setAttribute("data-theme", isDark ? "mocha" : "latte");
    } else {
      document.documentElement.setAttribute("data-theme", selectedTheme);
    }
  }
  applyTheme(selectedTheme);
  if (systemSchemeQuery && typeof systemSchemeQuery.addEventListener === "function") {
    systemSchemeQuery.addEventListener("change", function () {
      if (selectedTheme === "system") applyTheme("system");
    });
  }

  document.addEventListener("compositionstart", function (e) {
    if (e.target && e.target.classList && e.target.classList.contains("term-screen-full")) {
      termComposing = true;
    }
  });

  document.addEventListener("compositionend", function (e) {
    if (e.target && e.target.classList && e.target.classList.contains("term-screen-full")) {
      termComposing = false;
      if (e.target.getAttribute("data-term-running") === "true" && e.data) {
        enqueueTermInput(e.target.getAttribute("data-term-id"), e.data);
      }
    }
  });

  document.addEventListener("paste", function (e) {
    if (!e.target || !e.target.classList || !e.target.classList.contains("term-screen-full")) return;
    if (e.target.getAttribute("data-term-running") !== "true") return;
    var text = (e.clipboardData || window.clipboardData) ? (e.clipboardData || window.clipboardData).getData("text") : "";
    if (!text) return;
    e.preventDefault();
    enqueueTermInput(e.target.getAttribute("data-term-id"), text);
  });

  document.addEventListener("keydown", function (e) {
    // Direct keystroke forwarding when terminal screen has focus.
    if (e.target && e.target.classList && e.target.classList.contains("term-screen-full")) {
      if (e.target.getAttribute("data-term-running") !== "true") return;
      if (termComposing || e.isComposing || e.keyCode === 229) return;
      if (e.metaKey) return;
      var seq = mapTerminalKey(e);
      if (seq) {
        e.preventDefault();
        enqueueTermInput(e.target.getAttribute("data-term-id"), seq);
        return;
      }
    }
    // Composer slash/mention autocomplete keyboard navigation (IME-safe).
    if (e.target && e.target.id === "composerInput" && isSuggestOpen()) {
      if (!e.isComposing && e.keyCode !== 229) {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          setSuggestIndex(suggestIndex + 1);
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          setSuggestIndex(suggestIndex - 1);
          return;
        }
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          closeSuggest();
          return;
        }
        if ((e.key === "Tab" || e.key === "Enter") && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
          var suggestOpts = getSuggestOptions();
          if (suggestOpts.length > 0) {
            e.preventDefault();
            applySuggestItem(suggestOpts[suggestIndex] || suggestOpts[0]);
            return;
          }
          if (e.key === "Enter") {
            e.preventDefault();
            closeSuggest();
            return;
          }
        }
      }
    }
    // Thai/CJK IME-safe Enter submit (Shift+Enter inserts newline).
    if (e.target && e.target.id === "composerInput" && e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
      if (e.isComposing || e.keyCode === 229) return;
      e.preventDefault();
      var form = document.getElementById("composerForm");
      var hasAttachments = !!document.querySelector("#composer-attachments .draft-chip");
      if (form && (e.target.value.trim() !== "" || hasAttachments)) {
        if (typeof form.requestSubmit === "function") {
          form.requestSubmit();
        } else {
          form.dispatchEvent(new Event("submit", { cancelable: true, bubbles: true }));
        }
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      if (window.htmx && typeof window.htmx.ajax === "function") {
        window.htmx.ajax("POST", "/actions/search/toggle", { swap: "none" });
      } else {
        var searchBtn = document.getElementById("btnSearchToggle");
        if (searchBtn) searchBtn.click();
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "b") {
      e.preventDefault();
      var sbToggle = document.getElementById("btnSidebarExpand") || document.getElementById("btnSidebarToggle");
      if (sbToggle) {
        pendingSidebarFocus = true;
        sbToggle.click();
      }
      return;
    }
    // Arrow-key navigation inside tablists (Auth agent switcher, Permissions subtabs).
    var activeTab = document.activeElement && document.activeElement.closest ? document.activeElement.closest("[role='tab']") : null;
    if (activeTab && (e.key === "ArrowRight" || e.key === "ArrowLeft" || e.key === "Home" || e.key === "End")) {
      var tablist = activeTab.closest("[role='tablist']");
      if (tablist) {
        var tabs = Array.prototype.slice.call(tablist.querySelectorAll("[role='tab']:not([disabled])"));
        if (tabs.length > 1) {
          e.preventDefault();
          var tIdx = tabs.indexOf(activeTab);
          var nIdx = 0;
          if (e.key === "ArrowRight") nIdx = (tIdx + 1) % tabs.length;
          else if (e.key === "ArrowLeft") nIdx = (tIdx - 1 + tabs.length) % tabs.length;
          else if (e.key === "End") nIdx = tabs.length - 1;
          tabs[nIdx].focus();
          return;
        }
      }
    }
    // Keep keyboard Tab trapped inside an open modal dialog.
    if (e.key === "Tab") {
      var modalCard = document.querySelector(".modal-scrim .modal-card");
      if (modalCard) {
        var focusables = Array.prototype.slice.call(modalCard.querySelectorAll(
          "a[href], button:not([disabled]), input:not([disabled]):not([type='hidden']), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])"
        )).filter(function (el) {
          if (el.closest(".hidden") || el.closest("[hidden]")) return false;
          if (el.offsetParent !== null) return true;
          return el.classList.contains("sr-only") && el.parentElement && el.parentElement.offsetParent !== null;
        });
        if (focusables.length > 0) {
          var first = focusables[0];
          var last = focusables[focusables.length - 1];
          if (e.shiftKey && (document.activeElement === first || !modalCard.contains(document.activeElement))) {
            e.preventDefault();
            last.focus();
          } else if (!e.shiftKey && (document.activeElement === last || !modalCard.contains(document.activeElement))) {
            e.preventDefault();
            first.focus();
          }
        }
      }
      return;
    }
    // Arrow-key navigation inside open popover menus (Host switcher, Filter, Session actions).
    var activeMenu = document.querySelector("[role='menu']");
    if (activeMenu && (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Home" || e.key === "End")) {
      var items = Array.prototype.slice.call(activeMenu.querySelectorAll("[role='menuitem'], [role='menuitemradio']"));
      if (items.length > 0) {
        e.preventDefault();
        var curIdx = items.indexOf(document.activeElement);
        var nextIdx = 0;
        if (e.key === "ArrowDown") {
          nextIdx = curIdx >= 0 ? (curIdx + 1) % items.length : 0;
        } else if (e.key === "ArrowUp") {
          nextIdx = curIdx > 0 ? curIdx - 1 : items.length - 1;
        } else if (e.key === "End") {
          nextIdx = items.length - 1;
        }
        items[nextIdx].focus();
        return;
      }
    }
    if (e.key === "Escape") {
      var cancelRename = document.getElementById("btnCancelRename");
      if (cancelRename) {
        cancelRename.click();
        return;
      }
      var imgEl = document.getElementById("lightboxImage");
      if (imgEl) imgEl.removeAttribute("src");
      var detailBack = document.getElementById("btnDetailBack");
      var modalBackdrop = document.getElementById("modalBackdrop");
      if (detailBack || modalBackdrop) {
        var dirtyForm = document.querySelector(".modal-scrim form[data-dirty]:not([data-dirty='false'])");
        if (dirtyForm && !escapeDiscardArmed) {
          escapeDiscardArmed = true;
          var paneScroll = dirtyForm.closest(".pane-scroll-ref") || dirtyForm.parentElement;
          if (paneScroll && !paneScroll.querySelector("[data-unsaved-esc='true']")) {
            var warn = document.createElement("div");
            warn.className = "sb-notice modal-status-banner";
            warn.setAttribute("data-unsaved-esc", "true");
            warn.setAttribute("role", "status");
            warn.textContent = "Unsaved changes — press Esc again to discard.";
            paneScroll.insertBefore(warn, paneScroll.firstChild);
          }
          if (escapeDiscardTimer) clearTimeout(escapeDiscardTimer);
          escapeDiscardTimer = setTimeout(function () {
            escapeDiscardArmed = false;
            escapeDiscardTimer = null;
            document.querySelectorAll("[data-unsaved-esc='true']").forEach(function (el) { el.remove(); });
          }, 4000);
          return;
        }
        escapeDiscardArmed = false;
        if (escapeDiscardTimer) {
          clearTimeout(escapeDiscardTimer);
          escapeDiscardTimer = null;
        }
        if (detailBack) {
          detailBack.click();
          return;
        }
        if (modalBackdrop) {
          modalBackdrop.click();
          return;
        }
      }
      var backdrop = document.getElementById("popoverBackdrop");
      if (backdrop) {
        backdrop.click();
        var trigger = (lastPopoverTrigger && document.contains(lastPopoverTrigger)) ? lastPopoverTrigger : document.getElementById("btnHostTrigger");
        if (trigger) trigger.focus();
        lastPopoverTrigger = null;
        return;
      }
      var closeSearch = document.getElementById("btnCloseSearch");
      if (closeSearch) {
        closeSearch.click();
        var sb = document.getElementById("btnSearchToggle");
        if (sb) sb.focus();
        return;
      }
      var permDeny = !isEditable(e.target) && document.querySelector("[data-perm-action='deny']");
      if (permDeny) {
        permDeny.click();
      }
    }
    if (e.key >= "1" && e.key <= "9" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
      if (!isEditable(e.target) &&
          !document.getElementById("modalBackdrop") &&
          !document.getElementById("popoverBackdrop") &&
          !document.getElementById("btnCloseSearch")) {
        var qCard = document.querySelector(".q-card-ref");
        if (qCard) {
          var qIdx = parseInt(e.key, 10) - 1;
          var qBtns = qCard.querySelectorAll("button.q-num-row");
          if (qIdx >= 0 && qIdx < qBtns.length) {
            e.preventDefault();
            qBtns[qIdx].click();
            return;
          }
          if (qIdx === qBtns.length) {
            var qInput = qCard.querySelector(".q-other-input");
            if (qInput) {
              e.preventDefault();
              qInput.focus();
              return;
            }
          }
        }
      }
    }
    if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
      if (!isEditable(e.target) &&
          !document.getElementById("modalBackdrop") &&
          !document.getElementById("popoverBackdrop") &&
          !document.getElementById("btnCloseSearch")) {
        var permAllow = document.querySelector("[data-perm-action='allow']");
        if (permAllow) {
          e.preventDefault();
          permAllow.click();
        }
      }
    }
  });

  function isEditable(el) {
    if (!el || !el.tagName) return false;
    var tag = el.tagName.toUpperCase();
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
  }

  function updateTimelineFade() {
    var tl = document.getElementById("timeline");
    var fade = document.getElementById("tlFade");
    var jump = document.getElementById("jumpToBottom");
    if (!tl || !fade || !jump) return;
    var atBottom = tl.scrollHeight - tl.scrollTop - tl.clientHeight < 24;
    var streaming = !atBottom && !!tl.querySelector(".tl-streaming, .tl-activity-group.is-active, .agent-loading");
    fade.hidden = atBottom;
    jump.hidden = atBottom;
    jump.classList.toggle("is-streaming", streaming);
    jump.setAttribute("aria-label", streaming ? "Jump to latest output" : "Jump to bottom");
  }

  // Lightweight sidebar splitter (200px - 380px, viewport-clamped, persisted via localStorage).
  var SIDEBAR_DEFAULT_W = 244;
  var SIDEBAR_STORAGE_KEY = "protonman.sidebar.width";

  function clampSidebarWidth(raw) {
    var viewportMax = Math.max(200, Math.min(380, (window.innerWidth || 1280) - 360));
    return Math.round(Math.max(200, Math.min(viewportMax, raw)));
  }

  function applySidebarWidth(raw, persist) {
    var w = clampSidebarWidth(raw);
    document.documentElement.style.setProperty("--sidebar-w", w + "px");
    if (persist) {
      try { window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(w)); } catch (_) {}
    }
  }

  try {
    var savedW = parseInt(window.localStorage.getItem(SIDEBAR_STORAGE_KEY) || "", 10);
    if (!isNaN(savedW) && savedW >= 200) applySidebarWidth(savedW, false);
  } catch (_) {}

  var RIGHTBAR_STORAGE_KEY = "protonman.rightbarWidth";

  function clampRightbarWidth(w) {
    var maxW = Math.min(720, Math.floor(window.innerWidth * 0.6));
    return Math.max(260, Math.min(maxW, Math.round(w)));
  }

  function applyRightbarWidth(w, persist) {
    var clamped = clampRightbarWidth(w);
    document.documentElement.style.setProperty("--rightbar-w", clamped + "px");
    if (persist) {
      try { window.localStorage.setItem(RIGHTBAR_STORAGE_KEY, String(clamped)); } catch (_) {}
    }
  }

  try {
    var savedRW = parseInt(window.localStorage.getItem(RIGHTBAR_STORAGE_KEY) || "", 10);
    if (!isNaN(savedRW) && savedRW >= 260) applyRightbarWidth(savedRW, false);
  } catch (_) {}

  window.addEventListener("resize", function () {
    var cur = parseInt(document.documentElement.style.getPropertyValue("--sidebar-w") || "", 10);
    if (!isNaN(cur)) applySidebarWidth(cur, false);
    var curR = parseInt(document.documentElement.style.getPropertyValue("--rightbar-w") || "", 10);
    if (!isNaN(curR)) applyRightbarWidth(curR, false);
    scheduleTermResize(false);
    syncNativeTermRect(false);
  });

  document.addEventListener("mousedown", function (e) {
    if (e.target && e.target.id === "rightbarResizer") {
      e.preventDefault();
      var rResizer = e.target;
      rResizer.classList.add("dragging");
      document.body.classList.add("is-resizing");
      var rMoved = false;
      var lastRW = 340;
      var onRMove = function (ev) {
        rMoved = true;
        lastRW = clampRightbarWidth(window.innerWidth - ev.clientX);
        document.documentElement.style.setProperty("--rightbar-w", lastRW + "px");
        syncNativeTermRect(false);
      };
      var onRUp = function () {
        rResizer.classList.remove("dragging");
        document.body.classList.remove("is-resizing");
        if (rMoved) {
          try { window.localStorage.setItem(RIGHTBAR_STORAGE_KEY, String(lastRW)); } catch (_) {}
          scheduleTermResize(false);
          syncNativeTermRect(true);
        }
        document.removeEventListener("mousemove", onRMove);
        document.removeEventListener("mouseup", onRUp);
        activeDragCleanup = null;
      };
      if (activeDragCleanup) activeDragCleanup();
      activeDragCleanup = onRUp;
      document.addEventListener("mousemove", onRMove);
      document.addEventListener("mouseup", onRUp);
      return;
    }
    if (!e.target || e.target.id !== "sidebarResizer") return;
    e.preventDefault();
    var resizer = e.target;
    resizer.classList.add("dragging");
    document.body.classList.add("is-resizing");
    var moved = false;
    var lastW = SIDEBAR_DEFAULT_W;
    var onMove = function (ev) {
      moved = true;
      lastW = clampSidebarWidth(ev.clientX);
      document.documentElement.style.setProperty("--sidebar-w", lastW + "px");
    };
    var onUp = function () {
      resizer.classList.remove("dragging");
      document.body.classList.remove("is-resizing");
      if (moved) {
        try { window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(lastW)); } catch (_) {}
      }
      document.removeEventListener("mousemove", onMove);
      document.removeEventListener("mouseup", onUp);
      activeDragCleanup = null;
    };
    if (activeDragCleanup) activeDragCleanup();
    activeDragCleanup = onUp;
    document.addEventListener("mousemove", onMove);
    document.addEventListener("mouseup", onUp);
  });

  window.addEventListener("blur", function () {
    if (activeDragCleanup) activeDragCleanup();
  });

  document.addEventListener("dblclick", function (e) {
    if (e.target && e.target.id === "rightbarResizer") {
      document.documentElement.style.removeProperty("--rightbar-w");
      try { window.localStorage.removeItem(RIGHTBAR_STORAGE_KEY); } catch (_) {}
      scheduleTermResize(false);
      syncNativeTermRect(true);
      return;
    }
    if (!e.target || e.target.id !== "sidebarResizer") return;
    document.documentElement.style.removeProperty("--sidebar-w");
    try { window.localStorage.removeItem(SIDEBAR_STORAGE_KEY); } catch (_) {}
  });

  document.addEventListener("input", function (e) {
    if (e.target && e.target.closest) {
      var trackedForm = e.target.closest(dirtyFormsSelector);
      if (trackedForm) trackedForm.dataset.dirty = "true";
    }
    if (e.target && e.target.classList && e.target.classList.contains("q-other-input")) {
      var qForm = e.target.closest("form");
      var qSubmit = qForm && qForm.querySelector(".q-submit-pill");
      if (qSubmit) qSubmit.disabled = e.target.value.trim() === "";
      return;
    }
    if (e.target && e.target.id === "composerInput") {
      e.target.style.height = "auto";
      e.target.style.height = Math.min(160, e.target.scrollHeight) + "px";
      updateSuggestFromComposer(e.target);
    }
  });

  document.addEventListener("keyup", function (e) {
    if (!e.target || e.target.id !== "composerInput") return;
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter" || e.key === "Tab" || e.key === "Escape") return;
    updateSuggestFromComposer(e.target);
  });

  document.addEventListener("focusout", function (e) {
    if (!e.target || e.target.id !== "composerInput") return;
    var host = getSuggestHost();
    if (host && e.relatedTarget && host.contains(e.relatedTarget)) return;
    closeSuggest();
  });

  document.addEventListener("mousedown", function (e) {
    var suggestOpt = e.target && e.target.closest ? e.target.closest("[data-suggest-insert]") : null;
    if (suggestOpt) {
      e.preventDefault();
    }
  });

  document.addEventListener("toggle", function (e) {
    var det = e.target;
    if (!det || !det.matches || !det.matches("details[data-tool-id]")) return;
    var tid = det.getAttribute("data-tool-id");
    if (!tid) return;
    if (det.open) {
      if (openToolIDs.size >= 100) {
        var first = openToolIDs.values().next().value;
        openToolIDs.delete(first);
      }
      openToolIDs.add(tid);
    } else {
      openToolIDs.delete(tid);
    }
  }, true);

  document.addEventListener("scroll", function (e) {
    if (e.target && e.target.id === "timeline") {
      updateTimelineFade();
    }
  }, true);

  // Drag-and-drop image overlay feedback (native Wails WindowFilesDropped handles actual file paths).
  var dragDepth = 0;
  function setDragOverlay(active) {
    var scope = document.getElementById("session-drop-scope");
    if (scope) scope.classList.toggle("is-drag-over", active);
  }
  document.addEventListener("dragenter", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      dragDepth++;
      setDragOverlay(true);
    }
  });
  document.addEventListener("dragover", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      e.preventDefault();
    }
  });
  document.addEventListener("dragleave", function () {
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) setDragOverlay(false);
  });
  document.addEventListener("drop", function (e) {
    if (e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, "Files") >= 0) {
      e.preventDefault();
    }
    dragDepth = 0;
    setDragOverlay(false);
  });

  window.addEventListener("resize", updateTimelineFade);

  document.addEventListener("change", function (e) {
    if (e.target && e.target.closest) {
      var trackedChangeForm = e.target.closest(dirtyFormsSelector);
      if (trackedChangeForm) trackedChangeForm.dataset.dirty = "true";
    }
    var profileRuntimeSel = e.target && e.target.closest ? e.target.closest("[data-profile-runtime]") : null;
    if (profileRuntimeSel) {
      var profileID = profileRuntimeSel.getAttribute("data-profile-runtime") || "";
      var card = profileRuntimeSel.closest("[data-profile-card]");
      if (card && profileID) {
        var rt = (profileRuntimeSel.value || "protonman").toLowerCase();
        var isExternal = rt !== "" && rt !== "protonman";
        card.querySelectorAll("[data-profile-llm-field='" + profileID + "']").forEach(function (field) {
          field.hidden = isExternal;
          field.querySelectorAll("input, select").forEach(function (ctrl) {
            ctrl.disabled = isExternal;
          });
        });
        card.querySelectorAll("[data-profile-ext-note='" + profileID + "']").forEach(function (note) {
          note.hidden = !isExternal;
        });
      }
      return;
    }
    var sel = e.target && e.target.closest ? e.target.closest("[data-ssh-auth-select]") : null;
    if (!sel) return;
    var form = sel.closest("#remoteDetailForm");
    if (!form) return;
    var mode = sel.value || "key";
    var isConfig = mode === "config";
    form.setAttribute("data-ssh-mode", mode);
    form.querySelectorAll("[data-ssh-field='config']").forEach(function (el) {
      el.hidden = !isConfig;
      el.querySelectorAll("input, select").forEach(function (ctrl) {
        ctrl.disabled = !isConfig;
        if (ctrl.name === "configHost") ctrl.required = isConfig;
      });
    });
    form.querySelectorAll("[data-ssh-field='manual']").forEach(function (el) {
      el.hidden = isConfig;
      el.querySelectorAll("input, select").forEach(function (ctrl) {
        ctrl.disabled = isConfig;
        if (ctrl.name === "host") ctrl.required = !isConfig;
      });
    });
    form.querySelectorAll("[data-ssh-field='key']").forEach(function (el) {
      var hideKey = mode !== "key";
      el.hidden = hideKey;
      el.querySelectorAll("input, select").forEach(function (ctrl) {
        ctrl.disabled = hideKey;
      });
    });
    var portInp = form.querySelector("input[name='port']");
    if (portInp) {
      portInp.placeholder = isConfig ? "From ssh config" : "22";
    }
  });
  document.addEventListener("click", function (e) {
    var suggestOpt = e.target && e.target.closest ? e.target.closest("[data-suggest-insert]") : null;
    if (suggestOpt) {
      applySuggestItem(suggestOpt);
      return;
    }
    if (e.target && e.target.id === "composerInput") {
      updateSuggestFromComposer(e.target);
      return;
    }
    var jumpBtn = e.target && e.target.closest ? e.target.closest("#jumpToBottom") : null;
    if (jumpBtn) {
      var tl = document.getElementById("timeline");
      if (tl) tl.scrollTop = tl.scrollHeight;
      updateTimelineFade();
      return;
    }
    // Keep markdown links from navigating the single Wails WebView away from the app.
    var extLink = e.target && e.target.closest ? e.target.closest(".md-body a[href]") : null;
    if (extLink) {
      e.preventDefault();
      var href = (extLink.getAttribute("href") || "").trim();
      if (/^https?:\/\//i.test(href) && window.wails && window.wails.Browser && typeof window.wails.Browser.OpenURL === "function") {
        window.wails.Browser.OpenURL(href);
      }
      return;
    }
    var inlineConfirmCancel = e.target && e.target.closest ? e.target.closest("[data-confirm-cancel]") : null;
    if (inlineConfirmCancel) {
      var wrap = inlineConfirmCancel.closest(".confirm-inline-wrap");
      var armBtn = wrap && wrap.querySelector("[data-confirm-inline]");
      if (armBtn) {
        armBtn.dataset.confirmArmed = "";
        var txt = armBtn.querySelector("[data-confirm-text]");
        if (txt) txt.textContent = armBtn.getAttribute("data-confirm-label") || "Delete";
      }
      inlineConfirmCancel.remove();
      return;
    }
    var inlineConfirmBtn = e.target && e.target.closest ? e.target.closest("[data-confirm-inline]") : null;
    if (inlineConfirmBtn) {
      if (inlineConfirmBtn.dataset.confirmArmed !== "true") {
        inlineConfirmBtn.dataset.confirmArmed = "true";
        var labelSpan = inlineConfirmBtn.querySelector("[data-confirm-text]");
        if (labelSpan) labelSpan.textContent = "Confirm";
        var cWrap = inlineConfirmBtn.closest(".confirm-inline-wrap");
        if (cWrap && !cWrap.querySelector("[data-confirm-cancel]")) {
          var cancelBtn = document.createElement("button");
          cancelBtn.type = "button";
          cancelBtn.className = "btn-ref sm";
          cancelBtn.setAttribute("data-confirm-cancel", "true");
          cancelBtn.textContent = "Cancel";
          cWrap.appendChild(cancelBtn);
        }
        return;
      }
      var postURL = inlineConfirmBtn.getAttribute("data-confirm-url") || "";
      var rawVals = inlineConfirmBtn.getAttribute("data-confirm-vals") || "{}";
      var parsedVals = {};
      try { parsedVals = JSON.parse(rawVals); } catch (_) {}
      inlineConfirmBtn.dataset.confirmArmed = "";
      if (postURL && window.htmx && typeof window.htmx.ajax === "function") {
        window.htmx.ajax("POST", postURL, { values: parsedVals, swap: "none" });
      }
      return;
    }
    var sbBtn = e.target && e.target.closest ? e.target.closest("#btnSidebarToggle, #btnSidebarExpand") : null;
    if (sbBtn) {
      pendingSidebarFocus = true;
    }
    var closeSearchBtn = e.target && e.target.closest ? e.target.closest("#btnCloseSearch") : null;
    if (closeSearchBtn) {
      pendingSearchToggleFocus = true;
    }
    // Remember which trigger opened the active popover so Escape returns focus accurately.
    var popTrigger = e.target && e.target.closest ? e.target.closest("#btnHostTrigger, #btnFilterTrigger, .sess-more, [aria-label='Terminal actions'], #btnModelTrigger, #btnReasoningTrigger, #btnPermissionTrigger") : null;
    if (popTrigger) {
      lastPopoverTrigger = popTrigger;
      pendingMenuFocus = popTrigger.getAttribute("aria-expanded") !== "true";
    }
    // Release decoded bitmap immediately when closing the image viewer lightbox (memory-first P0).
    if (e.target && e.target.closest && e.target.closest("#btnCloseModal, #modalBackdrop")) {
      var lb = document.getElementById("lightboxImage");
      if (lb) lb.removeAttribute("src");
    }
    // Toggle password visibility for API key / secret fields.
    var eyeBtn = e.target && e.target.closest ? e.target.closest("[data-toggle-secret]") : null;
    if (eyeBtn) {
      var targetId = eyeBtn.getAttribute("data-toggle-secret");
      var secretInp = targetId && document.getElementById(targetId);
      if (secretInp) {
        var nextShow = secretInp.type === "password";
        var secretLabel = eyeBtn.getAttribute("data-secret-label") || "secret";
        var selStart = null;
        var selEnd = null;
        try {
          selStart = secretInp.selectionStart;
          selEnd = secretInp.selectionEnd;
        } catch (_) {}
        secretInp.type = nextShow ? "text" : "password";
        eyeBtn.setAttribute("aria-pressed", nextShow ? "true" : "false");
        eyeBtn.setAttribute("aria-label", (nextShow ? "Hide " : "Show ") + secretLabel);
        secretInp.focus();
        if (selStart !== null && selEnd !== null && typeof secretInp.setSelectionRange === "function") {
          try { secretInp.setSelectionRange(selStart, selEnd); } catch (_) {}
        }
      }
      return;
    }
    // Quick-pick an SSH config alias from ~/.ssh/config into the remote detail form.
    var sshPickBtn = e.target && e.target.closest ? e.target.closest("[data-ssh-config-pick]") : null;
    if (sshPickBtn) {
      var alias = sshPickBtn.getAttribute("data-ssh-config-pick") || "";
      var sshForm = sshPickBtn.closest("#remoteDetailForm");
      if (sshForm && alias) {
        var aliasInp = sshForm.querySelector("input[name='configHost']");
        var nameInp = sshForm.querySelector("input[name='name']");
        if (aliasInp) aliasInp.value = alias;
        if (nameInp && !nameInp.value.trim()) nameInp.value = alias;
      }
      return;
    }
    // Remove a folder row from the Project Settings form and keep primaryIndex contiguous.
    var removeBtn = e.target && e.target.closest ? e.target.closest("[data-remove-row]") : null;
    if (removeBtn) {
      var row = removeBtn.closest("[data-folder-row]");
      var list = row && row.parentElement;
      if (!row || !list) return;
      var rows = list.querySelectorAll("[data-folder-row]");
      if (rows.length <= 1) return;
      row.remove();
      var remaining = list.querySelectorAll("[data-folder-row]");
      var hasPrimary = false;
      remaining.forEach(function (r, idx) {
        var radio = r.querySelector("input[name='primaryIndex']");
        if (radio) {
          radio.value = String(idx);
          if (radio.checked) hasPrimary = true;
        }
        var btn = r.querySelector("[data-remove-row]");
        if (btn) btn.disabled = remaining.length <= 1;
      });
      if (!hasPrimary && remaining.length > 0) {
        var firstRadio = remaining[0].querySelector("input[name='primaryIndex']");
        if (firstRadio) firstRadio.checked = true;
      }
      return;
    }
    var copyTargetBtn = e.target && e.target.closest ? e.target.closest("[data-copy-target]") : null;
    if (copyTargetBtn && navigator.clipboard) {
      var sel = copyTargetBtn.getAttribute("data-copy-target") || "";
      var id = sel.charAt(0) === "#" ? sel.slice(1) : sel;
      var srcEl = id ? document.getElementById(id) : null;
      var targetText = "";
      if (srcEl) {
        targetText = srcEl.classList.contains("md-body") ? serializeMarkdownBody(srcEl) : (srcEl.textContent || "");
      }
      navigator.clipboard.writeText(targetText).then(function () {
        copyTargetBtn.classList.add("copied");
        announceCopy("Copied to clipboard");
        setTimeout(function () { copyTargetBtn.classList.remove("copied"); }, 1200);
      }).catch(function () {});
      return;
    }
    var copyAttrBtn = e.target && e.target.closest ? e.target.closest("[data-copy-text]") : null;
    if (copyAttrBtn && navigator.clipboard) {
      var text = copyAttrBtn.getAttribute("data-copy-text") || "";
      navigator.clipboard.writeText(text).then(function () {
        var prevTimer = copyResetTimers.get(copyAttrBtn);
        if (prevTimer) clearTimeout(prevTimer);
        var labelEl = copyAttrBtn.classList.contains("copy-btn-ref") ? copyAttrBtn.querySelector("span") : copyAttrBtn;
        var hasText = labelEl && labelEl.textContent.trim() !== "";
        if (hasText && !copyAttrBtn.dataset.copyOrigLabel) {
          copyAttrBtn.dataset.copyOrigLabel = labelEl.textContent;
        }
        if (hasText) labelEl.textContent = "Copied";
        copyAttrBtn.classList.add("copied");
        var resetTimer = setTimeout(function () {
          copyResetTimers.delete(copyAttrBtn);
          if (hasText && copyAttrBtn.dataset.copyOrigLabel) {
            labelEl.textContent = copyAttrBtn.dataset.copyOrigLabel;
          }
          copyAttrBtn.classList.remove("copied");
        }, 1200);
        copyResetTimers.set(copyAttrBtn, resetTimer);
        announceCopy("Copied to clipboard");
      }).catch(function () {});
      return;
    }
    var btn = e.target && e.target.closest ? e.target.closest(".code-copy") : null;
    if (!btn) return;
    var card = btn.closest(".code-card");
    var code = card && card.querySelector("code");
    if (!code || !navigator.clipboard) return;
    navigator.clipboard.writeText(code.textContent || "").then(function () {
      var prevTimer = copyResetTimers.get(btn);
      if (prevTimer) clearTimeout(prevTimer);
      if (!btn.dataset.copyOrigLabel) btn.dataset.copyOrigLabel = btn.textContent;
      btn.textContent = "Copied";
      btn.classList.add("copied");
      announceCopy("Code copied");
      var resetTimer = setTimeout(function () {
        copyResetTimers.delete(btn);
        btn.textContent = btn.dataset.copyOrigLabel;
        btn.classList.remove("copied");
      }, 1200);
      copyResetTimers.set(btn, resetTimer);
    }).catch(function () {});
  });

  function setFormSubmitPending(src, pending) {
    if (!src || !src.id || !src.matches || !src.matches(dirtyFormsSelector + ", #permForm")) return;
    document.querySelectorAll("button[type='submit'][form='" + src.id + "']").forEach(function (btn) {
      if (pending) {
        if (btn.disabled) return;
        btn.dataset.pendingLock = "true";
        btn.disabled = true;
        btn.setAttribute("aria-busy", "true");
      } else if (btn.dataset.pendingLock === "true") {
        delete btn.dataset.pendingLock;
        btn.disabled = false;
        btn.removeAttribute("aria-busy");
      }
    });
  }

  document.addEventListener("htmx:after:request", function (e) {
    var src = e.detail && e.detail.elt ? e.detail.elt : e.target;
    if (!src) return;
    setFormSubmitPending(src, false);
    var resp = e.detail && e.detail.ctx ? e.detail.ctx.response : null;
    var status = resp ? resp.status : 200;
    if (status >= 400) return;
    if (src.dataset && src.dataset.dirty === "true") {
      delete src.dataset.dirty;
    }
    var headers = resp && resp.headers ? resp.headers : (resp && resp.raw ? resp.raw.headers : null);
    var keepDraft = headers && typeof headers.get === "function" && headers.get("X-Proton-Keep-Draft") === "1";
    if (src.id === "composerForm") {
      if (keepDraft) return;
      closeSuggest();
      var ta = document.getElementById("composerInput");
      if (ta) {
        ta.value = "";
        ta.style.height = "";
      }
    }
  });

  document.addEventListener("htmx:before:request", function (e) {
    var src = e.detail && e.detail.elt ? e.detail.elt : e.target;
    setFormSubmitPending(src, true);
    if (src && src.id === "btnLoadEarlier") {
      var tl = document.getElementById("timeline");
      if (tl) {
        loadEarlierState = { height: tl.scrollHeight, top: tl.scrollTop };
      }
    }
  });

  function clearLoadEarlierOnFailure(e) {
    var src = e.detail && e.detail.elt ? e.detail.elt : e.target;
    setFormSubmitPending(src, false);
    if (src && src.id === "btnLoadEarlier") {
      loadEarlierState = null;
    }
  }
  document.addEventListener("htmx:after:request", function (e) {
    var status = e.detail && e.detail.ctx && e.detail.ctx.response ? e.detail.ctx.response.status : 200;
    if (status >= 400) clearLoadEarlierOnFailure(e);
  });
  document.addEventListener("htmx:response:error", clearLoadEarlierOnFailure);
  document.addEventListener("htmx:send:error", clearLoadEarlierOnFailure);

  function announceCopy(message) {
    var live = document.getElementById("copyLiveStatus");
    if (!live) return;
    if (copyLiveTimer) clearTimeout(copyLiveTimer);
    live.textContent = "";
    copyLiveTimer = setTimeout(function () {
      copyLiveTimer = null;
      live.textContent = message;
    }, 20);
  }

  function serializeMarkdownBody(root) {
    function serializeInline(node) {
      if (!node) return "";
      if (node.nodeType === 3) return node.nodeValue || "";
      if (node.nodeType !== 1) return "";
      var cls = node.classList;
      if (cls && cls.contains("code-float")) return "";
      var tag = node.tagName.toUpperCase();
      if (tag === "BR") return "\n";
      if (tag === "INPUT" && node.type === "checkbox") return node.checked ? "[x] " : "[ ] ";
      if (tag === "CODE") return "`" + (node.textContent || "") + "`";
      var out = "";
      for (var i = 0; i < node.childNodes.length; i++) {
        out += serializeInline(node.childNodes[i]);
      }
      return out;
    }

    function serializeBlocks(container, listDepth) {
      var parts = [];
      for (var i = 0; i < container.childNodes.length; i++) {
        var child = container.childNodes[i];
        if (child.nodeType === 3) {
          var txt = (child.nodeValue || "").trim();
          if (txt) parts.push(txt);
          continue;
        }
        if (child.nodeType !== 1) continue;
        var cls = child.classList;
        if (cls && cls.contains("code-float")) continue;
        var tag = child.tagName.toUpperCase();
        if (cls && cls.contains("code-card")) {
          var langEl = child.querySelector(".code-lang");
          var lang = langEl ? (langEl.textContent || "").trim() : "";
          var codeEl = child.querySelector("code");
          var codeText = codeEl ? (codeEl.textContent || "") : "";
          var longest = 2;
          var matches = codeText.match(/`+/g);
          if (matches) {
            for (var m = 0; m < matches.length; m++) {
              if (matches[m].length > longest) longest = matches[m].length;
            }
          }
          var fence = new Array(longest + 2).join("`");
          parts.push(fence + lang + "\n" + codeText + "\n" + fence);
          continue;
        }
        if (cls && cls.contains("table-wrap")) {
          var tbl = child.querySelector("table");
          if (tbl) parts.push(serializeTable(tbl));
          continue;
        }
        if (tag === "TABLE") {
          parts.push(serializeTable(child));
          continue;
        }
        if (tag === "PRE") {
          parts.push("```\n" + (child.textContent || "").replace(/\n$/, "") + "\n```");
          continue;
        }
        if (/^H[1-6]$/.test(tag)) {
          parts.push(new Array(parseInt(tag.charAt(1), 10) + 1).join("#") + " " + serializeInline(child).trim());
          continue;
        }
        if (tag === "HR") {
          parts.push("---");
          continue;
        }
        if (tag === "BLOCKQUOTE") {
          var inner = serializeBlocks(child, listDepth);
          parts.push(inner.split("\n").map(function (ln) { return ln ? "> " + ln : ">"; }).join("\n"));
          continue;
        }
        if (tag === "UL" || tag === "OL") {
          var lines = [];
          var ordered = tag === "OL";
          var num = ordered ? (parseInt(child.getAttribute("start") || "1", 10) || 1) : 0;
          var indent = new Array(listDepth * 2 + 1).join(" ");
          for (var j = 0; j < child.children.length; j++) {
            var li = child.children[j];
            if (li.tagName.toUpperCase() !== "LI") continue;
            var marker = ordered ? (num++ + ". ") : "- ";
            var inlineParts = [];
            var subParts = [];
            for (var k = 0; k < li.childNodes.length; k++) {
              var sub = li.childNodes[k];
              var isSubBlock = sub.nodeType === 1 && (
                /^(UL|OL|BLOCKQUOTE|PRE|TABLE)$/i.test(sub.tagName) ||
                (sub.classList && (sub.classList.contains("code-card") || sub.classList.contains("table-wrap")))
              );
              if (isSubBlock) {
                subParts.push(serializeBlocks({ childNodes: [sub] }, listDepth + 1));
              } else {
                inlineParts.push(serializeInline(sub));
              }
            }
            lines.push(indent + marker + inlineParts.join("").trim());
            for (var s = 0; s < subParts.length; s++) {
              if (subParts[s]) {
                var indentedSub = subParts[s].split("\n").map(function (ln) {
                  return ln && !/^\s/.test(ln) ? indent + "  " + ln : ln;
                }).join("\n");
                lines.push(indentedSub);
              }
            }
          }
          parts.push(lines.join("\n"));
          continue;
        }
        if (tag === "P") {
          var pText = serializeInline(child).trim();
          if (pText) parts.push(pText);
          continue;
        }
        var fallback = serializeInline(child).trim();
        if (fallback) parts.push(fallback);
      }
      return parts.join("\n\n");
    }

    function serializeTable(tbl) {
      var rows = tbl.querySelectorAll("tr");
      var out = [];
      for (var r = 0; r < rows.length; r++) {
        var cells = rows[r].querySelectorAll("th, td");
        var vals = [];
        for (var c = 0; c < cells.length; c++) {
          vals.push(serializeInline(cells[c]).trim().replace(/\s+/g, " "));
        }
        out.push(vals.join("\t"));
      }
      return out.join("\n");
    }

    return serializeBlocks(root, 0).trim();
  }

  document.addEventListener("htmx:before:swap", function () {
    var tl = document.getElementById("timeline");
    if (tl) {
      tlWasAtBottom = tl.scrollHeight - tl.scrollTop - tl.clientHeight < 88;
    }
    var term = document.querySelector(".term-screen-full");
    if (term) {
      termWasAtBottom = term.scrollHeight - term.scrollTop - term.clientHeight < 64;
    }
  });

  function syncQuestionSubmits() {
    document.querySelectorAll(".q-other-input").forEach(function (inp) {
      var form = inp.closest("form");
      var btn = form && form.querySelector(".q-submit-pill");
      if (btn) btn.disabled = inp.value.trim() === "";
    });
  }

  document.addEventListener("htmx:after:swap", function () {
    syncQuestionSubmits();
    if (lastPopoverTrigger && !document.contains(lastPopoverTrigger)) {
      lastPopoverTrigger = null;
    }
    var modalNowOpen = !!document.querySelector(".modal-scrim");
    if (modalNowOpen && !modalWasOpen) {
      modalWasOpen = true;
      escapeDiscardArmed = false;
      var activeEl = document.activeElement;
      if (activeEl && !activeEl.closest(".modal-scrim")) {
        lastModalTrigger = activeEl;
      }
      var closeBtn = document.getElementById("btnCloseModal");
      if (closeBtn) closeBtn.focus();
    } else if (!modalNowOpen && modalWasOpen) {
      modalWasOpen = false;
      escapeDiscardArmed = false;
      if (escapeDiscardTimer) {
        clearTimeout(escapeDiscardTimer);
        escapeDiscardTimer = null;
      }
      if (lastModalTrigger && document.contains(lastModalTrigger)) {
        lastModalTrigger.focus();
      }
      lastModalTrigger = null;
    }
    var tl = document.getElementById("timeline");
    if (tl) {
      var inner = tl.querySelector(".tl-inner");
      var sid = inner ? (inner.getAttribute("data-session-id") || "") : "";
      if (sid !== lastSessionID) {
        lastSessionID = sid;
        openToolIDs.clear();
        closeSuggest();
        tlWasAtBottom = true;
        tl.scrollTop = tl.scrollHeight;
      } else if (loadEarlierState) {
        var delta = tl.scrollHeight - loadEarlierState.height;
        if (delta > 0) tl.scrollTop = loadEarlierState.top + delta;
        loadEarlierState = null;
      } else if (tlWasAtBottom) {
        tl.scrollTop = tl.scrollHeight;
      }
      if (openToolIDs.size > 0) {
        tl.querySelectorAll("details[data-tool-id]").forEach(function (det) {
          if (openToolIDs.has(det.getAttribute("data-tool-id"))) det.open = true;
        });
      }
      updateTimelineFade();
    }
    if (pendingSidebarFocus) {
      var sbEl = document.getElementById("sidebar");
      var isCollapsed = sbEl && sbEl.classList.contains("collapsed");
      var nextSbBtn = document.getElementById(isCollapsed ? "btnSidebarExpand" : "btnSidebarToggle");
      if (nextSbBtn && nextSbBtn.offsetParent !== null) {
        pendingSidebarFocus = false;
        nextSbBtn.focus();
      }
    }
    if (pendingSearchToggleFocus) {
      var srchToggle = document.getElementById("btnSearchToggle");
      if (srchToggle && !document.getElementById("sbSearchInput")) {
        pendingSearchToggleFocus = false;
        srchToggle.focus();
      }
    }
    if (pendingMenuFocus) {
      var menu = document.querySelector("[role='menu']");
      if (menu) {
        pendingMenuFocus = false;
        var initialItem = menu.querySelector(".selected, [role='menuitem'], [role='menuitemradio']");
        if (initialItem) initialItem.focus();
      }
    }
    var inp = document.getElementById("sbSearchInput");
    if (inp && inp.dataset.autofocus === "true") {
      inp.focus();
      inp.dataset.autofocus = "";
    }
    var renameInp = document.getElementById("sessRenameInput");
    if (renameInp && renameInp.dataset.autofocus === "true") {
      renameInp.focus();
      renameInp.select();
      renameInp.dataset.autofocus = "";
    }
    // Keep terminal pinned to bottom when newly opened/switched or already at bottom before swap.
    var term = document.querySelector(".term-screen-full");
    if (term) {
      if (term.id !== lastTermID) {
        lastTermID = term.id;
        lastTermResizeKey = "";
        termWasAtBottom = true;
        term.scrollTop = term.scrollHeight;
      } else if (termWasAtBottom) {
        term.scrollTop = term.scrollHeight;
      }
      scheduleTermResize(false);
    } else {
      lastTermID = "";
      lastTermResizeKey = "";
      termWasAtBottom = true;
    }
    syncNativeTermRect(false);
  });

  document.body.addEventListener("proton:theme", function (e) {
    var theme = e.detail && (e.detail.value || e.detail);
    if (theme) applyTheme(String(theme));
  });

  function bindWailsEvents() {
    if (window.wails && window.wails.Events && typeof window.wails.Events.On === "function") {
      window.wails.Events.On("proton:refresh", function () {
        document.body.dispatchEvent(new CustomEvent("proton:refresh"));
      });
      return true;
    }
    return false;
  }
  if (!bindWailsEvents()) {
    window.addEventListener("wails:runtime:ready", bindWailsEvents, { once: true });
    document.addEventListener("DOMContentLoaded", bindWailsEvents, { once: true });
  }
  document.addEventListener("DOMContentLoaded", function () {
    updateTimelineFade();
    syncQuestionSubmits();
  }, { once: true });
})();
